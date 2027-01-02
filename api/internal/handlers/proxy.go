// Licensed to the Apache Software Foundation (ASF) under one or more
// contributor license agreements.  See the NOTICE file distributed with
// this work for additional information regarding copyright ownership.
// The ASF licenses this file to You under the Apache License, Version 2.0
// (the "License"); you may not use this file except in compliance with
// the License.  You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"

	"github.com/gin-gonic/gin"
)

var proxyClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
	},
}

// writeOutcomeUnknownCode: a write was sent to APISIX, which did not answer.
const writeOutcomeUnknownCode = "write_outcome_unknown"

// teamScopedResources: see models.TeamScopedResources, which the maintenance
// sweep of orphaned ownership records reads too.
var teamScopedResources = models.TeamScopedResources

// dashboardFieldPrefix marks fields the dashboard adds to APISIX resources for
// its own use. APISIX rejects unknown properties, so these must never reach it.
//
// To be stripped back out, an injected field must carry this prefix AND sit at
// the top level of whatever a client sends back: the strip below is deliberately
// shallow. That is enough today because every injection sits at the top of a
// list row's "value" — __team_id (see dashboardTeamIDField) and, on routes,
// __upstream_id or __upstream_inline (see upstream_column.go) — and clients
// round-trip that "value" object itself. A nested injection would need the
// strip to recurse.
const dashboardFieldPrefix = "__"

// dashboardTeamIDField is injected into list responses so the UI can show team
// ownership. Named here rather than written literally at the injection site so
// it cannot drift away from the prefix the strip looks for.
const dashboardTeamIDField = dashboardFieldPrefix + "team_id"

// ownershipWriteTimeout bounds the ownership write that follows a write or a
// delete.
const ownershipWriteTimeout = 5 * time.Second

// ownershipWriteContext is the context a resource's ownership record is written
// or removed under: the request's values, without its cancellation. By then
// APISIX has made the change, whatever became of the client that asked for it.
// Under the request's own context, a create whose client had gone before the
// answer - a page navigating away, a closed tab - failed to record its owner,
// and the error was dropped. The resource was left with no team: hidden from
// the developer who made it, and writable by admins alone (#214).
func ownershipWriteContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(parent), ownershipWriteTimeout)
}

// stripDashboardFields removes the dashboard's own fields from a request body
// bound for APISIX. A body that is not a JSON object is returned untouched.
func stripDashboardFields(body []byte) []byte {
	if len(body) == 0 {
		return body
	}

	// UseNumber keeps integers exact. Decoding into map[string]any otherwise
	// turns every number into a float64, and re-marshalling would silently
	// rewrite an ID beyond 2^53 to a neighbouring value.
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	var resource map[string]any
	if err := decoder.Decode(&resource); err != nil || resource == nil {
		// Not a JSON object (an array, a scalar, or malformed). Forward it
		// verbatim and let APISIX be the judge.
		return body
	}

	stripped := false
	for key := range resource {
		if strings.HasPrefix(key, dashboardFieldPrefix) {
			delete(resource, key)
			stripped = true
		}
	}
	if !stripped {
		// Nothing to remove, so forward the original bytes rather than a
		// re-serialized copy.
		return body
	}

	cleaned, err := json.Marshal(resource)
	if err != nil {
		// Unreachable in practice: a map decoded from JSON always re-marshals.
		// Forwarding the original means the dashboard field reaches APISIX and
		// is rejected with a clear error, which beats dropping the request.
		return body
	}
	return cleaned
}

// stripRouteTimestamps removes the top-level create_time and update_time from
// a route write. APISIX keeps a create_time the body carries, and the client
// registry binds to it (route_create_time), so the caller must not set it: left
// out, APISIX sets it on a create and keeps the previous one on an update.
//
// It fails closed: a non-empty body must be exactly one JSON object Go can
// read, with nothing after it, and what is returned is that object
// re-marshalled, never the caller's bytes, so APISIX's parser cannot read
// something this one did not check. Numbers stay exact. An empty body is
// returned as it is, for APISIX to answer.
func stripRouteTimestamps(body []byte) ([]byte, error) {
	return canonicalObject(body, func(route map[string]any) {
		delete(route, "create_time")
		delete(route, "update_time")
	})
}

// canonicalObject reads a non-empty body as exactly one JSON object, with
// nothing after it, lets edit change it, and returns it re-marshalled: never
// the caller's bytes, so APISIX's parser cannot read something this one did
// not check. Numbers stay exact. An empty body is returned as it is, for
// APISIX to answer.
func canonicalObject(body []byte, edit func(map[string]any)) ([]byte, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return body, nil
	}
	invalid := errors.New("invalid JSON body")
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var obj map[string]any
	if err := decoder.Decode(&obj); err != nil || obj == nil {
		return nil, invalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, invalid
	}
	if edit != nil {
		edit(obj)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(obj); err != nil {
		return nil, invalid
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// stripsRouteTimestampsFor reports whether a request is a write to the routes
// collection or to one route, not to something beneath a route. Only POST and
// PUT: cmd/main.go routes no PATCH to the proxy.
func stripsRouteTimestampsFor(method, resourceType, path string) bool {
	switch method {
	case http.MethodPost, http.MethodPut:
		return resourceType == "routes" && !beneathResource(path)
	}
	return false
}

// pluginClientTypes are the types whose plugins act on a route's traffic: the
// route's own, its service's, its plugin config's, its consumer's and its
// consumer's group's. Not stream_routes: they run no HTTP-layer plugin such as
// openid-connect or authz-keycloak.
var pluginClientTypes = map[string]bool{
	"routes": true, "services": true, "plugin_configs": true, "consumer_groups": true, "consumers": true,
}

// checksPluginClients reports whether a write is one whose body is checked
// for the clients its plugins name: a POST or PUT of one of the
// pluginClientTypes, or of a consumer's credential, which carries plugins of
// its own and belongs to the consumer's team. Nothing else beneath a resource.
func checksPluginClients(method, resourceType, path string) bool {
	if method != http.MethodPost && method != http.MethodPut || !pluginClientTypes[resourceType] {
		return false
	}
	if !beneathResource(path) {
		return true
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return parts[0] == "consumers" && len(parts) >= 3 && parts[2] == "credentials"
}

// pluginClientAliases are the other names a plugin's schema takes its client
// id under. authz-keycloak's audience was a deprecated alias of client_id;
// APISIX 3.16's schema no longer lists it (and nothing reads it), but a
// gateway that still honours it would act on it, so it is read too. No other
// plugin of 3.16 names its client id otherwise.
var pluginClientAliases = map[string][]string{
	"authz-keycloak": {"audience"},
}

// pluginClientIDs reads the client_id of every plugin a resource's body
// configures (openid-connect, authz-keycloak, any other), and its aliases
// (pluginClientAliases), each once. Keys are
// matched exactly, as APISIX does: given a body canonicalObject re-marshalled,
// it reads what the gateway will.
func pluginClientIDs(body []byte) []string {
	var resource map[string]json.RawMessage
	if json.Unmarshal(body, &resource) != nil {
		return nil
	}
	var plugins map[string]json.RawMessage
	if json.Unmarshal(resource["plugins"], &plugins) != nil {
		return nil
	}
	var ids []string
	for name, raw := range plugins {
		var conf map[string]any
		if json.Unmarshal(raw, &conf) != nil {
			continue
		}
		for _, field := range append([]string{"client_id"}, pluginClientAliases[name]...) {
			if id, ok := conf[field].(string); ok && id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// storedClientIDs reads the resource at path from the gateway and answers the
// client ids its plugins name: none when it does not exist. An answer it
// cannot read is an error: the caller fails closed.
func (h *ProxyHandler) storedClientIDs(ctx context.Context, instance *models.Instance, path string) ([]string, error) {
	resp, err := adminGet(ctx, instance, path)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("admin API returned status %d", resp.StatusCode)
	}
	var stored struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&stored); err != nil {
		return nil, err
	}
	return pluginClientIDs(stored.Value), nil
}

// oidcClientRefused reports whether a non-admin's write, into a resource of
// ownerTeam, attaches a client the dashboard created for another team: the
// client's secret would sit in a resource every member of ownerTeam reads, and
// mint tokens the client's own route accepts (#464). A client's team is that
// of the route it was made for (clientTeam); one with no team is an admin's
// to place.
//
// A client id the registry does not hold is checked by its name: one that
// carries the client_id_prefix of a Keycloak connection, of any instance, is
// refused as a client of another team would be. Prefixes are the dashboard's
// namespace, and answering such an id otherwise told a developer which ids
// of other teams exist, which their filtered client list does not (#472).
// Any other id, one typed by hand, is not checked.
func (h *ProxyHandler) oidcClientRefused(ctx context.Context, instanceID string, clientIDs []string, ownerTeam string) (bool, error) {
	if h.idpService == nil || len(clientIDs) == 0 {
		return false, nil
	}
	entries, err := h.idpService.ListClients(ctx, "")
	if err != nil {
		return false, err
	}
	known := map[string]bool{}
	for _, e := range entries {
		if !slices.Contains(clientIDs, e.ClientID) {
			continue
		}
		known[e.ClientID] = true
		team, err := h.clientTeam(ctx, e)
		if err != nil && e.InstanceID != instanceID {
			// A client of another instance, whose route cannot be read there:
			// refused as one of another team, not answered 502, which an id
			// the registry does not hold never gets - the difference told
			// which ids exist (#472).
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if team == "" || team != ownerTeam {
			return true, nil
		}
	}
	if len(known) == len(clientIDs) {
		return false, nil
	}
	// Every connection's, not only this instance's: a client of another
	// instance is in the registry and refused, so an unknown id with its
	// connection's prefix must be too, or the two answers differ.
	idps, err := h.idpService.List(ctx)
	if err != nil {
		return false, err
	}
	for _, id := range clientIDs {
		if known[id] {
			continue
		}
		for _, p := range idps {
			if p.ClientIDPrefix != "" && strings.HasPrefix(id, p.ClientIDPrefix) {
				return true, nil
			}
		}
	}
	return false, nil
}

// clientTeam answers the team a registry client belongs to: the live owner of
// the route it was made for, on the instance it was made on, while the route
// at that id is still the one it was made for - the create_time recorded on
// the client, as "use" checks. A route re-created under the same id is
// another route: when the detach of a deleted route's clients failed, the
// client still names the id, and would have passed as the new route's
// (#472). "" for a detached client, one whose route or instance is gone.
func (h *ProxyHandler) clientTeam(ctx context.Context, e *models.IdPClient) (string, error) {
	if e.RouteID == "" || e.RouteCreateTime == 0 {
		return "", nil
	}
	inst, err := h.getInstance(ctx, e.InstanceID)
	if err != nil {
		return "", err
	}
	if inst == nil {
		return "", nil
	}
	created, found, err := routeCreateTime(ctx, inst, e.RouteID)
	if err != nil {
		return "", err
	}
	if !found || created != e.RouteCreateTime {
		return "", nil
	}
	return h.ownershipService.GetOwner(ctx, e.InstanceID, "routes", e.RouteID)
}

// routeCreateTime reads a route's create_time from the gateway, and whether
// the route exists. An answer it cannot read is an error: the caller fails
// closed.
func routeCreateTime(ctx context.Context, instance *models.Instance, routeID string) (int64, bool, error) {
	resp, err := adminGet(ctx, instance, "/routes/"+routeID)
	if err != nil {
		return 0, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return 0, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, false, fmt.Errorf("admin API returned status %d", resp.StatusCode)
	}
	var route struct {
		Value struct {
			CreateTime int64 `json:"create_time"`
		} `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&route); err != nil {
		return 0, false, err
	}
	return route.Value.CreateTime, true, nil
}

// newClientIDs answers the client ids a non-admin's write attaches: those its
// body names that the resource it replaces did not. A client already there
// stays whatever became of it since - detached, or its route reassigned - so
// that the resource can still be edited.
func (h *ProxyHandler) newClientIDs(ctx context.Context, instance *models.Instance, method, resourceID, path string, body []byte) ([]string, error) {
	ids := pluginClientIDs(body)
	if len(ids) == 0 || method != http.MethodPut || resourceID == "" {
		return ids, nil
	}
	stored, err := h.storedClientIDs(ctx, instance, path)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(stored, id) }), nil
}

// detachesRoute reports whether a finished request deleted a route, so the
// clients made for it must be detached from it.
func detachesRoute(method, resourceType, resourceID, path string, status int) bool {
	return method == http.MethodDelete && status == http.StatusOK &&
		resourceType == "routes" && resourceID != "" && namesResourceItself(path)
}

// injectTeamID adds the owning team to a single-resource Admin API response,
// under the same field the list path uses.
//
// The body is returned untouched if it is not the {"key":…,"value":{…}} shape
// this expects, so an unexpected payload is forwarded rather than mangled.
func injectTeamID(body []byte, ownerTeamID string) []byte {
	if len(body) == 0 {
		return body
	}

	// UseNumber for the same reason stripDashboardFields needs it: decoding into
	// map[string]any would turn every number into a float64, and re-marshalling
	// would rewrite an id beyond 2^53 to a neighbouring value.
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	var single map[string]any
	if err := decoder.Decode(&single); err != nil {
		return body
	}
	value, ok := single["value"].(map[string]any)
	if !ok {
		return body
	}

	value[dashboardTeamIDField] = ownerTeamID
	enriched, err := json.Marshal(single)
	if err != nil {
		// Unreachable in practice; forwarding the original just means the UI
		// falls back to not knowing the team, which is how it behaved before.
		return body
	}
	return enriched
}

// unassignedResourceCode marks a refusal caused by the resource having no team,
// so the UI can tell it apart from "owned by another team" and point the
// operator at an admin rather than at a team that does not exist.
const unassignedResourceCode = "resource_not_assigned"

// alreadyExistsCode marks a create refused because the id is taken, so the UI
// can point at the field rather than show a generic failure.
const alreadyExistsCode = "resource_already_exists"

// teamRequiredCode marks a create refused because the caller has not said
// which of their teams the new resource is for (or has none), so the UI can
// ask for a team rather than show a refusal (#301).
const teamRequiredCode = "team_required"

// teamNotAssignedCode marks a request made for a team the caller does not
// work for on this instance.
const teamNotAssignedCode = "team_not_assigned"

// teamReadOnlyCode marks a write refused because the caller is a viewer in the
// team that owns the resource, or in the team they named for a create
// (#394).
const teamReadOnlyCode = "team_read_only"

// oidcClientOtherTeamCode marks a route write refused because the
// openid-connect client it names was made for another team's route (#464).
const oidcClientOtherTeamCode = "oidc_client_other_team"

// maxListRows is the point past which a full list fetch is worth a log line.
// Nothing is truncated - dropping rows would hide resources - but an operator
// deserves to know the dashboard is pulling this much per list request.
const maxListRows = 2000

// createOnlyRequested reports whether the caller asked for a create that must
// not overwrite anything.
//
// APISIX's PUT is an upsert, so an "Add" form that PUTs an id the user already
// used replaces the existing record and reports success. The Add flows cannot be
// told apart from the Edit flows at this layer - both PUT the same path - so
// they declare their intent with If-None-Match: *, the standard way to ask that
// a request apply only when nothing is there. Edits send no such header and keep
// overwriting, which is what editing is.
func createOnlyRequested(method, ifNoneMatch string) bool {
	return method == http.MethodPut && strings.TrimSpace(ifNoneMatch) == "*"
}

// collectionPutID returns the id a PUT addressed to a collection names in its
// body — the username for a consumer, the id for everything else — or "" when
// it names none. APISIX writes such a PUT to <collection>/<that id>, so that is
// the resource the proxy's checks have to look at (#191).
//
// It has to be the key APISIX will write. Whatever APISIX might key otherwise
// than it reads here is an error, for the caller to refuse — never "", which
// would skip the checks: a body that does not decode, an id of another type, a
// number APISIX would rewrite (2.0 is written to /2), and characters APISIX
// does not accept, which rules out an id naming another path as well.
func collectionPutID(resourceType string, body []byte) (string, error) {
	if len(body) == 0 {
		return "", nil
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	var resource map[string]any
	if err := decoder.Decode(&resource); err != nil || resource == nil {
		return "", fmt.Errorf("body is not a JSON object")
	}

	field, dots := "id", true
	if resourceType == "consumers" {
		field, dots = "username", false
	}

	raw, present := resource[field]
	if !present {
		return "", nil
	}

	var id string
	switch v := raw.(type) {
	case string:
		id = v
	case json.Number:
		if !apisixIntegerID(v.String()) {
			return "", fmt.Errorf("numeric %s %s is not one APISIX writes as it reads", field, v)
		}
		id = v.String()
	default:
		return "", fmt.Errorf("%s is neither a string nor a number", field)
	}

	if id == "" {
		return "", nil
	}
	if id == "." || id == ".." || !apisixIDChars(id, dots) {
		return "", fmt.Errorf("invalid %s %q", field, id)
	}
	return id, nil
}

// apisixIDChars reports whether s holds only what APISIX's schemas accept in an
// id: letters, digits, "-" and "_", and "." where dots is set — an id may hold
// dots, a consumer's username may not.
func apisixIDChars(s string, dots bool) bool {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		case r == '.' && dots:
		default:
			return false
		}
	}
	return s != ""
}

// apisixIntegerID reports whether a JSON number is one APISIX keys exactly as
// written: a positive integer, digits only, of at most 14 of them. APISIX
// reads numbers as doubles and prints them with %.14g, so 2.0 comes back as 2,
// 1e2 as 100, and a longer integer in exponent form.
func apisixIntegerID(n string) bool {
	if n == "" || len(n) > 14 || n[0] == '0' {
		return false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// invalidProxyPath reports whether a path must be refused before anything
// reads it: a "." or ".." segment, or an empty one between two others. APISIX
// resolves the first and collapses the second — /routes/../ssls/s1 is written
// to /ssls/s1, /routes//r1 to /routes/r1 — while the checks read the path as
// it is: a different resource type, or no resource at all (#191).
func invalidProxyPath(path string) bool {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return false
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

// pathOutsideAdminCharset reports whether a segment of a path holds anything
// beyond what the Admin API keys by: letters, digits, "-", "_" and ".".
//
// The checks read the path the router decoded once; the string is forwarded
// as it is, and the gateway reads it again. Any other character can make the
// two readings differ. An escape left after decoding is decoded once more, so
// /routes/%2e%2e%2fprotos%2fp1 - an id under routes, to the checks - was
// written as /protos/p1 by anyone allowed to write a route. A "?" or "#"
// ends the path the gateway sees, and the resource it acts on is not the one
// whose ownership was read. Held to an allowlist rather than refusing those
// characters one by one: every type, id, username and plugin name fits it.
//
// Kept apart from invalidProxyPath, which the route test also runs on gateway
// paths, where a route's own path may hold any of these.
func pathOutsideAdminCharset(path string) bool {
	for _, seg := range strings.Split(strings.Trim(path, "/"), "/") {
		if seg != "" && !apisixIDChars(seg, true) {
			return true
		}
	}
	return false
}

// namesResourceItself reports whether path is <type>/<id>, the only shape in
// which the id getResourceMetadata reads is the resource's own. A consumer's
// credential, /consumers/<username>/credentials/<id>, reads as the consumer.
func namesResourceItself(path string) bool {
	return len(strings.Split(strings.Trim(path, "/"), "/")) == 2
}

// beneathResource reports whether path addresses something beneath a
// resource, rather than a collection or a resource itself. Once
// deepWriteRefused has run, the only such write a team can make is to a
// consumer's credentials.
func beneathResource(path string) bool {
	return len(strings.Split(strings.Trim(path, "/"), "/")) > 2
}

// readMethod reports whether a method only reads.
//
// One definition for the whole proxy: everything else changes something, and
// every check that cares about the difference - what may be written deeper
// than <type>/<id>, which permission the role needs, whose resource is being
// changed - asks the same question of it. Listing the writing methods instead
// left each check with its own list, and a method missing from one of them was
// how POST came to skip the ownership check (#252).
//
// OPTIONS never gets here: the CORS middleware answers it in cmd/main.go.
func readMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// deepWriteRefused reports whether a write addresses a path deeper than
// <type>/<id> that is none of the Admin API's own: a consumer's credentials,
// or a secret under its manager. For anything else APISIX writes to
// /<type>/<id> whatever follows, so the checks here would read one path while
// another resource was written. A PUT to /routes/r1/x created routes/r1 with no
// team, and a DELETE of it removed the route and left its record (#250).
// Reads are not refused: plugin schemas, for one, sit deeper.
func deepWriteRefused(method, path string) bool {
	if readMethod(method) {
		return false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case len(parts) <= 2:
		return false
	case parts[0] == "consumers" && parts[2] == "credentials" && len(parts) <= 4:
		return false
	case parts[0] == "secrets" && len(parts) == 3:
		return false
	}
	return true
}

// Messages for the proxy's authorization refusals.
const (
	unassignedResourceMsg  = "This resource is not assigned to a team. Ask an admin to assign it before editing."
	alreadyExistsMsg       = "A resource with this name or ID already exists. Choose a different one, or edit the existing resource."
	couldNotVerifyMsg      = "Could not verify the resource before writing to it"
	otherTeamMsg           = "Resource owned by another team"
	accessDeniedMsg        = "Access denied to this resource"
	teamRequiredMsg        = "Choose which of your teams this is for before creating it."
	teamNotAssignedMsg     = "You are not assigned to this team on this instance"
	oidcClientOtherTeamMsg = "A client this resource's plugins name belongs to another team. Use a client of the resource's own team."
	teamReadOnlyMsg        = "You are a viewer in that team on this instance: you can read its resources, not change them or create one in it."
)

// refuse answers a request the team rules turn down. error_msg as well as
// error: `req` (the APISIX admin client) renders a failure from
// error_msg/message, so a refusal carrying only `error` shows a blank toast.
func refuse(c *gin.Context, status int, msg, code string) {
	c.JSON(status, gin.H{"error": msg, "error_msg": msg, "code": code})
	c.Abort()
}

// ownershipChecked reports whether a request has to be checked against the
// owner of the resource its path names: anything that changes it.
//
// Stated as "not a read" rather than as a list of writing methods, because the
// list was the bug. POST was missing from it, and nothing reached the gap only
// because APISIX refuses a POST carrying an id at the top level and the proxy
// refuses a write deeper than <type>/<id> apart from a consumer's credentials
// and a secret under its manager, neither of which takes POST. APISIX's master
// branch adds services/<id>/graphql_cost_decorations, which does - and on the
// day that path is allowed through, a POST naming another team's service would
// have reached the gateway with nobody having asked whose service it is (#252).
//
// Reads are excluded because they are filtered elsewhere: the list path applies
// the team filter and the detail path answers 403, which is a different
// mechanism with a different answer for an unowned resource.
//
// The id it is given comes from the path. A PUT may also carry one in its body,
// which collectionPutID reads before this runs; a POST may not, and APISIX
// refuses one that does.
func ownershipChecked(method, resourceID string) bool {
	return resourceID != "" && !readMethod(method)
}

// unownedWriteDenied decides a write against a resource carrying no ownership
// record, given whether that resource already exists on the gateway.
//
// The absence of an ownership record is ambiguous. A write to an id that does
// not exist yet is a create - a PUT, which is how consumers and consumer_groups
// are made, keyed by username, or a POST under a parent that does exist - and
// ordinary work for a developer. A write to an id that does exist is a write to
// somebody's unassigned resource, which is admin-only.
func unownedWriteDenied(resourceExists bool) bool {
	return resourceExists
}

type ProxyHandler struct {
	instanceService  *services.InstanceService
	ownershipService *services.OwnershipService
	idpService       *services.IdPService
	// getInstance is instanceService.GetInstance, a field so a test can serve
	// an instance without etcd.
	getInstance func(ctx context.Context, id string) (*models.Instance, error)
	// getOwner and listOwners are ownershipService's GetOwner and
	// ListOwnersByResourceType, fields for the same reason.
	getOwner   func(ctx context.Context, instanceID, resourceType, resourceID string) (string, error)
	listOwners func(ctx context.Context, instanceID, resourceType string) (map[string]string, error)
	// Held per handler rather than per request: paging through an
	// upstream-filtered list is several requests, and re-reading the whole
	// service table on each was the cost this exists to remove.
	serviceUpstreams *serviceUpstreamCache
	// The same, for the route counts every service page shows: two whole
	// listings, which a second page of ten services should not pay for again.
	serviceRouteCounts *serviceRouteCountCache
	// And for what depends on each upstream, which the upstream page shows.
	upstreamDependants *upstreamDependantsCache
	// And for what its health checkers have seen, read from a different API on
	// a different port, and held for a shorter while: health moves on its own.
	upstreamHealth *upstreamHealthCache
}

func NewProxyHandler(instanceService *services.InstanceService, ownershipService *services.OwnershipService, idpService *services.IdPService) *ProxyHandler {
	return &ProxyHandler{
		getInstance:        instanceService.GetInstance,
		getOwner:           ownershipService.GetOwner,
		listOwners:         ownershipService.ListOwnersByResourceType,
		idpService:         idpService,
		instanceService:    instanceService,
		ownershipService:   ownershipService,
		serviceUpstreams:   newServiceUpstreamCache(time.Now),
		serviceRouteCounts: newServiceRouteCountCache(time.Now),
		upstreamDependants: newUpstreamDependantsCache(time.Now),
		upstreamHealth:     newUpstreamHealthCache(time.Now),
	}
}

// adminGet reads a path of an instance's Admin API.
func adminGet(ctx context.Context, instance *models.Instance, path string) (*http.Response, error) {
	return services.CallAdminAPI(ctx, proxyClient, instance, services.AdminCall{Path: path})
}

// resourceExists asks the instance's Admin API whether the resource at path is
// already there. Used to tell a creating PUT apart from a write against an
// existing but unassigned resource.
func (h *ProxyHandler) resourceExists(ctx context.Context, instance *models.Instance, path string) (bool, error) {
	resp, err := adminGet(ctx, instance, path)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return true, nil
	default:
		return false, fmt.Errorf("admin API returned status %d", resp.StatusCode)
	}
}

func (h *ProxyHandler) getResourceMetadata(path string) (string, string) {
	path = strings.Trim(path, "/")
	// Path format: admin/services/id or services
	parts := strings.Split(path, "/")
	if len(parts) == 0 {
		return "", ""
	}

	resourceType := parts[0]
	if resourceType == "admin" && len(parts) > 1 {
		resourceType = parts[1]
	}

	resourceID := ""
	if len(parts) > 1 {
		if parts[0] == "admin" && len(parts) > 2 {
			resourceID = parts[2]
		} else if parts[0] != "admin" {
			resourceID = parts[1]
		}
	}

	return resourceType, resourceID
}

// ProxyRequest handles proxying requests to APISIX Admin API with Team-Based Ownership
func (h *ProxyHandler) ProxyRequest(c *gin.Context) {
	ui := middleware.GetUserInstance(c)
	jwtRole := middleware.GetRole(c)

	// Effective role MUST come from the per-instance UserInstance assignment,
	// not the JWT global claim. The only JWT-role shortcircuit honored is
	// super_admin. This prevents a globally-mis-roled user (e.g. one whose
	// User.Role was somehow set to instance_admin) from masquerading as an
	// admin on instances they have no business with.
	effRole := jwtRole
	if jwtRole != models.RoleSuperAdmin && ui != nil {
		effRole = ui.Role
	}
	// Who this caller acts as, and for which team: callerTeamScope, so that the
	// route test cannot come to a different answer about the same request
	// (#311).
	scope := callerTeamScope(c)
	isAdmin, effectiveTeamID := scope.isAdmin, scope.acting
	// A team the caller does not work for here. Before #301 a non-admin's
	// header was ignored and their one team applied; now that it says which of
	// their teams a request is for, a team outside them is a request for
	// something they cannot have, and is told so rather than answered for
	// another team.
	if scope.foreign {
		refuse(c, http.StatusForbidden, teamNotAssignedMsg, teamNotAssignedCode)
		return
	}

	// Resolve the target instance through the same canonical helper RBACMiddleware
	// uses. Resolving it differently here (e.g. header-first vs RBAC's query-first)
	// would let a caller pass RBAC against one instance while the request executes
	// against another — a cross-instance privilege escalation.
	instanceID := middleware.GetInstanceID(c)

	if instanceID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instance ID required"})
		return
	}

	instance, err := h.getInstance(c.Request.Context(), instanceID)
	if err != nil || instance == nil || !instance.IsActive {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found or inactive"})
		return
	}

	path := c.Param("path")
	if path == "" {
		path = c.Request.URL.Path
	}
	path = strings.TrimPrefix(path, "/api/v1/apisix")

	// Reject path traversal. The RBAC decision below is derived from the leading
	// path segment via getResourceMetadata, but the raw path is forwarded to
	// APISIX, which collapses "..". Without this guard a developer could send
	// "/routes/../ssls/<id>" — passing the routes permission check while the
	// request actually lands on the forbidden ssls resource.
	// An empty segment is refused for the same reason (see invalidProxyPath).
	// And any character the Admin API does not key by: see pathOutsideAdminCharset.
	if invalidProxyPath(path) || pathOutsideAdminCharset(path) || deepWriteRefused(c.Request.Method, path) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid path"})
		c.Abort()
		return
	}

	resourceType, resourceID := h.getResourceMetadata(path)

	action := "write"
	if readMethod(c.Request.Method) {
		action = "read"
	}
	if resourceType != "" && !models.HasResourcePermission(effRole, resourceType, action) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Role not permitted for this resource"})
		c.Abort()
		return
	}

	// A caller who may read this type but not write it - a viewer, or a
	// developer on a type only an admin writes - reads it with its credentials
	// replaced (#463): reading a route must not be enough to act as its
	// client. On the team-owned types, a non-admin who may write the type is
	// still a viewer in some of their teams (#394), so their rows are decided
	// one owner at a time below.
	readsOnly := !isAdmin && redactedTypes[resourceType] && !models.HasResourcePermission(effRole, resourceType, "write")
	hidesCredentialsOf := func(ownerTeamID string) bool {
		return !isAdmin && redactedTypes[resourceType] && (readsOnly || !scope.mayWrite(ownerTeamID))
	}

	// Read before the checks below: a PUT addressed to a collection names its
	// resource in the body rather than the path (see collectionPutID).
	var bodyBytes []byte
	if c.Request.Body != nil {
		bodyBytes, _ = io.ReadAll(c.Request.Body)
	}

	// checkPath is what the checks below look at: the request's own path, or,
	// for a PUT addressed to a collection, the resource APISIX will write. By
	// its path alone such a PUT had no id, so it went through neither the
	// create-only guard nor the ownership check — onto another team's resource
	// as readily as onto a new one, whose ownership the write then recorded as
	// the writer's team (#191).
	checkPath := path
	if c.Request.Method == http.MethodPut && resourceType != "" && resourceID == "" {
		id, err := collectionPutID(resourceType, bodyBytes)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":     "Invalid resource id",
				"error_msg": "Invalid resource id",
			})
			c.Abort()
			return
		}
		if id != "" {
			resourceID = id
			checkPath = "/" + resourceType + "/" + id
		}
	}

	// An Add flow declares that it means to create. APISIX would happily upsert,
	// replacing whatever is already at that id and returning a success the UI
	// reports as "Add ... Successfully" - the only trace being a changed
	// update_time on a row the user thought they were adding.
	//
	// resourceID is only used here to confirm the request targets a specific
	// resource rather than a collection; the existence check uses the whole of
	// checkPath, which is what makes this work for secrets too - they are
	// addressed as /secrets/{manager}/{id}, where getResourceMetadata reports
	// the manager as the id.
	if createOnlyRequested(c.Request.Method, c.GetHeader("If-None-Match")) && resourceID != "" {
		exists, err := h.resourceExists(c.Request.Context(), instance, checkPath)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"error":     couldNotVerifyMsg,
				"error_msg": couldNotVerifyMsg,
			})
			c.Abort()
			return
		}
		if exists {
			c.JSON(http.StatusConflict, gin.H{
				"error":     alreadyExistsMsg,
				"error_msg": alreadyExistsMsg,
				"code":      alreadyExistsCode,
			})
			c.Abort()
			return
		}
	}

	// A POST to a collection creates, and what it creates needs an owner: see
	// createNeedsTeam. Refused here, before the gateway holds a resource its
	// author could not see. The other way to create - a PUT to an id that does
	// not exist yet - is told apart from an update below, where the existence
	// of its target is known.
	if c.Request.Method == http.MethodPost && resourceID == "" &&
		createNeedsTeam(scope, c.Request.Method, resourceType, path) {
		status, msg, code := createRefusal(scope)
		refuse(c, status, msg, code)
		return
	}

	// The team the resource written belongs to, or will once written: its
	// recorded owner, else the team the ownership step below records.
	writeTeam := effectiveTeamID
	// Whether a non-admin's write creates the resource its path names, which
	// has no owner yet.
	creating := false
	if !isAdmin {
		if ownershipChecked(c.Request.Method, resourceID) {
			ownerTeamID, _ := h.getOwner(c.Request.Context(), instanceID, resourceType, resourceID)
			if ownerTeamID != "" {
				writeTeam = ownerTeamID
			}

			if ownerTeamID == "" {
				// No ownership record. Either this creates something new - a
				// PUT to an id that does not exist yet, which is how consumers
				// and consumer_groups are made - or it targets a resource that
				// exists without a team, which only an admin may change.
				//
				// Beneath a resource, the one that decides is the resource
				// the id names, not the path. A consumer's credential does not
				// exist before it is added, so a write under a consumer with no
				// team passed as a create, and the ownership recorded after it
				// handed the consumer to the writer's team (#250).
				existsPath := checkPath
				if beneathResource(path) {
					existsPath = "/" + resourceType + "/" + resourceID
				}
				exists, err := h.resourceExists(c.Request.Context(), instance, existsPath)
				if err != nil {
					// Fail closed: an unverifiable target is not a licence to
					// overwrite it.
					c.JSON(http.StatusBadGateway, gin.H{
						"error":     couldNotVerifyMsg,
						"error_msg": couldNotVerifyMsg,
					})
					c.Abort()
					return
				}
				if unownedWriteDenied(exists) {
					// error_msg as well as error: `req` (the APISIX admin
					// client) renders a failure from error_msg/message, so a
					// refusal carrying only `error` shows the user a blank toast.
					c.JSON(http.StatusForbidden, gin.H{
						"error":     unassignedResourceMsg,
						"error_msg": unassignedResourceMsg,
						"code":      unassignedResourceCode,
					})
					c.Abort()
					return
				}
				// A create, then, if the method is one that creates. It needs
				// one team to belong to.
				creating = !exists && !beneathResource(path)
				if createNeedsTeam(scope, c.Request.Method, resourceType, path) {
					status, msg, code := createRefusal(scope)
					refuse(c, status, msg, code)
					return
				}
			} else if !scope.mayAccess(ownerTeamID) {
				c.JSON(http.StatusForbidden, gin.H{
					"error":     otherTeamMsg,
					"error_msg": otherTeamMsg,
				})
				c.Abort()
				return
			} else if !scope.mayWrite(ownerTeamID) {
				// Theirs to read, not to change: a viewer in the owning team,
				// whatever they are in another.
				refuse(c, http.StatusForbidden, teamReadOnlyMsg, teamReadOnlyCode)
				return
			}
		}
	}

	// A list GET on a team-owned resource is filtered and paginated here rather
	// than by APISIX: its filters are case-sensitive, it has no notion of status,
	// and the ownership filter has to run before pagination rather than after.
	// See list_filter.go.
	isListGET := c.Request.Method == http.MethodGet &&
		resourceID == "" &&
		teamScopedResources[resourceType]

	query := c.Request.URL.Query()
	var filters listFilters
	page, pageSize := 0, 0

	if isListGET {
		filters = parseListFilters(query)
		page, _ = strconv.Atoi(query.Get("page"))
		pageSize, _ = strconv.Atoi(query.Get("page_size"))

		// Remove them from the upstream request. Left in place, APISIX would
		// apply its own case-sensitive filter first and leave nothing to match,
		// and would paginate before ownership had been considered.
		for _, param := range listFilterParams {
			query.Del(param)
		}
		for _, param := range paginationParams {
			query.Del(param)
		}
	}

	// 2. Prepare and execute proxy request
	target := path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	// The dashboard injects its own fields into GET responses (see step 4). A
	// client that round-trips a resource it just read - duplicating a route,
	// saving the JSON editor - would send them straight back, and APISIX rejects
	// unknown properties. Strip them here, at the same boundary that added them,
	// so every write path is covered rather than each caller remembering to.
	if c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut ||
		c.Request.Method == http.MethodPatch {
		bodyBytes = stripDashboardFields(bodyBytes)
	}
	if stripsRouteTimestampsFor(c.Request.Method, resourceType, path) {
		var err error
		if bodyBytes, err = stripRouteTimestamps(bodyBytes); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
			return
		}
	}
	// The clients a non-admin's write attaches must be of the team the
	// resource belongs to. Read from the body as re-marshalled, which is what
	// APISIX gets.
	if !isAdmin && checksPluginClients(c.Request.Method, resourceType, path) {
		var err error
		if bodyBytes, err = canonicalObject(bodyBytes, nil); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body", "error_msg": "invalid JSON body"})
			return
		}
		ids, err := h.newClientIDs(c.Request.Context(), instance, c.Request.Method, resourceID, checkPath, bodyBytes)
		refused := false
		if err == nil {
			refused, err = h.oidcClientRefused(c.Request.Context(), instanceID, ids, writeTeam)
		}
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": couldNotVerifyMsg, "error_msg": couldNotVerifyMsg})
			return
		}
		if refused {
			refuse(c, http.StatusForbidden, oidcClientOtherTeamMsg, oidcClientOtherTeamCode)
			return
		}
	}

	// A create was checked against the team it will belong to, which was
	// recorded only once the write was done. Two creates of one id, sent as
	// two teams, could each pass their own check and end with one's body -
	// and the clients it attaches - under the other's team (#472). A
	// non-admin's create by PUT claims its owner first instead, whatever it
	// carries: the one that finds it claimed by another team is refused, and
	// a claim whose write fails is given up. Every such create claims, so
	// that none lands unclaimed under another's claim.
	reserved := false
	if creating && c.Request.Method == http.MethodPut && writeTeam != "" && teamScopedResources[resourceType] {
		ownerCtx, cancel := ownershipWriteContext(c.Request.Context())
		recorded, err := h.ownershipService.SetOwnerIfUnowned(ownerCtx, &models.Ownership{
			InstanceID: instanceID, ResourceType: resourceType, ResourceID: resourceID, TeamID: writeTeam,
		})
		owner := writeTeam
		if err == nil && !recorded {
			owner, err = h.ownershipService.GetOwner(ownerCtx, instanceID, resourceType, resourceID)
		}
		cancel()
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": couldNotVerifyMsg, "error_msg": couldNotVerifyMsg})
			return
		}
		if owner != writeTeam {
			c.JSON(http.StatusForbidden, gin.H{"error": otherTeamMsg, "error_msg": otherTeamMsg})
			return
		}
		reserved = recorded
	}
	// Gives the claim up when the write did not create the resource. Kept
	// while the resource exists - a create of the same team made it, since
	// another team's is refused by the claim (an admin's, which claims
	// nothing, they can reassign) - or cannot be read, and when the outcome
	// is not known: the write may have landed, and a resource with no owner
	// is an admin's alone. Those last two can leave a claim on an id nothing
	// holds, as a record left by a resource deleted outside the dashboard
	// does (#248).
	releaseClaim := func() {
		if !reserved {
			return
		}
		ctx, cancel := ownershipWriteContext(c.Request.Context())
		defer cancel()
		if exists, err := h.resourceExists(ctx, instance, checkPath); err != nil || exists {
			return
		}
		if err := h.ownershipService.DeleteOwner(ctx, instanceID, resourceType, resourceID); err != nil {
			log.Printf("[instance %s] %s %s was not created, but the team claimed for it could not be given up: %v",
				instanceID, resourceType, resourceID, err)
			return
		}
		// Another create of the same team may have landed between the read
		// and the delete: it found the claim, so it recorded nothing of its
		// own, and would be left with no owner. Read again, and put the claim
		// back if it did.
		if exists, err := h.resourceExists(ctx, instance, checkPath); err == nil && exists {
			if _, err := h.ownershipService.SetOwnerIfUnowned(ctx, &models.Ownership{
				InstanceID: instanceID, ResourceType: resourceType, ResourceID: resourceID, TeamID: writeTeam,
			}); err != nil {
				log.Printf("[instance %s] %s %s was created meanwhile, but its owner (team %s) could not be put back: %v",
					instanceID, resourceType, resourceID, writeTeam, err)
			}
		}
	}

	header := http.Header{}
	for key, values := range c.Request.Header {
		// If-None-Match is a contract between the dashboard and this proxy
		// (see createOnlyRequested); APISIX has no business acting on it.
		// Accept-Encoding is the browser's: the answer is read here - filtered,
		// redacted - so it is asked for in an encoding this proxy reads, which
		// the transport negotiates and decodes on its own.
		if key != "Host" && key != "Authorization" && key != "If-None-Match" && key != "Accept-Encoding" {
			header[key] = values
		}
	}

	// Not the caller's context: a write under way is not cut short because the
	// page that sent it was closed.
	resp, err := services.CallAdminAPI(context.WithoutCancel(c.Request.Context()), proxyClient, instance, services.AdminCall{
		Method: c.Request.Method,
		Path:   target,
		Header: header,
		Body:   bodyBytes,
	})
	if errors.Is(err, services.ErrWriteOutcomeUnknown) {
		refuse(c, http.StatusBadGateway, err.Error(), writeOutcomeUnknownCode)
		return
	}
	if err != nil {
		releaseClaim()
		c.JSON(http.StatusBadGateway, gin.H{"error": "Failed to connect to APISIX: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		releaseClaim()
	}

	respBody, _ := io.ReadAll(resp.Body)

	// A write to this instance's services makes whatever table the upstream
	// filter is holding untrue, and this handler is the one place that sees it
	// happen. Dropped here rather than waited out: nothing fails in that window,
	// so no warning would have told the operator the answer was stale.
	if resp.StatusCode < http.StatusBadRequest && !readMethod(c.Request.Method) {
		if resourceType == "services" {
			h.serviceUpstreams.forget(instanceID)
		}
		// A route bound to a service, or unbound from one, changes what the
		// service list says depends on it - as does deleting the service.
		if resourceType == "routes" || resourceType == "stream_routes" || resourceType == "services" {
			h.serviceRouteCounts.forget(instanceID)
		}
		// The upstream list counts the same three kinds, from the other end.
		if resourceType == "routes" || resourceType == "stream_routes" ||
			resourceType == "services" || resourceType == "upstreams" {
			h.upstreamDependants.forget(instanceID)
		}
		// An upstream written with a health check is watched from that moment.
		// Held for three more seconds, the reading taken before it would have
		// the page say nothing watches it - a firm claim, and the wrong one.
		if resourceType == "upstreams" {
			h.upstreamHealth.forget(instanceID)
		}
	}

	// 3. Post-mutation: Record ownership for new objects
	if (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated) &&
		(c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut) {

		if resourceID == "" || resourceID == resourceType {
			// Try to find ID in response
			var result struct {
				Key   string `json:"key"`
				Value struct {
					ID string `json:"id"`
				} `json:"value"`
			}
			if err := json.Unmarshal(respBody, &result); err == nil {
				if result.Value.ID != "" {
					resourceID = result.Value.ID
				} else if result.Key != "" {
					idParts := strings.Split(result.Key, "/")
					resourceID = idParts[len(idParts)-1]
				}
			}
		}

		// Only for the types teams share. Nothing reads a record for any other
		// type - no filter, no write check, no reassign screen - yet an admin
		// with a team selected left one on every write, and DeleteTeam counted
		// it. A secret's was worse: /secrets/<manager>/<id> reads as the
		// manager's id, so one record stood for every secret under that manager
		// and could not follow any one of them out (#248).
		//
		// Nor for a write beneath a resource. A consumer's credential reads as
		// the consumer, and recording it gave the consumer the writer's team:
		// an admin with another team selected moved it there (#250).
		//
		// A resource that already belongs to a team keeps it. Recorded on every
		// write, an admin editing another team's resource handed it to whichever
		// team their header had selected, and the team that owned it lost sight
		// of it without a word. Reassigning is its own action (#260).
		if resourceID != "" && effectiveTeamID != "" && teamScopedResources[resourceType] &&
			!beneathResource(path) {
			ownerCtx, cancel := ownershipWriteContext(c.Request.Context())
			recorded, err := h.ownershipService.SetOwnerIfUnowned(ownerCtx, &models.Ownership{
				InstanceID:   instanceID,
				ResourceType: resourceType,
				ResourceID:   resourceID,
				TeamID:       effectiveTeamID,
			})
			cancel()
			// A create that did not record its team found one already there:
			// the record of something that held this id before and went away
			// without it - deleted outside the dashboard, or before #249. The
			// new resource belongs to that team, which is nobody's intent, so
			// say so rather than leave it to be discovered.
			if err == nil && !recorded && !reserved && resp.StatusCode == http.StatusCreated {
				log.Printf("[instance %s] %s %s was created with team %s selected, but a record of that id was already there; it keeps the team it names",
					instanceID, resourceType, resourceID, effectiveTeamID)
			}
			if err != nil {
				// Failing the request would repair nothing: APISIX already holds
				// the write. A retried POST would create the resource twice, and a
				// retried PUT to an id is refused or rewrites the same thing. Said
				// here instead. A resource this created stays without a team until
				// an admin assigns one; one it updated keeps the owner it had.
				log.Printf("[instance %s] %s %s was written, but its owner (team %s) could not be recorded: %v",
					instanceID, resourceType, resourceID, effectiveTeamID, err)
			}
		}
	}

	// A deleted resource takes its ownership record with it. Left behind, the
	// record went on counting against its team, which could then never be
	// deleted, and refused any other team a new resource under the same id
	// (#248). Only for a path naming the resource itself: a consumer's
	// credential is deleted under the consumer's path, and the consumer stays.
	if c.Request.Method == http.MethodDelete && resp.StatusCode == http.StatusOK &&
		resourceID != "" && namesResourceItself(path) {
		ownerCtx, cancel := ownershipWriteContext(c.Request.Context())
		err := h.ownershipService.DeleteOwner(ownerCtx, instanceID, resourceType, resourceID)
		cancel()
		if err != nil {
			log.Printf("[instance %s] %s %s was deleted, but its ownership record could not be removed: %v",
				instanceID, resourceType, resourceID, err)
		}
	}

	// Clients made for a deleted route are detached from it, so a route
	// created later under the same id inherits none, whatever its create_time.
	// As above, the route is already gone: a failure is logged, not returned.
	if h.idpService != nil && detachesRoute(c.Request.Method, resourceType, resourceID, path, resp.StatusCode) {
		ctx, cancel := ownershipWriteContext(c.Request.Context())
		_, err := h.idpService.DetachRoute(ctx, instanceID, resourceID)
		cancel()
		if err != nil {
			log.Printf("[instance %s] routes %s was deleted, but its OIDC clients could not be detached: %v",
				instanceID, resourceID, err)
		}
	}

	// An SSL's expiry is not a field APISIX stores - it is what the certificate
	// says (#145). Annotated here, before the team filter below, so the rows a
	// viewer is left with carry it as an admin's do; ssls are team-owned since
	// #455. resourceID == "" rather than isListGET, so the annotation does not
	// depend on whether the list is one this proxy filters.
	if c.Request.Method == http.MethodGet && resp.StatusCode == http.StatusOK &&
		resourceType == "ssls" && resourceID == "" {
		respBody = annotateCertificateList(respBody)
	}

	// 4. GET: Enrich list responses with __team_id and filter for non-admins.
	// Applies to every team-owned resource type — not just routes/services/
	// upstreams — so a non-admin cannot read another team's consumers,
	// consumer_groups or stream_routes.
	// Every success, not only a 200: the team filter and the credentials it
	// hides are what this caller may read, whatever the status says.
	if c.Request.Method == http.MethodGet && resp.StatusCode >= http.StatusOK &&
		resp.StatusCode < http.StatusMultipleChoices && teamScopedResources[resourceType] {
		if isListGET {
			// __warning uses the same "__" prefix as __team_id: a field the
			// dashboard injects, not something APISIX sent. It carries a caveat
			// about the list being held — a filtered list can be narrower than
			// the truth when something the filter depends on could not be read,
			// and answering 200 with the shorter list and saying nothing lets it
			// pass for complete. During an incident that is the difference
			// between "no route reaches this upstream" and "I could not check".
			var resources struct {
				List    rowList `json:"list"`
				Total   int     `json:"total"`
				Warning string  `json:"__warning,omitempty"`
			}
			err := json.Unmarshal(respBody, &resources)
			// A list that cannot be read cannot be narrowed to a non-admin's
			// teams, nor their credentials taken out: not for them.
			if err != nil && !isAdmin {
				refuseUnreadable(c, instanceID, resourceType)
				return
			}
			if err == nil {
				if len(resources.List) > maxListRows {
					// The whole list is fetched so filtering can precede
					// pagination. Say so rather than quietly working through an
					// unbounded response.
					log.Printf("[instance %s] %s list returned %d rows; filtering the full set",
						instanceID, resourceType, len(resources.List))
				}

				// Batch fetch all ownerships for this resource type
				ownerMap, _ := h.listOwners(c.Request.Context(), instanceID, resourceType)

				// A route reaches its upstream directly or through a service,
				// so the upstream filter needs the service table to answer for
				// the second kind, and so do route rows, which carry the
				// upstream they reach for the Upstream column to show (#161).
				// Every other listing pays nothing.
				annotateRoutes := resourceType == "routes"
				// The upstream list counts the services pointing at each
				// upstream, which is what that table already holds (#144).
				annotateUpstreams := resourceType == "upstreams"

				// What depends on a service is counted here for the same
				// reason the Upstream column is: the browser only ever has the
				// list this proxy already narrowed, and a count taken from it
				// reads "nothing depends on this" for a service another team's
				// routes rely on (#277).
				var routeCountErr error
				var routeCounts serviceRouteCountResult
				if resourceType == "services" {
					reading, cached := h.serviceRouteCounts.get(instanceID)
					if !cached {
						// A failure is never cached: the next page retries
						// rather than repeating a wrong answer for the window.
						reading, routeCountErr = fetchServiceRouteCounts(c.Request.Context(), instance)
						if routeCountErr == nil {
							h.serviceRouteCounts.put(instanceID, reading)
						} else {
							// Said out loud rather than swallowed: without it
							// every service on the page would read as having
							// nothing depending on it, which is the answer that
							// gets one deleted.
							log.Printf("[instance %s] could not count the routes per service: %v",
								instanceID, routeCountErr)
						}
					}
					routeCounts = reading
				}

				var serviceTableErr error
				if len(filters.upstreamIDs) > 0 || annotateRoutes || annotateUpstreams {
					// A failure is never cached: the next page retries rather
					// than repeating a wrong answer for the whole window.
					serviceTable, cached := h.serviceUpstreams.get(instanceID)
					if !cached {
						lookupCtx := c.Request.Context()
						if len(filters.upstreamIDs) == 0 {
							var cancel context.CancelFunc
							lookupCtx, cancel = context.WithTimeout(lookupCtx, columnServiceLookupTimeout)
							defer cancel()
						}
						serviceTable, serviceTableErr = fetchServiceUpstreams(lookupCtx, instance)
						if serviceTableErr == nil {
							h.serviceUpstreams.put(instanceID, serviceTable)
						}
					}
					if serviceTableErr != nil {
						// Said out loud rather than swallowed. Without the
						// table, routes bound to a service silently stop
						// matching — which during an incident reads as "no
						// route touches this upstream", the most misleading
						// answer this filter could give — and their rows say
						// they reach no upstream at all.
						log.Printf("[instance %s] could not read services, "+
							"routes bound to one will not resolve their upstream: %v", instanceID, serviceTableErr)
					}
					filters.serviceUpstreams = serviceTable
				}

				// What depends on an upstream, counted where the whole list is
				// for the reason the service counts are (#144). The service
				// table above is half the answer already; a table that could
				// not be read is passed on as nil, so the row says nothing
				// about services rather than saying none.
				var upstreamErr error
				var upstreamCounts upstreamDependantsResult
				if annotateUpstreams {
					reading, cached := h.upstreamDependants.get(instanceID)
					if !cached {
						// Named serviceTable, not services: the package of that
						// name is in scope here.
						serviceTable := filters.serviceUpstreams
						if serviceTableErr != nil {
							serviceTable = nil
						}
						reading, upstreamErr = fetchUpstreamDependants(
							c.Request.Context(), instance, serviceTable)
						// Only a complete reading is cached: a partial one
						// would be repeated for the whole window, and the next
						// page is a chance to get the rest.
						if upstreamErr == nil && reading.StreamCounted && reading.ServicesCounted {
							h.upstreamDependants.put(instanceID, reading)
						}
						if upstreamErr != nil {
							log.Printf("[instance %s] could not count what depends on each upstream: %v",
								instanceID, upstreamErr)
						}
					}
					upstreamCounts = reading
				}

				// What the gateway's health checkers have seen. A different
				// API on a different port, which most gateways do not expose:
				// no address is not a failure, and the rows simply say nothing
				// about health rather than showing a colour for a question
				// nobody could ask (#281).
				var healthErr error
				var health upstreamHealth
				var healthKnown bool
				if annotateUpstreams {
					reading, cached := h.upstreamHealth.get(instanceID)
					if !cached {
						answer, err := fetchUpstreamHealth(c.Request.Context(), instance)
						switch {
						case err == nil:
							reading = upstreamHealthReading{Health: answer}
							h.upstreamHealth.put(instanceID, reading)
						case errors.Is(err, errNoControlAPI), errors.Is(err, errNodesSupervised):
							// Not an incident: most gateways expose no control
							// API, and a control plane's is not read (spec v3.1
							// §3.3). Cached as a failure so the next page does
							// not ask again either, and no warning is raised.
							reading = upstreamHealthReading{Failed: true}
							h.upstreamHealth.put(instanceID, reading)
						default:
							log.Printf("[instance %s] could not read upstream health: %v",
								instanceID, err)
							reading = upstreamHealthReading{Failed: true}
							h.upstreamHealth.put(instanceID, reading)
							healthErr = err
						}
					}
					health, healthKnown = reading.Health, !reading.Failed
				}

				filtered := make([]map[string]interface{}, 0, len(resources.List))
				for _, r := range resources.List {
					val, ok := r["value"].(map[string]interface{})
					// A row that is not {key, value} names no team and is
					// not read as a resource: a non-admin does not get it.
					if !ok && !isAdmin {
						continue
					}
					if ok {
						// Consumers are keyed by username; everything else by id.
						id, _ := val["id"].(string)
						if id == "" {
							id, _ = val["username"].(string)
						}
						ownerTeamID := ownerMap[id]

						// Inject __team_id for all users
						val[dashboardTeamIDField] = ownerTeamID
						if annotateRoutes {
							annotateUpstream(val, filters.serviceUpstreams)
						}
						// Only when they were read: a zero written from a
						// failed count is indistinguishable from a service
						// nothing depends on.
						if routeCountErr == nil && resourceType == "services" {
							annotateRouteCount(val, routeCounts)
						}
						if upstreamErr == nil && annotateUpstreams {
							annotateUpstreamDependants(val, upstreamCounts)
						}
						// Only when the gateway answered. Without the field a
						// row reads as "not known", which is what it is.
						if annotateUpstreams && healthKnown {
							annotateUpstreamHealth(val, health)
						}

						// Filter for non-admin users. Unowned resources are
						// admin-only, so they are hidden here too — the same
						// rule the write guard above applies.
						//
						// Every team the caller works for, or the one they
						// named: see teamScope.lists (#301).
						if !isAdmin && !scope.lists(ownerTeamID) {
							continue
						}

						// Then the operator's own filters, case-insensitively
						// and including status, which APISIX cannot do.
						if !matchesListFilters(val, filters) {
							continue
						}

						if hidesCredentialsOf(ownerTeamID) {
							redactRow(resourceType, r)
						}
					}
					filtered = append(filtered, r)
				}

				// The total is what the operator can actually reach, for admins
				// too: pagination happens below, so it has to count the filtered
				// set rather than everything on the gateway.
				resources.Total = len(filtered)
				resources.List = paginateRows(filtered, page, pageSize)
				// Decided on the page actually returned: whether anything on it
				// is short of what the service table would have told it.
				if serviceTableErr != nil {
					resources.Warning = serviceTableWarning(len(filters.upstreamIDs) > 0, resources.List)
				}
				if annotateUpstreams &&
					(upstreamErr != nil || !upstreamCounts.StreamCounted || !upstreamCounts.ServicesCounted) {
					if resources.Warning == "" {
						resources.Warning = upstreamDependantsWarning
					}
				}
				// Only when an address was given and did not answer. A gateway
				// that exposes no control API has nothing to warn about.
				if annotateUpstreams && healthErr != nil && resources.Warning == "" {
					resources.Warning = upstreamHealthWarning
				}
				// Not only when nothing could be counted: a reading without
				// its stream routes is a partial one, and the page shows no
				// stream line either way.
				if resourceType == "services" && (routeCountErr != nil || !routeCounts.StreamCounted) {
					// Kept behind a warning already set: that one says the list
					// itself is shorter than the truth, which is the graver of
					// the two.
					if resources.Warning == "" {
						resources.Warning = routeCountWarning
					}
				}
				respBody, _ = json.Marshal(resources)
			}
		} else {
			ownerTeamID, _ := h.getOwner(c.Request.Context(), instanceID, resourceType, resourceID)
			// Any of the caller's teams, whichever one they named: the team
			// named narrows a list, not what they may open.
			if !isAdmin && !scope.mayAccess(ownerTeamID) {
				c.JSON(http.StatusForbidden, gin.H{
					"error":     accessDeniedMsg,
					"error_msg": accessDeniedMsg,
				})
				return
			}

			// Inject __team_id here as well as into list rows: a detail view has
			// only this response to go on, and without it the reassign dialog
			// cannot name the current team — nor tell a route that is already
			// unowned from one the operator is about to detach.
			// Redacted first: injectTeamID reads the first JSON value and
			// drops whatever follows it, which is no answer to pass on to this
			// caller either.
			if hidesCredentialsOf(ownerTeamID) {
				if respBody, err = redactCredentials(resourceType, respBody); err != nil {
					refuseUnreadable(c, instanceID, resourceType)
					return
				}
			}
			respBody = injectTeamID(respBody, ownerTeamID)
		}
	}

	// Every other answer of a type the caller may not write: the types no team
	// owns (global rules, plugin metadata, secrets), and whatever the team
	// filter above did not decode. Redacting twice changes nothing.
	if c.Request.Method == http.MethodGet && resp.StatusCode < http.StatusMultipleChoices && readsOnly {
		if respBody, err = redactCredentials(resourceType, respBody); err != nil {
			refuseUnreadable(c, instanceID, resourceType)
			return
		}
	}

	for k, v := range resp.Header {
		// The body above may not be the one APISIX sent: its length is
		// counted again for the one sent here.
		if http.CanonicalHeaderKey(k) == "Content-Length" {
			continue
		}
		for _, vv := range v {
			c.Header(k, vv)
		}
	}
	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), respBody)
}

// rowList is a list's rows. APISIX answers an empty collection with an empty
// object rather than an array (see parseServiceUpstreams), which is a list
// of nothing, not an answer to refuse.
type rowList []map[string]interface{}

func (l *rowList) UnmarshalJSON(data []byte) error {
	if t := bytes.TrimSpace(data); bytes.Equal(t, []byte("{}")) || bytes.Equal(t, []byte("null")) {
		*l = rowList{}
		return nil
	}
	return json.Unmarshal(data, (*[]map[string]interface{})(l))
}

// refuseUnreadable answers, in place of an answer of the gateway this proxy
// could not read, an error that carries nothing of it: for a caller who may
// not read every credential it might hold, a failure is closed (#463).
func refuseUnreadable(c *gin.Context, instanceID, resourceType string) {
	log.Printf("[instance %s] a %s answer could not be read, and was not passed on", instanceID, resourceType)
	c.JSON(http.StatusBadGateway, gin.H{"error": "The gateway's answer could not be read"})
}

func (h *ProxyHandler) ListRoutes(c *gin.Context)    { h.ProxyRequest(c) }
func (h *ProxyHandler) ListServices(c *gin.Context)  { h.ProxyRequest(c) }
func (h *ProxyHandler) ListUpstreams(c *gin.Context) { h.ProxyRequest(c) }

// ownershipAction is what a reassign request is asking for.
type ownershipAction int

const (
	// ownershipInvalid means the caller sent no team_id at all.
	ownershipInvalid ownershipAction = iota
	// ownershipDetach means the caller sent an empty team_id, i.e. asked for
	// the resource to belong to no team.
	ownershipDetach
	// ownershipAssign means the caller named a team.
	ownershipAssign
)

// ownershipActionFor reads the intent behind a reassign body's team_id.
//
// The distinction that matters is nil vs empty: leaving the field out is a
// malformed request, while sending "" is a deliberate request to detach. Only
// a pointer can carry that difference, since an absent JSON string and an empty
// one both decode to "".
func ownershipActionFor(teamID *string) ownershipAction {
	switch {
	case teamID == nil:
		return ownershipInvalid
	case *teamID == "":
		return ownershipDetach
	default:
		return ownershipAssign
	}
}

// reassignableType reports whether a resource type is one a team can be given.
// A record for any other type is read by nothing - no filter, no write check -
// but CountByTeam counts it, and a team it names can then not be deleted.
func reassignableType(resourceType string) bool {
	return teamScopedResources[resourceType]
}

// ReassignOwnership changes the team owner of a resource (admin only)
func (h *ProxyHandler) ReassignOwnership(c *gin.Context) {
	jwtRole := middleware.GetRole(c)
	ui := middleware.GetUserInstance(c)
	isSuperAdmin := jwtRole == models.RoleSuperAdmin
	isInstanceAdmin := !isSuperAdmin && ui != nil && ui.Role == models.RoleInstanceAdmin
	if !isSuperAdmin && !isInstanceAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Only admins can reassign ownership"})
		return
	}

	instanceID := middleware.GetInstanceID(c)
	if instanceID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instance ID required"})
		return
	}

	resourceType := c.Param("resource_type")
	resourceID := c.Param("resource_id")
	if !reassignableType(resourceType) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This resource type is not owned by a team"})
		return
	}

	// A pointer, so that an omitted team_id (nil) stays an error while an
	// explicitly empty one means "detach this resource from its team". A plain
	// string with binding:"required" cannot tell those two apart.
	var body struct {
		TeamID *string `json:"team_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "team_id is required"})
		return
	}

	action := ownershipActionFor(body.TeamID)
	if action == ownershipInvalid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "team_id is required"})
		return
	}

	// Detaching leaves the resource unowned, which puts it out of reach of
	// every non-admin until an admin assigns it again — see teamScope.mayAccess.
	if action == ownershipDetach {
		if err := h.ownershipService.DeleteOwner(
			c.Request.Context(), instanceID, resourceType, resourceID,
		); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to unassign: " + err.Error()})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"message":       "Ownership removed",
			"resource_type": resourceType,
			"resource_id":   resourceID,
			"team_id":       "",
		})
		return
	}

	err := h.ownershipService.SetOwner(c.Request.Context(), &models.Ownership{
		InstanceID:   instanceID,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		TeamID:       *body.TeamID,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reassign: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":       "Ownership reassigned",
		"resource_type": resourceType,
		"resource_id":   resourceID,
		"team_id":       *body.TeamID,
	})
}

// fetchServiceUpstreams maps each service id to the upstream it points at.
//
// A route that names a service reaches whatever upstream that service points
// at, and both the upstream filter and the Upstream column have to see it. A
// service carrying its upstream inline is recorded as such: it has no id to
// match, but its routes do reach a backend.
func fetchServiceUpstreams(ctx context.Context, instance *models.Instance) (serviceUpstreams, error) {
	resp, err := adminGet(ctx, instance, "/services")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("services returned %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return parseServiceUpstreams(body)
}

// serviceLookupWarning names the caveat rather than spelling it out.
//
// A sentence here would be English for everyone: CLAUDE.md's i18n rule covers
// .ts/.tsx, so nothing would have caught a German operator reading a translated
// title above an untranslated body. The client resolves this code through its
// own catalogue, and an unknown one falls back to something readable rather
// than to a missing-key string.
//
// The gateway address stays out of it either way — see the health endpoint's
// own reason for keeping it out of what a non-admin can read.
const serviceLookupWarning = "service_lookup_failed"

// serviceColumnWarning is the same failure on a list with no upstream filter.
// Nothing is missing from it, but routes that reach their upstream only
// through a service cannot say which, and their rows read as reaching none.
const serviceColumnWarning = "service_upstream_unresolved"

// parseServiceUpstreams maps each service id to the upstream it points at.
//
// Ids are decoded loosely on purpose: APISIX keeps whichever JSON type they
// arrived as, so one service created with a numeric id used to abort the decode
// of the whole list and leave every service-bound route out of the filter.
//
// A service carrying its upstream inline is recorded with no id; one reaching
// no upstream at all is left out.
func parseServiceUpstreams(body []byte) (serviceUpstreams, error) {
	// `list` is decoded loosely because APISIX answers an empty collection with
	// an object rather than an array — the quirk src/config/req.ts already works
	// around in the browser. Insisting on an array would report "results are
	// missing" to an operator whose gateway simply has no services.
	var payload struct {
		List any `json:"list"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}

	rows, ok := payload.List.([]any)
	if !ok {
		// An object, or absent: either way there is nothing to map, and nothing
		// went wrong.
		return serviceUpstreams{}, nil
	}

	mapped := make(serviceUpstreams, len(rows))
	for _, row := range rows {
		entry, ok := row.(map[string]any)
		if !ok {
			continue
		}
		value, ok := entry["value"].(map[string]any)
		if !ok {
			continue
		}
		id := idField(value, "id")
		if id == "" {
			continue
		}
		if upstreamID := idField(value, "upstream_id"); upstreamID != "" {
			mapped[id] = serviceUpstream{ID: upstreamID}
		} else if _, inline := value["upstream"]; inline {
			mapped[id] = serviceUpstream{Inline: true}
		}
	}
	return mapped, nil
}

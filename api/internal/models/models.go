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

package models

import (
	"encoding/json"
	"strings"
	"time"
)

// Instance type constants
const (
	InstanceTypeStandard  = "standard"
	InstanceTypeDecoupled = "decoupled"

	// NodeSourceNone: a gateway on its own.
	NodeSourceNone = "none"
	// NodeSourceStatic: a cluster whose nodes are entered by hand.
	NodeSourceStatic = "static"
	// NodeSourceDNS: a cluster whose nodes are found by DNS.
	NodeSourceDNS = "dns"

	NodeDNSSchemeHTTP  = "http"
	NodeDNSSchemeHTTPS = "https"
)

// Instance represents an APISIX instance configuration
type Instance struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	AdminAPIURL string `json:"admin_api_url"` // e.g., http://localhost:9180
	// AdminKey is the key of the Admin API at AdminAPIURL, and of no other. In
	// a standard cluster of servers entered by hand, that Admin API is one of
	// theirs, and this its key (Node.AdminKey).
	AdminKey   string `json:"admin_key"`
	GatewayURL string `json:"gateway_url"` // e.g., http://localhost:9080
	// Where this gateway serves APISIX's Control API, e.g.
	// http://localhost:9090. Optional, and empty for most gateways: APISIX
	// binds it to loopback inside the process by default, so exposing it is a
	// deliberate act. Health is read from it (#281), and a gateway without one
	// is a gateway whose health this dashboard cannot know - which is a
	// different thing from a gateway that is unwell.
	ControlAPIURL string `json:"control_api_url"`
	IsActive      bool   `json:"is_active"`
	Type          string `json:"type"` // standard or decoupled
	// NodeSource is where the instance's nodes come from: one of the
	// NodeSource* constants. Empty on a record written before it existed; read
	// it through Source.
	NodeSource string `json:"node_source,omitempty"`
	// NodeDNS is the name and port, host:port, whose addresses are the Control
	// APIs of the nodes, with NodeSourceDNS alone; NodeDNSScheme one of the
	// NodeDNSScheme* constants; NodeDNSGatewayPort the port each node serves
	// traffic on, 0 when it is not given.
	NodeDNS            string `json:"node_dns,omitempty"`
	NodeDNSScheme      string `json:"node_dns_scheme,omitempty"`
	NodeDNSGatewayPort int    `json:"node_dns_gateway_port,omitempty"`
	// DepartmentID and RegionID are the groups the instance is in, one for each
	// way of grouping (InstanceGrouping.Mode), of which one is shown. City is
	// asked with the region. Each may be empty, and may name a group that is
	// no more: the instance is then in none.
	DepartmentID string   `json:"department_id,omitempty"`
	RegionID     string   `json:"region_id,omitempty"`
	City         string   `json:"city,omitempty"`
	CreatedAt    NullTime `json:"created_at"`
	UpdatedAt    NullTime `json:"updated_at"`
}

// NodesFromDNS says the instance's nodes are found by DNS.
func (i *Instance) NodesFromDNS() bool {
	return i != nil && i.NodeSource == NodeSourceDNS
}

// HideNodeDNS takes away where the instance's nodes are found, which is their
// addresses to whoever can ask: they are the super admin's to read.
func (i *Instance) HideNodeDNS() {
	i.NodeDNS, i.NodeDNSScheme, i.NodeDNSGatewayPort = "", "", 0
}

// Source is where the instance's nodes come from. A record that does not say
// is a cluster when it can only be one, or when it already has nodes, which
// would otherwise go from the pages (clusters spec §7.1).
func (i *Instance) Source(hasNodes bool) string {
	switch {
	case i.NodeSource != "":
		return i.NodeSource
	case i.IsControlPlaneOnly() || hasNodes:
		return NodeSourceStatic
	}
	return NodeSourceNone
}

// IsCluster says the instance is several gateways: a decoupled one always is,
// a standard one when it is declared so.
func (i *Instance) IsCluster(hasNodes bool) bool {
	return i.Source(hasNodes) != NodeSourceNone
}

// IsControlPlaneOnly says the instance serves no traffic of its own: it is the
// control plane of a decoupled deployment, and the data planes are its nodes.
// The nodes of a standard cluster are full gateways sharing one etcd prefix,
// the registered one included.
func (i *Instance) IsControlPlaneOnly() bool {
	return i != nil && i.Type == InstanceTypeDecoupled
}

// DeploymentType is the instance's type. A record that does not say, one
// written before types existed, is a standard one (spec v3.0 §3.7).
func (i *Instance) DeploymentType() string {
	if i.Type == "" {
		return InstanceTypeStandard
	}
	return i.Type
}

// HasDeclaredServers says the instance is a standard cluster whose servers are
// entered by hand. Each has an Admin API, the instance's own being one's.
func (i *Instance) HasDeclaredServers() bool {
	return !i.IsControlPlaneOnly() && i.NodeSource == NodeSourceStatic
}

// NullTime is a timestamp a record may not have.
//
// The zero time is no date: it is what a record written before the dates existed
// holds (#300), and what one written without a date holds now. It serializes as
// null, so that no consumer can read it as a date - as "0001-01-01T00:00:00Z"
// was read, leaving the trap for a sort, an export or a script to learn for
// itself (#321).
//
// The rule lives on the type rather than at each read, so that neither a read
// path that forgets a helper nor a write that hands over a zero can put the year
// 1 back. A year of 1 or less counts as no date however it is written, which is
// where src/utils/record-date.ts draws the same line: an offset can make a zero
// time read as year 1 in one place and year 0 in another.
type NullTime time.Time

// IsZero reports that there is no date here.
func (t NullTime) IsZero() bool {
	when := time.Time(t)
	return when.IsZero() || when.UTC().Year() <= 1
}

// Time is the date, which is only meaningful when IsZero is false.
func (t NullTime) Time() time.Time { return time.Time(t) }

func (t NullTime) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(time.Time(t))
}

func (t *NullTime) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*t = NullTime{}
		return nil
	}
	var parsed time.Time
	if err := json.Unmarshal(data, &parsed); err != nil {
		return err
	}
	*t = NullTime(parsed)
	return nil
}

// User represents a dashboard user
type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
	Email        string `json:"email"`
	Role         string `json:"role"` // super_admin only
	// MustChangePassword forces the user through a password change before
	// they can use the rest of the API; set on admin-created accounts,
	// cleared by ChangePassword. Records written before this field existed
	// unmarshal to false, so existing users are never forced.
	MustChangePassword bool     `json:"must_change_password"`
	CreatedAt          NullTime `json:"created_at"`
	UpdatedAt          NullTime `json:"updated_at"`
}

// Team represents a group of users
type Team struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// UserInstance represents the role assignment between user and instance
type UserInstance struct {
	UserID     string
	InstanceID string
	// TeamIDs are the teams the user works for on this instance. For a
	// developer or a viewer they are the access boundary: what one of them
	// owns is what the user may see and change. An assignment held a single
	// team until #301, which left instance_admin as the only way to let
	// somebody work for two.
	TeamIDs []string
	// TeamRoles is the role in each team of TeamIDs: developer or viewer. One
	// role covered every team until #394, so that a viewer in one
	// team could not be a developer in another. Nil for an instance admin,
	// who is not a member of a team. A team it does not name has Role.
	TeamRoles map[string]string
	// Role is instance_admin, or for a developer or a viewer the strongest of
	// their team roles: the role every check that does not know which team a
	// request touches - the viewer gate, the resource-type table - applies.
	Role string
}

// userInstanceJSON is the record as it is stored and sent.
//
// team_id is the shape from before the list. It is read, because every record
// written before #301 holds it and nothing rewrites them; and it is still
// written, as the first team of the list, for the dashboard that reads one
// team and for a binary rolled back to before the list - both then see a team
// the user does have.
//
// A record may also hold a scope, tags and path prefixes, from before #377.
// Nothing ever applied one, so it is not read, and the next write of the
// assignment leaves it out.
//
// team_roles is the role in each team (#394). A record from before
// it has none, and every team has its role - which is what it meant. role is
// written as the strongest team role, so a binary from before the roles reads
// a role the user has in at least one team.
type userInstanceJSON struct {
	UserID     string            `json:"user_id"`
	InstanceID string            `json:"instance_id"`
	TeamIDs    []string          `json:"team_ids"`
	TeamID     string            `json:"team_id"`
	TeamRoles  map[string]string `json:"team_roles,omitempty"`
	Role       string            `json:"role"`
}

// UnmarshalJSON reads the list, or the single team of a record that predates
// it. Where both are present the list is the one that counts.
func (ui *UserInstance) UnmarshalJSON(data []byte) error {
	var raw userInstanceJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	teams := TeamIDsFrom(raw.TeamIDs, raw.TeamID)
	roles := TeamRolesFor(teams, raw.TeamRoles, raw.Role)
	role := raw.Role
	if strongest := StrongestRole(roles); strongest != "" {
		role = strongest
	}
	*ui = UserInstance{
		UserID:     raw.UserID,
		InstanceID: raw.InstanceID,
		TeamIDs:    teams,
		TeamRoles:  roles,
		Role:       role,
	}
	return nil
}

// MarshalJSON writes the list and, under the old name, its first team.
func (ui UserInstance) MarshalJSON() ([]byte, error) {
	teams := NormalizeTeamIDs(ui.TeamIDs)
	first := ""
	if len(teams) > 0 {
		first = teams[0]
	}
	roles := TeamRolesFor(teams, ui.TeamRoles, ui.Role)
	role := ui.Role
	if strongest := StrongestRole(roles); strongest != "" {
		role = strongest
	}
	return json.Marshal(userInstanceJSON{
		UserID:     ui.UserID,
		InstanceID: ui.InstanceID,
		TeamIDs:    teams,
		TeamID:     first,
		TeamRoles:  roles,
		Role:       role,
	})
}

// HasTeam reports whether the user works for teamID on this instance. The
// empty id is no team, and nobody has it.
func (ui UserInstance) HasTeam(teamID string) bool {
	if teamID == "" {
		return false
	}
	for _, id := range ui.TeamIDs {
		if id == teamID {
			return true
		}
	}
	return false
}

// RoleIn is the user's role in teamID: developer, viewer, or "" when it is
// not one of their teams. A team TeamRoles does not name has Role, as in a
// record from before the roles; an instance admin is in no team.
func (ui UserInstance) RoleIn(teamID string) string {
	if !ui.HasTeam(teamID) {
		return ""
	}
	if role, ok := ui.TeamRoles[teamID]; ok && IsTeamRole(role) {
		return role
	}
	if IsTeamRole(ui.Role) {
		return ui.Role
	}
	return ""
}

// WritableTeams are the teams the user is a developer in, in the order of
// TeamIDs. Nil when there are none.
func (ui UserInstance) WritableTeams() []string {
	var out []string
	for _, id := range ui.TeamIDs {
		if ui.RoleIn(id) == RoleDeveloper {
			out = append(out, id)
		}
	}
	return out
}

// IsTeamRole reports whether role is one a team member can hold.
func IsTeamRole(role string) bool {
	return role == RoleDeveloper || role == RoleViewer
}

// TeamRolesFor is the role in each of teamIDs: the one stored for it, or
// fallback. Entries for other teams are dropped. Nil for an instance admin,
// who is not a member of a team; never nil otherwise. One reading for a
// stored record and for a request.
func TeamRolesFor(teamIDs []string, stored map[string]string, fallback string) map[string]string {
	if fallback == RoleInstanceAdmin {
		return nil
	}
	out := make(map[string]string, len(teamIDs))
	for _, id := range teamIDs {
		switch {
		case IsTeamRole(stored[id]):
			out[id] = stored[id]
		case IsTeamRole(fallback):
			out[id] = fallback
		}
	}
	return out
}

// StrongestRole is developer if any team has it, else viewer if any has
// that, else "".
func StrongestRole(roles map[string]string) string {
	strongest := ""
	for _, role := range roles {
		if role == RoleDeveloper {
			return RoleDeveloper
		}
		if role == RoleViewer {
			strongest = RoleViewer
		}
	}
	return strongest
}

// TeamIDsFrom reads the teams out of the two shapes they are written in: the
// list, or the single team from before it. Where a list is present it is the
// one that counts - an empty one included: a client that sends [] beside a
// team it read back means no team, not that team. One reading for a stored
// record and for a request, so that the two cannot come to mean different
// things.
func TeamIDsFrom(list []string, single string) []string {
	if list == nil && single != "" {
		return []string{single}
	}
	return NormalizeTeamIDs(list)
}

// NormalizeTeamIDs returns the teams in the order given, without blanks or
// repeats. Never nil: the list is sent as [] rather than null.
func NormalizeTeamIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// TeamScopedResources are the APISIX resource types whose objects are owned by
// a team (tracked in the ownership store). Reads of these must be filtered to
// the caller's team for non-admins. Catalog endpoints like plugins/labels are
// not team-owned and are intentionally excluded so they are never filtered.
//
// Plugin configs, SSLs and protos each serve one team's traffic, so a viewer
// sees only their teams' (#455); only an admin writes them. Global rules and
// plugin metadata stay instance-wide: they act on all of the gateway's traffic,
// and hiding them would leave a team unable to tell why its routes behave as
// they do. Secrets are not here yet: /secrets/<manager>/<id> has two segments,
// and an ownership record keys a resource by one.
var TeamScopedResources = map[string]bool{
	"routes":          true,
	"services":        true,
	"upstreams":       true,
	"consumers":       true,
	"consumer_groups": true,
	"stream_routes":   true,
	"plugin_configs":  true,
	"ssls":            true,
	"protos":          true,
}

// Ownership tracks which team owns a specific resource on an instance
type Ownership struct {
	InstanceID   string `json:"instance_id"`
	ResourceType string `json:"resource_type"` // routes, services, upstreams
	ResourceID   string `json:"resource_id"`
	TeamID       string `json:"team_id"`
}

// IdPTypeKeycloak is the only identity provider type the dashboard supports.
const IdPTypeKeycloak = "keycloak"

// IdentityProvider is a Keycloak realm the dashboard provisions OIDC clients in.
// The admin service account is what the dashboard uses to call Keycloak's admin
// API; its secret is stored here and must never leave the backend.
type IdentityProvider struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Type              string   `json:"type"` // always IdPTypeKeycloak
	BaseURL           string   `json:"base_url"`
	Realm             string   `json:"realm"`
	AdminClientID     string   `json:"admin_client_id"`
	AdminClientSecret string   `json:"admin_client_secret"`
	ClientIDPrefix    string   `json:"client_id_prefix"` // only clients with this prefix are managed
	InstanceIDs       []string `json:"instance_ids"`     // instances this provider may create clients for
	// DevelopersCanCreate lets developers, not only admins, create clients.
	DevelopersCanCreate bool `json:"developers_can_create"`
	// RedirectDomains are the DNS names a developer's login client may redirect
	// to (the name itself or any subdomain). Set by a super admin: a developer
	// writes the hosts of their own routes, so those cannot bound a redirect.
	RedirectDomains []string `json:"redirect_domains"`
	// GatewayBaseURL, when set, is the server root the gateways reach Keycloak
	// at, written into the routes (discovery, introspection) in place of
	// BaseURL, which stays the address the backend calls.
	GatewayBaseURL string   `json:"gateway_base_url,omitempty"`
	CreatedAt      NullTime `json:"created_at"`
	UpdatedAt      NullTime `json:"updated_at"`
}

// LinkedTo reports whether the provider is linked to the given instance.
func (p IdentityProvider) LinkedTo(instanceID string) bool {
	for _, id := range p.InstanceIDs {
		if id == instanceID {
			return true
		}
	}
	return false
}

// IdPClientOptions are the switches chosen when a client is created.
type IdPClientOptions struct {
	PKCE              bool   `json:"pkce"`
	Validation        string `json:"validation"` // "introspection" | "jwks", token mode only
	ClientCredentials bool   `json:"client_credentials"`
}

// IdPClient is the registry entry for a Keycloak client the dashboard created.
// It records what was provisioned, not the secret: a client's secret is never
// stored and is read back from Keycloak when needed.
type IdPClient struct {
	IdPID        string `json:"idp_id"`
	InstanceID   string `json:"instance_id"`
	Realm        string `json:"realm"`
	Prefix       string `json:"prefix"`
	ClientID     string `json:"client_id"`
	KeycloakUUID string `json:"keycloak_uuid"`
	RouteID      string `json:"route_id"`
	// RouteCreateTime is the APISIX create_time of the route when the client
	// was made. A route re-created under the same id has another one, so it
	// does not inherit the client.
	RouteCreateTime int64            `json:"route_create_time"`
	Mode            string           `json:"mode"` // "login" | "token"
	Options         IdPClientOptions `json:"options"`
	RedirectURI     string           `json:"redirect_uri"`
	CreatedBy       string           `json:"created_by"`
	CreatedAt       NullTime         `json:"created_at"`
}

// IdPClientKey returns the etcd key of a registry entry: one per Keycloak client
// UUID, grouped under the provider that owns it.
func IdPClientKey(idpID, uuid string) string {
	return KeyPrefixIdPClients + idpID + "/" + uuid
}

// Role represents a role with permissions
type Role struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

// Role constants
const (
	RoleSuperAdmin    = "super_admin"
	RoleInstanceAdmin = "instance_admin"
	RoleDeveloper     = "developer"
	RoleViewer        = "viewer"
)

// Permission constants. Resource names match the APISIX admin-API path segments
// (plural where APISIX is plural) so a path like /admin/ssls/<id> can be checked
// against the "ssls:*" entry directly.
var RolePermissions = map[string][]string{
	RoleSuperAdmin:    {"*"},
	RoleInstanceAdmin: {"routes:*", "services:*", "upstreams:*", "consumers:*", "ssls:*", "plugin_configs:*", "protos:*", "global_rules:*", "consumer_groups:*", "secrets:*", "stream_routes:*", "plugin_metadata:*", "plugins:read", "labels:write", "labels:read"},
	RoleDeveloper:     {"routes:*", "services:*", "upstreams:*", "consumers:*", "consumer_groups:*", "stream_routes:*", "labels:read", "plugins:read"},
	RoleViewer:        {"routes:read", "services:read", "upstreams:read", "consumers:read", "ssls:read", "plugin_configs:read", "protos:read", "global_rules:read", "consumer_groups:read", "secrets:read", "stream_routes:read", "plugin_metadata:read", "labels:read", "plugins:read"},
}

// HasResourcePermission reports whether role is permitted to perform action
// against resourceType. action is "read" or "write". resourceType matches the
// APISIX path segment (e.g. "routes", "ssls", "global_rules"). Unknown roles
// deny.
func HasResourcePermission(role, resourceType, action string) bool {
	if role == RoleSuperAdmin {
		return true
	}
	perms, ok := RolePermissions[role]
	if !ok {
		return false
	}
	for _, p := range perms {
		if p == "*" {
			return true
		}
		res, rest, ok := strings.Cut(p, ":")
		if !ok || res != resourceType {
			continue
		}
		if rest == "*" || rest == action {
			return true
		}
	}
	return false
}

// Config keys stored in etcd
const (
	ConfigKeyAdminInitialized = "config/admin_initialized"
	ConfigKeyDefaultPassword  = "config/default_password"
	ConfigKeyPasswordPolicy   = "config/password_policy"
	// Set once the ownership records written before #455 for the types it made
	// team-owned are dropped (OwnershipService.DropRecordsFromBeforeTeamOwnership).
	ConfigKeyTeamOwnedSince455 = KeyPrefixConfig + "migrations/team_owned_since_455"
	ConfigKeyInstanceGrouping  = KeyPrefixConfig + "instance_grouping"
)

// The ways of grouping instances, one for the whole dashboard.
const (
	GroupingModeDepartment = "department"
	GroupingModeRegion     = "region"
)

// InstanceGrouping is how the instances are grouped on screen, and the groups
// they can be in (grouping spec §5.1). Both lists are kept
// whatever the mode, so that changing it and back loses nothing.
type InstanceGrouping struct {
	Mode string `json:"mode"` // one of the GroupingMode* constants
	// In the order they are shown in.
	Departments []InstanceGroup `json:"departments"`
	Regions     []InstanceGroup `json:"regions"`
	// Revision goes up by one at each save. A save names the one it was made
	// from, and is refused when another was made since.
	Revision int `json:"revision"`
}

// InstanceGroup is a department or a region.
type InstanceGroup struct {
	ID   string `json:"id"` // given by the backend
	Name string `json:"name"`
	// Default marks the group a new instance is offered, one in each list.
	Default bool `json:"default,omitempty"`
}

// KeyPrefix constants
const (
	KeyPrefixConfig        = "/config/"
	KeyPrefixInstances     = "/instances/"
	KeyPrefixUsers         = "/users/"
	KeyPrefixUserInstances = "/user_instances/"
	KeyPrefixRoles         = "/roles/"
	KeyPrefixTeams         = "/teams/"
	KeyPrefixOwnership     = "/ownership/"
	KeyPrefixLabels        = "/labels/"
	KeyPrefixNodes         = "/nodes/"
	KeyPrefixIdPs          = "/idps/"
	KeyPrefixIdPClients    = "/idp_clients/"
)

// Label represents a managed label key with allowed values
type Label struct {
	Key         string   `json:"key"`
	DisplayName string   `json:"display_name"`
	Color       string   `json:"color"`
	Values      []string `json:"values"`
	CreatedBy   string   `json:"created_by"`
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
}

// Why a gateway is not Connected, as a code rather than a sentence: the
// frontend puts it in the reader's language, which an English sentence written
// here could not be (#340).
const (
	// HealthCodeUnreachable: the probe of the Admin API failed.
	HealthCodeUnreachable = "unreachable"
	// HealthCodeNotRead: the refresh ran out of time before this gateway's turn,
	// so nothing is known about it (#330).
	HealthCodeNotRead = "not_read"
	// HealthCodeUnreadable: none of the Admin API reads could be used, which
	// covers a gateway that answered with something the dashboard cannot read
	// as well as one that did not answer (#286).
	HealthCodeUnreadable = "unreadable"
)

// InstanceHealth represents the connectivity status of an instance
type InstanceHealth struct {
	InstanceID string `json:"instance_id"`
	Name       string `json:"name"`
	// Deployment type: standard or decoupled (spec v3.0 §3.7). The frontend
	// renders it as a friendly label in the overview's instance-type column.
	Type string `json:"type"`
	// CreatedAt lets the overview sort its rows in registration order, the
	// same order the instances list is read in. Omitted for answers that do
	// not carry it (an older backend), where the overview falls back to id.
	CreatedAt NullTime  `json:"created_at,omitempty"`
	Status    string    `json:"status"` // Connected, Disconnected, Unknown
	LastCheck time.Time `json:"last_check"`
	// Code is set whenever Status is not Connected: one of the HealthCode*
	// constants.
	Code string `json:"code,omitempty"`
	// Error is the probe's own error, for a super_admin only: it quotes the
	// Admin API address (#309). Everyone else reads Code.
	Error string `json:"error,omitempty"`
	// NodeSource is the instance's, resolved: with Type, what kind of
	// deployment it is.
	NodeSource string `json:"node_source"`
	// Cluster health fields (added for decoupled instances)
	NodesActiveCount  int           `json:"nodes_active_count,omitempty"`
	NodeDisabledCount int           `json:"node_disabled_count,omitempty"`
	NodesHealthy      int           `json:"nodes_healthy,omitempty"`
	NodesDegraded     int           `json:"nodes_degraded,omitempty"`
	NodesUnreachable  int           `json:"nodes_unreachable,omitempty"`
	NodesUnknown      int           `json:"nodes_unknown,omitempty"`
	NodesLeftOut      int           `json:"nodes_left_out,omitempty"`
	ClusterHealth     ClusterHealth `json:"cluster_health,omitempty"`
	ClusterReason     ClusterReason `json:"cluster_reason,omitempty"`
	// Nodes lists each supervised node with its current state, for the
	// overview's expandable CP row (spec v3.0 §6.9 — all roles). It carries
	// states only: no URLs, no actions (§5.3 — the topology stays
	// super_admin-only).
	Nodes []InstanceNodeHealth `json:"nodes,omitempty"`
}

// WithoutNodes returns a copy of h without its cluster fields and node
// list: what the overview shows a user who is not a super admin.
func (h InstanceHealth) WithoutNodes() InstanceHealth {
	h.NodesActiveCount = 0
	h.NodeDisabledCount = 0
	h.NodesHealthy = 0
	h.NodesDegraded = 0
	h.NodesUnreachable = 0
	h.NodesUnknown = 0
	h.ClusterHealth = ""
	h.ClusterReason = ""
	h.NodesLeftOut = 0
	h.Nodes = nil
	return h
}

// SetCluster gives h the cluster fields of its instance.
func (h *InstanceHealth) SetCluster(s ClusterSummary) {
	h.NodesActiveCount = s.NodesActiveCount
	h.NodeDisabledCount = s.NodeDisabledCount
	h.NodesHealthy = s.NodesHealthy
	h.NodesDegraded = s.NodesDegraded
	h.NodesUnreachable = s.NodesUnreachable
	h.NodesUnknown = s.NodesUnknown
	h.NodesLeftOut = s.NodesLeftOut
	h.ClusterHealth = s.ClusterHealth
	h.ClusterReason = s.ClusterReason
}

// WithoutNodes returns a copy of d whose instances carry no cluster fields
// nor nodes. d itself is left alone: it is the overview every reader shares.
func (d *OverviewData) WithoutNodes() *OverviewData {
	if d == nil {
		return nil
	}
	out := *d
	if d.CurrentInstance != nil {
		current := d.CurrentInstance.WithoutNodes()
		out.CurrentInstance = &current
	}
	out.AllInstances = make([]InstanceHealth, len(d.AllInstances))
	for i, h := range d.AllInstances {
		out.AllInstances[i] = h.WithoutNodes()
	}
	return &out
}

// InstanceNodeHealth is the overview's read-only snapshot of one node.
type InstanceNodeHealth struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	State   string `json:"state"`
	// DegradedReason explains a degraded state: control_api_down,
	// gateway_down or gateway_tls_error (spec v3.0 §3.2).
	DegradedReason   string    `json:"degraded_reason,omitempty"`
	GatewayState     string    `json:"gateway_state,omitempty"`
	ControlReachable bool      `json:"control_reachable"`
	ConfigState      string    `json:"config_state,omitempty"`
	PluginsState     string    `json:"plugins_state,omitempty"`
	DisabledAt       *NullTime `json:"disabled_at"`
	DisabledReminder bool      `json:"disabled_reminder"`
	// The Admin API of a server of a standard cluster and how it is. Only in
	// the instance list's answer to the super admin (clusters spec §7.2):
	// nowhere else may an address be read.
	AdminAPIURL   string        `json:"admin_api_url,omitempty"`
	AdminAPIState AdminAPIState `json:"admin_api_state,omitempty"`
}

// ClusterSummary is the cluster line of an instance with supervised nodes:
// its state, the reason for a critical or degraded state, and the node
// counters. Disabled nodes count apart and in no other counter.
type ClusterSummary struct {
	ClusterHealth     ClusterHealth `json:"cluster_health"`
	ClusterReason     ClusterReason `json:"cluster_reason,omitempty"`
	NodesActiveCount  int           `json:"nodes_active_count"`
	NodeDisabledCount int           `json:"node_disabled_count"`
	NodesHealthy      int           `json:"nodes_healthy"`
	NodesDegraded     int           `json:"nodes_degraded"`
	NodesUnreachable  int           `json:"nodes_unreachable"`
	NodesUnknown      int           `json:"nodes_unknown"`
	// NodesLeftOut is how many more nodes DNS found than an instance may have.
	NodesLeftOut int `json:"nodes_left_out,omitempty"`
}

// ClusterNode is one node as GET /instances/:id/cluster shows it to every
// role on the instance: states only. It never carries an address or
// last_error, which reveal the internal network (spec v3.1 §5.3, #309).
type ClusterNode struct {
	InstanceNodeHealth
	// HasGateway says the node has a traffic address, so a route test can
	// target it - without saying what the address is.
	HasGateway     bool       `json:"has_gateway"`
	RoutesState    string     `json:"routes_state,omitempty"`
	ServicesState  string     `json:"services_state,omitempty"`
	UpstreamsState string     `json:"upstreams_state,omitempty"`
	DriftTypes     []string   `json:"drift_types,omitempty"`
	LastCheckAt    *time.Time `json:"last_check_at,omitempty"`
}

// InstanceCluster is the answer of GET /instances/:id/cluster.
type InstanceCluster struct {
	InstanceID string `json:"instance_id"`
	Type       string `json:"type"`
	// HasGateway says the instance has a traffic address of its own, for a
	// cluster its load balancer's, so a route test can go through it - without
	// saying what the address is.
	HasGateway bool `json:"has_gateway"`
	ClusterSummary
	Nodes []ClusterNode `json:"nodes"`
}

// InstanceDependencies describes everything that still references an instance.
// It is reported to the caller before an instance is deleted so the deletion's
// blast radius is explicit rather than silent.
//
// The gateway counts (Routes..StreamRoutes) come from the instance's Admin API
// and carry a number only when Reachable is true. "Reachable" here means every
// probe answered AND its response could be read as a count: a reply the
// dashboard cannot make sense of is reported as unknown, never as zero, because
// a zero tells the operator that deleting is harmless.
//
// The etcd-backed counts (UserAssignments, OwnershipRecords) are always exact.
type InstanceDependencies struct {
	Routes       int `json:"routes"`
	Services     int `json:"services"`
	Upstreams    int `json:"upstreams"`
	Consumers    int `json:"consumers"`
	StreamRoutes int `json:"stream_routes"`

	// UserAssignments counts /user_instances/<userID>/<instanceID> records that
	// would be orphaned by the deletion.
	UserAssignments int `json:"user_assignments"`
	// OwnershipRecords counts /ownership/<instanceID>/... records that would be
	// orphaned by the deletion.
	OwnershipRecords int `json:"ownership_records"`
	// Nodes counts the nodes entered by hand, deleted with the instance.
	Nodes int `json:"nodes"`

	// Reachable reports whether every gateway count could be established. When
	// false the counts above are unknown, not zero.
	Reachable bool `json:"reachable"`
	// Error explains why the gateway could not be counted, when Reachable is
	// false. "connection refused" and "status 401" call for entirely different
	// actions from the operator, so the reason is carried rather than collapsed
	// into the bool.
	Error string `json:"error,omitempty"`
}

// TotalGatewayResources returns how many resources still live on the gateway
// itself. Meaningful only when Reachable is true — when it is false this is 0
// because the counts are unknown, so never read it as "nothing is attached".
// Use RequiresConfirmation for that question; it handles the unknown case.
func (d InstanceDependencies) TotalGatewayResources() int {
	return d.Routes + d.Services + d.Upstreams + d.Consumers + d.StreamRoutes
}

// RequiresConfirmation reports whether deleting the instance would discard
// dashboard records or strand live gateway resources, and therefore must not
// proceed without an explicit force.
// An unreachable instance always requires confirmation: its gateway resource
// counts are unknown, so "nothing attached" cannot be established.
func (d InstanceDependencies) RequiresConfirmation() bool {
	if !d.Reachable {
		return true
	}
	return d.TotalGatewayResources() > 0 || d.UserAssignments > 0 || d.OwnershipRecords > 0 || d.Nodes > 0
}

// ResourceStats contains counts for APISIX resources
type ResourceStats struct {
	Routes    int `json:"routes"`
	Services  int `json:"services"`
	Upstreams int `json:"upstreams"`
}

// OverviewData aggregates data for the dashboard landing page
type OverviewData struct {
	TotalInstances  int `json:"total_instances"`
	ActiveInstances int `json:"active_instances"`
	// UncountedInstances is how many gateways have at least one count missing
	// from GlobalStats, so at least one of those totals understates what the
	// estate holds (#286). A gateway whose routes were read but whose services
	// were not is counted here and still contributes its routes: the totals
	// are a sum over what could be counted, and a sum that quietly leaves
	// something out reads as a smaller estate rather than as an incomplete
	// answer.
	UncountedInstances int              `json:"uncounted_instances"`
	GlobalStats        ResourceStats    `json:"global_stats"`
	CurrentInstance    *InstanceHealth  `json:"current_instance,omitempty"`
	InstanceStats      ResourceStats    `json:"instance_stats,omitempty"`
	AllInstances       []InstanceHealth `json:"all_instances"`
}

// PasswordPolicy is the admin-editable password policy, stored in etcd at
// ConfigKeyPasswordPolicy. Phase 1 enforces only the complexity fields; the
// history/expiry/lockout fields are stored but inert until later phases.
type PasswordPolicy struct {
	MinLength            int  `json:"min_length"`
	MaxLength            int  `json:"max_length"`
	RequireUppercase     bool `json:"require_uppercase"`
	RequireLowercase     bool `json:"require_lowercase"`
	RequireDigit         bool `json:"require_digit"`
	RequireSymbol        bool `json:"require_symbol"`
	HistoryDepth         int  `json:"history_depth"`
	ExpiryDays           int  `json:"expiry_days"`
	LockoutThreshold     int  `json:"lockout_threshold"`
	LockoutWindowMinutes int  `json:"lockout_window_minutes"`
}

// DefaultPasswordPolicy returns the built-in policy used when none is stored.
func DefaultPasswordPolicy() PasswordPolicy {
	return PasswordPolicy{
		MinLength:            12,
		MaxLength:            72,
		RequireUppercase:     true,
		RequireLowercase:     true,
		RequireDigit:         true,
		RequireSymbol:        true,
		HistoryDepth:         5,
		ExpiryDays:           90,
		LockoutThreshold:     5,
		LockoutWindowMinutes: 15,
	}
}

// Node represents a data plane node in a decoupled APISIX instance
type Node struct {
	ID            string `json:"id"`
	InstanceID    string `json:"instance_id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	GatewayURL    string `json:"gateway_url"`
	ControlAPIURL string `json:"control_api_url"`
	// AdminAPIURL is where this server of a standard cluster can be
	// configured, for when the cluster's own Admin API is down. Optional.
	AdminAPIURL string `json:"admin_api_url,omitempty"`
	// AdminKey is the key of this server's Admin API: each server has its own.
	// It is stored, and never sent to a browser: see WithoutSecrets.
	AdminKey string `json:"admin_key,omitempty"`
	// VerifiedAdminAPIURL is the AdminAPIURL found to hold the cluster's
	// configuration, and VerifiedAgainst the cluster's Admin API it was
	// compared with: both written by the dashboard alone, by
	// services.VerifyAdminAPI, and read by services.AdminAPIVerified.
	VerifiedAdminAPIURL string    `json:"verified_admin_api_url,omitempty"`
	VerifiedAgainst     string    `json:"verified_against,omitempty"`
	Tags                []string  `json:"tags"`
	Enabled             bool      `json:"enabled"` // spec v3.0 §4: disabled nodes are not probed nor counted
	DisabledAt          *NullTime `json:"disabled_at"`
	CreatedAt           NullTime  `json:"created_at"`
	UpdatedAt           NullTime  `json:"updated_at"`
	// TLSName is the name the certificate of a node found by DNS is for: its
	// address has none. Never stored, like the node.
	TLSName string `json:"-"`
}

// WithoutSecrets is a copy of the node as it is answered, without its admin
// key.
func (n Node) WithoutSecrets() Node {
	n.AdminKey = ""
	return n
}

// AdminAPIState is how the Admin API of a server of a standard cluster is
// (clusters spec §4.1). Empty until it is first checked.
type AdminAPIState string

const (
	AdminAPIStateUp            AdminAPIState = "up"
	AdminAPIStateDown          AdminAPIState = "down"
	AdminAPIStateKeyRefused    AdminAPIState = "key_refused"
	AdminAPIStateNotVerified   AdminAPIState = "not_verified"
	AdminAPIStateDifferent     AdminAPIState = "different"
	AdminAPIStateNotConfigured AdminAPIState = "not_configured"
)

// NodeState represents the overall state of a node
type NodeState string

const (
	NodeStateUnknown     NodeState = "unknown"
	NodeStateHealthy     NodeState = "healthy"
	NodeStateDegraded    NodeState = "degraded"
	NodeStateUnreachable NodeState = "unreachable"
	NodeStateDisabled    NodeState = "disabled"
)

// Why a node is degraded: exactly one of its two channels fails (spec v3.0
// §3.2).
const (
	// DegradedReasonControlAPIDown: the Control API does not answer 2xx, the
	// gateway does.
	DegradedReasonControlAPIDown = "control_api_down"
	// DegradedReasonGatewayDown: the gateway gives no HTTP response.
	DegradedReasonGatewayDown = "gateway_down"
	// DegradedReasonGatewayTLSError: the gateway's TLS handshake failed; the
	// listener may well run, with no certificate for the address used.
	DegradedReasonGatewayTLSError = "gateway_tls_error"
)

// ConfigSyncState represents configuration synchronization state
type ConfigSyncState string

const (
	ConfigSyncUnknown      ConfigSyncState = "unknown"
	ConfigSyncInSync       ConfigSyncState = "in_sync"
	ConfigSyncDriftPending ConfigSyncState = "drift_pending"
	ConfigSyncDrift        ConfigSyncState = "drift"
	ConfigSyncTooLarge     ConfigSyncState = "too_large"
	ConfigSyncNA           ConfigSyncState = "na"
)

// GatewayState represents the traffic channel state
type GatewayState string

const (
	GatewayStateUp            GatewayState = "up"
	GatewayStateDown          GatewayState = "down"
	GatewayStateTLSError      GatewayState = "tls_error"
	GatewayStateNotConfigured GatewayState = "not_configured"
	GatewayStateUnknown       GatewayState = "unknown"
)

// PluginSyncState represents plugin schema synchronization state
type PluginSyncState string

const (
	PluginSyncSame      PluginSyncState = "same"
	PluginSyncDifferent PluginSyncState = "different"
	PluginSyncNA        PluginSyncState = "na"
	PluginSyncUnknown   PluginSyncState = "unknown"
)

// ClusterHealth represents the overall health state of a node cluster
type ClusterHealth string

const (
	ClusterHealthAbsent   ClusterHealth = "absent"
	ClusterHealthUnknown  ClusterHealth = "unknown"
	ClusterHealthCritical ClusterHealth = "critical"
	ClusterHealthDegraded ClusterHealth = "degraded"
	ClusterHealthHealthy  ClusterHealth = "healthy"
)

// ClusterReason says why a cluster is critical or degraded.
type ClusterReason string

const (
	// ClusterReasonNoTraffic: no active node has its traffic channel up.
	ClusterReasonNoTraffic ClusterReason = "no_traffic"
	// ClusterReasonNodeDown: at least one active node is degraded or
	// unreachable.
	ClusterReasonNodeDown ClusterReason = "node_down"
	// ClusterReasonDrift: every node is up, but one holds a confirmed drift.
	ClusterReasonDrift ClusterReason = "drift"
	// ClusterReasonDNSFailed: the name the nodes are found from does not
	// exist, or DNS does not answer.
	ClusterReasonDNSFailed ClusterReason = "dns_failed"
	// ClusterReasonDNSEmpty: that name exists, and has no address.
	ClusterReasonDNSEmpty ClusterReason = "dns_empty"
)

// ConfigDiff is how one resource type of a node differs from the reference:
// the first ids (at most 20, sorted) and how many differ in all.
type ConfigDiff struct {
	IDs   []string `json:"ids"`
	Total int      `json:"total"`
	// Held is how many of the first IDs the reference still holds: those can
	// be opened. The others are left over on the node, deleted at the
	// reference.
	Held int `json:"held"`
}

// NodeStatusCache represents the cached status of a single node
type NodeStatusCache struct {
	State          NodeState `json:"state"`
	DegradedReason string    `json:"degraded_reason,omitempty"`
	// LastCheckAt is absent for a node never checked, one declared disabled.
	LastCheckAt time.Time `json:"last_check_at,omitzero"`
	LastError   string    `json:"last_error,omitempty"`
	ControlAPI  struct {
		Reachable bool  `json:"reachable"`
		LatencyMs int64 `json:"latency_ms"`
	} `json:"control_api"`
	Gateway struct {
		State      GatewayState `json:"state"`
		HTTPStatus int          `json:"http_status,omitempty"`
		LatencyMs  int64        `json:"latency_ms"`
	} `json:"gateway"`
	Config struct {
		State             ConfigSyncState `json:"state"`
		RoutesState       ConfigSyncState `json:"routes_state"`
		ServicesState     ConfigSyncState `json:"services_state"`
		UpstreamsState    ConfigSyncState `json:"upstreams_state"`
		DriftTypes        []string        `json:"drift_types,omitempty"`
		DriftCycles       int             `json:"drift_cycles"`
		MaxIndexRoutes    int64           `json:"max_index_routes"`
		MaxIndexServices  int64           `json:"max_index_services"`
		MaxIndexUpstreams int64           `json:"max_index_upstreams"`
		Behind            bool            `json:"behind,omitempty"`
		Ahead             bool            `json:"ahead,omitempty"`
		// Diff lists, per resource type, the ids the node holds otherwise
		// than the reference (spec v3.1 §3.7), for the super admin's drawer.
		Diff map[string]ConfigDiff `json:"diff,omitempty"`
	} `json:"config"`
	Plugins struct {
		State             PluginSyncState `json:"state"`
		SchemaFingerprint string          `json:"schema_fingerprint,omitempty"`
	} `json:"plugins"`
	AdminAPIState    AdminAPIState `json:"admin_api_state,omitempty"`
	DisabledReminder bool          `json:"disabled_reminder"`
}

// RouteTestTarget specifies where to send the test request
type RouteTestTarget struct {
	Type   string `json:"type"`              // instance, node, all_nodes
	NodeID string `json:"node_id,omitempty"` // required when type=node
}

// RouteTestResponse contains results from targeted route tests
type RouteTestResponse struct {
	Results []RouteTestResult `json:"results"`
}

// RouteTestResult contains the result of a single route test
type RouteTestResult struct {
	Target        string            `json:"target"`                   // "instance" or "node"
	NodeID        string            `json:"node_id,omitempty"`        // populated when target=node
	NodeName      string            `json:"node_name,omitempty"`      // populated when target=node
	Status        int               `json:"status,omitempty"`         // HTTP status code
	StatusText    string            `json:"status_text,omitempty"`    // HTTP status text
	Headers       map[string]string `json:"headers,omitempty"`        // response headers
	Body          string            `json:"body,omitempty"`           // response body (may be truncated)
	DurationMs    int64             `json:"duration_ms,omitempty"`    // request duration
	Error         string            `json:"error,omitempty"`          // error message if request failed; for a node, the super admin's only
	ErrorCode     string            `json:"error_code,omitempty"`     // one of RouteTestError*, whenever the request failed
	SkippedReason string            `json:"skipped_reason,omitempty"` // reason if not executed (e.g., no_gateway_url)
}

// Why a route test got no answer, for those who may not read the error itself:
// it quotes the address that was dialled.
const (
	RouteTestErrorTimeout     = "timeout"
	RouteTestErrorUnreachable = "unreachable"
)

// Error codes for route testing
const (
	ErrorCodeNodeNotFound            = "node_not_found"
	ErrorCodeNodeDisabled            = "node_disabled"
	ErrorCodeUnsafeMethodForAllNodes = "unsafe_method_for_all_nodes"
	// ErrorCodeAllNodesSuperAdminOnly: only a super admin may fan a test out
	// to every node (spec v3.0 §5.3, §7.2).
	ErrorCodeAllNodesSuperAdminOnly = "all_nodes_requires_super_admin"
	ErrorCodeNoGatewayURL           = "no_gateway_url"
	// ErrorCodeNoTestableNode: a test on all nodes, of an instance none of
	// whose enabled nodes has a traffic address.
	ErrorCodeNoTestableNode = "no_testable_node"
	// ErrorCodeNodeHasNoGateway: a test aimed at one node that has no traffic
	// address (spec v3.1 §7, 422).
	ErrorCodeNodeHasNoGateway = "node_has_no_gateway"
)

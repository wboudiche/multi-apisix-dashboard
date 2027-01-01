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
	"net/http"
	"slices"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// referenceOtherTeamCode marks a write refused because its body names a
// team-owned resource that is not of the written resource's team (#471).
const referenceOtherTeamCode = "reference_other_team"

const referenceOtherTeamMsg = "This resource names a service, upstream, plugin config, consumer group, SSL or proto of another team. Choose one of the resource's own team."

// errInvalidReferenceID is a reference by a number APISIX would not key as
// written: it reads numbers as doubles and prints them with %.14g, so 1e2
// names upstream 100, and checking "1e2" would check another resource than
// the one the gateway uses.
var errInvalidReferenceID = errors.New("invalid reference id")

// reference is a field of a resource's body that names another resource, by
// its path in the body, and the type of the resource it names. A "[]" step
// goes through every element of an array.
type reference struct {
	resourceType string
	field        []string
}

// inlineUpstreamCert is the client certificate of an upstream written inside
// the resource rather than referenced by id.
var inlineUpstreamCert = reference{"ssls", []string{"upstream", "tls", "client_cert_id"}}

// pluginReferences are the resources plugins name. traffic-split sends a
// share of the traffic to the upstreams of its rules, by id or inline;
// grpc-transcode reads the proto it names. A service's, a consumer's and a
// consumer group's plugins run on the routes they apply to, so theirs are
// read too.
var pluginReferences = []reference{
	{"upstreams", []string{"plugins", "traffic-split", "rules", "[]", "weighted_upstreams", "[]", "upstream_id"}},
	{"ssls", []string{"plugins", "traffic-split", "rules", "[]", "weighted_upstreams", "[]", "upstream", "tls", "client_cert_id"}},
	{"protos", []string{"plugins", "grpc-transcode", "proto_id"}},
}

// resourceReferences are, for each type a non-admin writes, the fields by
// which its body names a team-owned resource. A route bound to another team's
// service ran that team's plugins - its authentication, its rate limit, its
// openid-connect client - and one given its upstream sent traffic to that
// team's backend; a consumer in another team's group inherited that group's
// plugins, and an upstream given another team's client certificate presented
// that team's identity to its backend (#471).
var resourceReferences = map[string][]reference{
	"routes": append([]reference{
		{"services", []string{"service_id"}},
		{"upstreams", []string{"upstream_id"}},
		{"plugin_configs", []string{"plugin_config_id"}},
		inlineUpstreamCert,
	}, pluginReferences...),
	"stream_routes": {
		{"services", []string{"service_id"}},
		{"upstreams", []string{"upstream_id"}},
		inlineUpstreamCert,
	},
	"services": append([]reference{
		{"upstreams", []string{"upstream_id"}},
		inlineUpstreamCert,
	}, pluginReferences...),
	"upstreams": {
		{"ssls", []string{"tls", "client_cert_id"}},
	},
	"consumers": append([]reference{
		{"consumer_groups", []string{"group_id"}},
	}, pluginReferences...),
	"consumer_groups": pluginReferences,
}

// referenced is one resource a body names.
type referenced struct {
	resourceType, id string
}

// checksReferences reports whether a write is one whose body is checked for
// the resources it names: a POST or PUT of one of the resourceReferences
// types, not of something beneath a resource (a consumer's credential names
// none).
func checksReferences(method, resourceType, path string) bool {
	if method != http.MethodPost && method != http.MethodPut {
		return false
	}
	return resourceReferences[resourceType] != nil && !beneathResource(path)
}

// valuesAt answers what the body holds at field, every element of an array
// at a "[]" step.
func valuesAt(value any, field []string) []any {
	if len(field) == 0 {
		return []any{value}
	}
	if field[0] == "[]" {
		items, _ := value.([]any)
		var out []any
		for _, item := range items {
			out = append(out, valuesAt(item, field[1:])...)
		}
		return out
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	next, ok := obj[field[0]]
	if !ok {
		return nil
	}
	return valuesAt(next, field[1:])
}

// referencedResources reads the resources a body of resourceType names, each
// once. APISIX takes an id as a string or an integer; anything else names
// nothing it would accept, and a number it would not key as written is
// errInvalidReferenceID. Given a body canonicalObject re-marshalled, it reads
// what the gateway will.
func referencedResources(resourceType string, body []byte) ([]referenced, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var resource map[string]any
	if decoder.Decode(&resource) != nil {
		return nil, nil
	}
	var refs []referenced
	for _, ref := range resourceReferences[resourceType] {
		for _, value := range valuesAt(resource, ref.field) {
			id := ""
			switch v := value.(type) {
			case string:
				id = v
			case json.Number:
				if !apisixIntegerID(v.String()) {
					return nil, errInvalidReferenceID
				}
				id = v.String()
			}
			if r := (referenced{ref.resourceType, id}); id != "" && !slices.Contains(refs, r) {
				refs = append(refs, r)
			}
		}
	}
	return refs, nil
}

// newReferences answers the resources a non-admin's write names that the
// resource it replaces did not. A reference already there stays whatever
// became of what it names since - reassigned to another team - so that the
// resource can still be edited, as a client already on it does (#464).
func (h *ProxyHandler) newReferences(ctx context.Context, instance *models.Instance, method, resourceType, resourceID, path string, body []byte) ([]referenced, error) {
	refs, err := referencedResources(resourceType, body)
	if err != nil || len(refs) == 0 || method != http.MethodPut || resourceID == "" {
		return refs, err
	}
	stored, err := h.storedValue(ctx, instance, path)
	if err != nil {
		return nil, err
	}
	// What the gateway stored was keyed by APISIX already: a number in it is
	// what it names. One it reads as another is left out, and so checked.
	held, _ := referencedResources(resourceType, stored)
	return slices.DeleteFunc(refs, func(r referenced) bool { return slices.Contains(held, r) }), nil
}

// referenceRefused reports whether one of refs is not recorded as ownerTeam's.
// One of another team, one with no team and one that does not exist are
// refused alike, with the same answer: the refusal says nothing of which ids
// exist, nor of whose they are.
func (h *ProxyHandler) referenceRefused(ctx context.Context, instanceID string, refs []referenced, ownerTeam string) (bool, error) {
	for _, r := range refs {
		team, err := h.getOwner(ctx, instanceID, r.resourceType, r.id)
		if err != nil {
			return false, err
		}
		if team == "" || team != ownerTeam {
			return true, nil
		}
	}
	return false, nil
}

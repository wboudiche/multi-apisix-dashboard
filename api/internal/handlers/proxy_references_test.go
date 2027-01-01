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
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// newReferenceFixture adds to the OIDC fixture one resource of each
// referenced type per team, one with no team, and resources that already name
// another team's.
func newReferenceFixture(t *testing.T) *oidcProxyFixture {
	t.Helper()
	f := newOIDCProxyFixture(t)
	ctx := context.Background()
	held := map[string]struct{ body, team string }{
		"services/s0":        {`{"id":"s0"}`, ""},
		"services/7":         {`{"id":"7"}`, "t2"},
		"upstreams/up1":      {`{"id":"up1"}`, "t1"},
		"upstreams/up2":      {`{"id":"up2"}`, "t2"},
		"plugin_configs/pc2": {`{"id":"pc2"}`, "t2"},
		"consumer_groups/g2": {`{"id":"g2"}`, "t2"},
		"ssls/ssl1":          {`{"id":"ssl1"}`, "t1"},
		"ssls/ssl2":          {`{"id":"ssl2"}`, "t2"},
		"stream_routes/sr1":  {`{"id":"sr1"}`, "t1"},
		"protos/pr1":         {`{"id":"pr1"}`, "t1"},
		"protos/pr2":         {`{"id":"pr2"}`, "t2"},
		// 1e2 is t1's, and the one APISIX reads it as is t2's.
		"upstreams/1e2": {`{"id":"1e2"}`, "t1"},
		"upstreams/100": {`{"id":"100"}`, "t2"},
		// A t1 route bound to t2's service, from before #471 or from a
		// reassignment since.
		"routes/r3": {`{"id":"r3","uri":"/r3","service_id":"s2"}`, "t1"},
	}
	for key, v := range held {
		f.stored[key] = v.body
		if v.team == "" {
			continue
		}
		typ, id, _ := strings.Cut(key, "/")
		if err := f.owners.SetOwner(ctx, &models.Ownership{InstanceID: "i1", ResourceType: typ, ResourceID: id, TeamID: v.team}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// A write must not name what another team owns: a route bound to another
// team's service runs that team's plugins, and one given its upstream sends
// traffic to that team's backend (#471).
func TestProxyRefusesAnotherTeamsReference(t *testing.T) {
	acting := func(team string) proxyCaller { c := devT1T2; c.team = team; return c }
	t1 := acting("t1")
	admin := proxyCaller{role: models.RoleSuperAdmin, team: "t1"}
	cases := []struct {
		name         string
		who          proxyCaller
		method, path string
		body         string
		status       int
	}{
		{"route, t2 service", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":"s2"}`, 403},
		{"route, t1 service", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":"s1"}`, 200},
		{"route, t2 service by integer id", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":7}`, 403},
		{"route, service with no team", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":"s0"}`, 403},
		{"route, service that does not exist", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":"nope"}`, 403},
		{"route, t2 upstream", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream_id":"up2"}`, 403},
		{"route, t1 upstream", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream_id":"up1"}`, 200},
		{"route, t2 plugin config", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","plugin_config_id":"pc2"}`, 403},
		{"route, t1 plugin config", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","plugin_config_id":"pc1"}`, 200},
		{"route, inline upstream with t2 client cert", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream":{"nodes":{"a:80":1},"tls":{"client_cert_id":"ssl2"}}}`, 403},
		{"route, inline upstream with t1 client cert", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream":{"nodes":{"a:80":1},"tls":{"client_cert_id":"ssl1"}}}`, 200},
		{"route, one of three references t2's", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":"s1","upstream_id":"up1","plugin_config_id":"pc2"}`, 403},
		{"new route by POST, t2 service", t1, http.MethodPost, "/routes", `{"uri":"/x","service_id":"s2"}`, 403},
		{"new route by POST, t1 service", t1, http.MethodPost, "/routes", `{"uri":"/x","service_id":"s1"}`, 201},
		{"new route by PUT, t2 service", t1, http.MethodPut, "/routes/n1", `{"uri":"/x","service_id":"s2"}`, 403},
		{"collection PUT naming r1, t2 service", t1, http.MethodPut, "/routes", `{"id":"r1","uri":"/x","service_id":"s2"}`, 403},
		// The route's team decides, not the one acting: r2 is t2's.
		{"t2 route acting t1, t1 service", t1, http.MethodPut, "/routes/r2", `{"uri":"/x","service_id":"s1"}`, 403},
		{"t2 route acting t1, t2 service", t1, http.MethodPut, "/routes/r2", `{"uri":"/x","service_id":"s2"}`, 200},
		// What the route already named stays; what it adds is checked.
		{"route keeping its t2 service", t1, http.MethodPut, "/routes/r3", `{"uri":"/r3","service_id":"s2"}`, 200},
		{"route keeping its t2 service, adding t2 upstream", t1, http.MethodPut, "/routes/r3", `{"uri":"/r3","service_id":"s2","upstream_id":"up2"}`, 403},
		{"stream route, t2 service", t1, http.MethodPut, "/stream_routes/sr1", `{"service_id":"s2"}`, 403},
		{"stream route, t2 upstream", t1, http.MethodPut, "/stream_routes/sr1", `{"upstream_id":"up2"}`, 403},
		{"stream route, t1 upstream", t1, http.MethodPut, "/stream_routes/sr1", `{"upstream_id":"up1"}`, 200},
		{"service, t2 upstream", t1, http.MethodPut, "/services/s1", `{"upstream_id":"up2"}`, 403},
		{"service, t1 upstream", t1, http.MethodPut, "/services/s1", `{"upstream_id":"up1"}`, 200},
		{"service, inline upstream with t2 client cert", t1, http.MethodPut, "/services/s1", `{"upstream":{"nodes":{"a:80":1},"tls":{"client_cert_id":"ssl2"}}}`, 403},
		{"consumer, t2 group", t1, http.MethodPut, "/consumers/u1", `{"username":"u1","group_id":"g2"}`, 403},
		{"consumer, t1 group", t1, http.MethodPut, "/consumers/u1", `{"username":"u1","group_id":"g1"}`, 200},
		{"upstream, t2 client cert", t1, http.MethodPut, "/upstreams/up1", `{"nodes":{"a:80":1},"tls":{"client_cert_id":"ssl2"}}`, 403},
		{"upstream, t1 client cert", t1, http.MethodPut, "/upstreams/up1", `{"nodes":{"a:80":1},"tls":{"client_cert_id":"ssl1"}}`, 200},
		{"route, traffic-split to t2 upstream", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","plugins":{"traffic-split":{"rules":[{"weighted_upstreams":[{"weight":1},{"upstream_id":"up2","weight":1}]}]}}}`, 403},
		{"route, traffic-split to t1 upstream", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","plugins":{"traffic-split":{"rules":[{"weighted_upstreams":[{"weight":1},{"upstream_id":"up1","weight":1}]}]}}}`, 200},
		{"route, traffic-split inline upstream with t2 client cert", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","plugins":{"traffic-split":{"rules":[{"weighted_upstreams":[{"upstream":{"nodes":{"a:80":1},"tls":{"client_cert_id":"ssl2"}},"weight":1}]}]}}}`, 403},
		{"service, traffic-split to t2 upstream", t1, http.MethodPut, "/services/s1", `{"plugins":{"traffic-split":{"rules":[{"weighted_upstreams":[{"upstream_id":"up2"}]}]}}}`, 403},
		{"consumer group, traffic-split to t2 upstream", t1, http.MethodPut, "/consumer_groups/g1", `{"plugins":{"traffic-split":{"rules":[{"weighted_upstreams":[{"upstream_id":"up2"}]}]}}}`, 403},
		{"consumer, traffic-split to t2 upstream", t1, http.MethodPut, "/consumers/u1", `{"username":"u1","plugins":{"traffic-split":{"rules":[{"weighted_upstreams":[{"upstream_id":"up2"}]}]}}}`, 403},
		{"route, grpc-transcode with t2 proto", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","plugins":{"grpc-transcode":{"proto_id":"pr2","service":"a.B","method":"M"}}}`, 403},
		{"route, grpc-transcode with t1 proto", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","plugins":{"grpc-transcode":{"proto_id":"pr1","service":"a.B","method":"M"}}}`, 200},
		// APISIX reads 1e2 as 100: the id checked must be the one it uses.
		{"route, upstream id in exponent form", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream_id":1e2}`, 400},
		{"route, upstream id as 100.0", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream_id":100.0}`, 400},
		{"route, upstream id 1e2 as a string", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream_id":"1e2"}`, 200},
		{"route, t2 upstream by integer id", t1, http.MethodPut, "/routes/r1", `{"uri":"/x","upstream_id":100}`, 403},
		{"route, no reference", t1, http.MethodPut, "/routes/r1", `{"uri":"/x"}`, 200},
		{"admin, route, t2 service", admin, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":"s2"}`, 200},
		{"admin, consumer, t2 group", admin, http.MethodPut, "/consumers/u1", `{"username":"u1","group_id":"g2"}`, 200},
	}
	for _, tc := range cases {
		f := newReferenceFixture(t)
		w := f.send(t, tc.who, tc.method, tc.path, tc.body)
		if w.Code != tc.status {
			t.Errorf("%s: status %d: %s", tc.name, w.Code, w.Body)
			continue
		}
		if tc.status == 400 && len(f.forwarded) != 0 {
			t.Errorf("%s: the write reached the gateway: %v", tc.name, f.forwarded)
		}
		if tc.status != 403 {
			continue
		}
		if len(f.forwarded) != 0 {
			t.Errorf("%s: the write reached the gateway: %v", tc.name, f.forwarded)
		}
		var got struct{ Code string }
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		if got.Code != referenceOtherTeamCode {
			t.Errorf("%s: code %q, want %q", tc.name, got.Code, referenceOtherTeamCode)
		}
	}
}

// Another team's resource, one with no team and one that does not exist are
// refused with the same answer: the refusal tells nothing of which ids exist.
func TestProxyReferenceRefusalSaysNothingOfTheID(t *testing.T) {
	who := devT1T2
	who.team = "t1"
	var first string
	for _, id := range []string{"s2", "s0", "nope"} {
		f := newReferenceFixture(t)
		w := f.send(t, who, http.MethodPut, "/routes/r1", `{"uri":"/x","service_id":"`+id+`"}`)
		if first == "" {
			first = w.Body.String()
		} else if w.Body.String() != first {
			t.Errorf("%s: %s, want the same answer as for s2: %s", id, w.Body, first)
		}
	}
}

// A stored resource the check cannot read is not a licence to write: it
// fails closed.
func TestProxyReferenceCheckFailsClosed(t *testing.T) {
	f := newReferenceFixture(t)
	f.getFails["routes/r3"] = true
	who := devT1T2
	who.team = "t1"
	w := f.send(t, who, http.MethodPut, "/routes/r3", `{"uri":"/r3","service_id":"s2"}`)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(f.forwarded) != 0 {
		t.Errorf("the write reached the gateway: %v", f.forwarded)
	}
}

func TestReferencedResources(t *testing.T) {
	cases := []struct {
		typ, body string
		want      []referenced
		invalid   bool
	}{
		{"routes", `{"service_id":"s","upstream_id":"u","plugin_config_id":"p"}`,
			[]referenced{{"services", "s"}, {"upstreams", "u"}, {"plugin_configs", "p"}}, false},
		{"routes", `{"service_id":12}`, []referenced{{"services", "12"}}, false},
		{"routes", `{"service_id":""}`, nil, false},
		{"routes", `{"service_id":true}`, nil, false},
		{"routes", `{"upstream":{"tls":{"client_cert_id":"c"}}}`, []referenced{{"ssls", "c"}}, false},
		{"routes", `{"upstream":"x"}`, nil, false},
		{"upstreams", `{"tls":{"client_cert_id":"c"}}`, []referenced{{"ssls", "c"}}, false},
		{"consumers", `{"group_id":"g"}`, []referenced{{"consumer_groups", "g"}}, false},
		{"consumers", `{"service_id":"s"}`, nil, false},
		{"plugin_configs", `{"service_id":"s"}`, nil, false},
		{"routes", ``, nil, false},
		{"routes", `{"service_id":1e2}`, nil, true},
		{"routes", `{"service_id":2.0}`, nil, true},
		{"routes", `{"plugins":{"traffic-split":{"rules":[{"weighted_upstreams":[{"upstream_id":"a"},{"upstream_id":"b"}]},{"weighted_upstreams":[{"upstream_id":"a"}]}]}}}`,
			[]referenced{{"upstreams", "a"}, {"upstreams", "b"}}, false},
		{"routes", `{"plugins":{"traffic-split":{"rules":"x"}}}`, nil, false},
		{"consumer_groups", `{"plugins":{"grpc-transcode":{"proto_id":3}}}`, []referenced{{"protos", "3"}}, false},
		{"stream_routes", `{"plugins":{"grpc-transcode":{"proto_id":"p"}}}`, nil, false},
	}
	for _, tc := range cases {
		got, err := referencedResources(tc.typ, []byte(tc.body))
		if (err != nil) != tc.invalid || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %s: %v %v, want %v (invalid %v)", tc.typ, tc.body, got, err, tc.want, tc.invalid)
		}
	}
}

func TestChecksReferences(t *testing.T) {
	cases := []struct {
		method, typ, path string
		want              bool
	}{
		{http.MethodPut, "routes", "/routes/r1", true},
		{http.MethodPost, "routes", "/routes", true},
		{http.MethodDelete, "routes", "/routes/r1", false},
		{http.MethodGet, "routes", "/routes/r1", false},
		{http.MethodPut, "consumers", "/consumers/u1", true},
		{http.MethodPut, "consumers", "/consumers/u1/credentials/c1", false},
		{http.MethodPut, "plugin_configs", "/plugin_configs/p1", false},
		{http.MethodPut, "ssls", "/ssls/s1", false},
	}
	for _, tc := range cases {
		if got := checksReferences(tc.method, tc.typ, tc.path); got != tc.want {
			t.Errorf("%s %s: %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

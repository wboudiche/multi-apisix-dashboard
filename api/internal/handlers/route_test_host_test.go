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
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// adminAPIHolding answers the detail read of each resource it is given, keyed
// "routes/r-1": 500 for a nil one, and 404 for any other.
func adminAPIHolding(t *testing.T, resources map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value, ok := resources[strings.TrimPrefix(r.URL.Path, "/apisix/admin/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if value == nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"value": value})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// gatewayHosts is a gateway that notes the Host of each request.
func gatewayHosts(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Host)
		mu.Unlock()
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// Two teams may have the same path on two hosts. The Host header of a test
// chooses between them at the gateway, so a non-admin's must be one the route
// answers for: another one sent the test at the other team's route.
func TestRouteTest_HostOfTheRoute(t *testing.T) {
	const refused = http.StatusBadRequest
	bound := map[string]any{"uri": "/api/*", "host": "a.example.com"}
	several := map[string]any{"uri": "/api/*", "hosts": []string{"a.example.com", "*.Shop.example.com"}}
	tests := []struct {
		name    string
		route   map[string]any
		headers map[string]string
		role    string
		status  int
		code    string
	}{
		{name: "the route's host", route: bound, headers: map[string]string{"Host": "a.example.com"}, status: 200},
		{name: "in another case, with a port", route: bound, headers: map[string]string{"host": "A.Example.com:8443"}, status: 200},
		{name: "one of several", route: several, headers: map[string]string{"Host": "a.example.com"}, status: 200},
		{name: "under a wildcard", route: several, headers: map[string]string{"Host": "eu.pay.shop.example.com"}, status: 200},
		{name: "no Host", route: bound, headers: map[string]string{"X-Any": "b.example.com"}, status: 200},
		{name: "an empty Host", route: bound, headers: map[string]string{"Host": ""}, status: 200},

		{name: "another host", route: bound, headers: map[string]string{"Host": "b.example.com"}, status: refused, code: routeTestHostNotMatchedCode},
		{name: "the wildcard's own domain", route: several, headers: map[string]string{"Host": "shop.example.com"}, status: refused, code: routeTestHostNotMatchedCode},
		{name: "a second spelling", route: bound, headers: map[string]string{"Host": "a.example.com", "HOST": "b.example.com"}, status: refused, code: routeTestHostNotMatchedCode},
		// What could be read as one host here and as another further on.
		{name: "a host cut by a slash", route: several, headers: map[string]string{"Host": "b.example.com/x.shop.example.com"}, status: refused, code: routeTestHostNotMatchedCode},
		{name: "a port that is not one", route: bound, headers: map[string]string{"Host": "a.example.com:b.example.com"}, status: refused, code: routeTestHostNotMatchedCode},
		{name: "a route bound to no host", route: map[string]any{"uri": "/api/*"}, headers: map[string]string{"Host": "b.example.com"}, status: refused, code: routeTestHostNotMatchedCode},

		{name: "a service's host", route: map[string]any{"uri": "/api/*", "service_id": "s-1"}, headers: map[string]string{"Host": "svc.example.com"}, status: 200},
		{name: "a service whose id is a number", route: map[string]any{"uri": "/api/*", "service_id": 12345678}, headers: map[string]string{"Host": "svc.example.com"}, status: 200},
		{name: "another host than the service's", route: map[string]any{"uri": "/api/*", "service_id": "s-1"}, headers: map[string]string{"Host": "b.example.com"}, status: refused, code: routeTestHostNotMatchedCode},
		{name: "the service's host under a route with its own", route: map[string]any{"uri": "/api/*", "host": "a.example.com", "service_id": "s-1"}, headers: map[string]string{"Host": "svc.example.com"}, status: refused, code: routeTestHostNotMatchedCode},
		{name: "a service that cannot be read", route: map[string]any{"uri": "/api/*", "service_id": "broken"}, headers: map[string]string{"Host": "svc.example.com"}, status: http.StatusBadGateway, code: routeTestUnverifiedCode},

		{name: "an admin's", route: bound, headers: map[string]string{"Host": "b.example.com"}, role: models.RoleSuperAdmin, status: 200},
	}
	service := map[string]any{"hosts": []string{"svc.example.com"}}
	for _, tt := range tests {
		// With no target, and with one: two paths through the handler.
		for _, target := range []string{"", "instance"} {
			t.Run(tt.name+"/"+target, func(t *testing.T) {
				admin := adminAPIHolding(t, map[string]any{
					"routes/" + testRouteID: tt.route, "services/s-1": service, "services/12345678": service, "services/broken": nil,
				})
				gateway, hosts := gatewayHosts(t)
				role, ui := models.RoleDeveloper, &models.UserInstance{UserID: "u", InstanceID: "i-1", Role: models.RoleDeveloper, TeamIDs: []string{myTeam}}
				if tt.role != "" {
					role, ui = tt.role, nil
				}
				request := map[string]any{"route_id": testRouteID, "method": "GET", "path": "/api/x", "headers": tt.headers}
				if target != "" {
					request["target"] = map[string]string{"type": target}
				}
				body, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}

				w := callTestRoute(t, stubOwners{owners: map[string]string{"i-1/routes/" + testRouteID: myTeam}},
					instanceFor(admin.URL, gateway.URL), role, ui, string(body))

				var got struct {
					Code string `json:"code"`
				}
				_ = json.Unmarshal(w.Body.Bytes(), &got)
				if w.Code != tt.status || got.Code != tt.code {
					t.Errorf("%d %q, want %d %q: %s", w.Code, got.Code, tt.status, tt.code, w.Body.String())
				}
				if sent := hosts(); (len(sent) > 0) != (tt.status == http.StatusOK) {
					t.Errorf("the gateway saw %v", sent)
				}
			})
		}
	}
}

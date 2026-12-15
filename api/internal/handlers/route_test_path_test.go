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
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// singleNode is a node service that holds one node.
type singleNode struct{ node *models.Node }

func (o singleNode) GetNode(context.Context, string, string) (*models.Node, error) {
	return o.node, nil
}

func (o singleNode) ListNodes(context.Context, string) ([]*models.Node, error) {
	return []*models.Node{o.node}, nil
}

// TestRouteTestSendsThePathAsTyped: whatever is tested through, the gateway is
// sent the path that was checked. Decoded on the way, "%252e%252e" left as
// "%2e%2e", which the gateway reads as "..": a developer's "/mine/*" reached
// the routes of every other team (#311).
func TestRouteTestSendsThePathAsTyped(t *testing.T) {
	for _, tt := range []struct{ uri, path, want string }{
		{"/search", "/search?q=abc", "/search?q=abc"},
		{"/search", "/search?q=a%26b", "/search?q=a%26b"},
		{"/files/*", "/files/a%3Fb", "/files/a%3Fb"},
		{"/files/*", "/files/a%25b", "/files/a%25b"},
		{"/files/*", "/files/a%2Fb", "/files/a%2Fb"},
		{"/mine/*", "/mine/%252e%252e/victim", "/mine/%252e%252e/victim"},
		{"/mine/*", "/mine/%252e%252e%252fvictim", "/mine/%252e%252e%252fvictim"},
		// Refused, and never sent.
		{"/mine/*", "/mine/../victim", ""},
		{"/mine/*", "/mine/%2e%2e/victim", ""},
	} {
		for _, target := range []string{"", "instance", "node", "all_nodes"} {
			t.Run(target+" "+tt.path, func(t *testing.T) {
				adminAPI := adminAPIWithRoute(t, testRouteID, map[string]any{"uri": tt.uri})
				gateway, reached := gatewayThatAnswers(t)
				instance := instanceFor(adminAPI.URL, gateway.URL)
				node := &models.Node{ID: "n", InstanceID: instance.ID, Enabled: true, GatewayURL: gateway.URL}

				body := map[string]any{"route_id": testRouteID, "method": "GET", "path": tt.path}
				role := models.RoleDeveloper
				if target != "" {
					body["target"] = map[string]any{"type": target, "node_id": node.ID}
				}
				if target == "all_nodes" {
					role = models.RoleSuperAdmin
				}
				raw, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				gin.SetMode(gin.TestMode)
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/test-route", strings.NewReader(string(raw)))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Set(middleware.InstanceKey, instance)
				c.Set(middleware.RoleKey, role)
				c.Set(middleware.UserInstanceKey, &models.UserInstance{Role: role, TeamIDs: []string{myTeam}})
				owners := stubOwners{owners: map[string]string{"i-1/routes/" + testRouteID: myTeam}}
				NewRouteTestHandler(owners, singleNode{node}, stubConfig{}).TestRoute(c)

				var want []string
				status := http.StatusBadRequest
				if tt.want != "" {
					want, status = []string{"GET " + tt.want}, http.StatusOK
				}
				if w.Code != status || !slices.Equal(*reached, want) {
					t.Errorf("answered %d, the gateway was sent %q, want %d, %q: %s", w.Code, *reached, status, want, w.Body)
				}
			})
		}
	}
}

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
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// runTargeted runs testRouteTargeted as a role, through the validation the
// fan-out helpers' own tests skip.
func runTargeted(t *testing.T, role, method string, target models.RouteTestTarget) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	gw := newMockGateway(t, http.StatusOK, `{}`, 0)
	handler := newTestHandler(&mockOwnerReader{}, &mockNodeReader{
		nodesList: map[string][]*models.Node{
			"instance1": {{ID: "node1", InstanceID: "instance1", Name: "N1", Enabled: true, GatewayURL: gw.URL}},
		},
	}, &mockConfigReader{})
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/test-route", nil)
	c.Set(middleware.RoleKey, role)
	handler.testRouteTargeted(c, &models.Instance{ID: "instance1"}, &TestRouteRequest{
		RouteID: "route1",
		Method:  method,
		Path:    "/test",
		Target:  &target,
	})
	return rec
}

// TestRouteTest_AllNodesIsSuperAdminOnly — spec v3.0 §5.3, §7.2: the fan-out
// to every node is the super admin's; every other role gets 403 with a code,
// before anything is sent.
func TestRouteTest_AllNodesIsSuperAdminOnly(t *testing.T) {
	for _, role := range []string{models.RoleInstanceAdmin, models.RoleDeveloper, models.RoleViewer, ""} {
		rec := runTargeted(t, role, http.MethodGet, models.RouteTestTarget{Type: "all_nodes"})
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), models.ErrorCodeAllNodesSuperAdminOnly) {
			t.Errorf("role %q: want 403 %s, got %d %s", role, models.ErrorCodeAllNodesSuperAdminOnly, rec.Code, rec.Body.String())
		}
	}
}

// TestRouteTest_AllNodesTakesSafeMethodsOnly — spec v3.0 §7.3: GET, HEAD and
// OPTIONS only, read from an allow-list, so a method the old deny-list did not
// name (TRACE, CONNECT, a custom one) is refused too.
func TestRouteTest_AllNodesTakesSafeMethodsOnly(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "DELETE", "PATCH", "TRACE", "CONNECT", "PURGE", "post"} {
		rec := runTargeted(t, models.RoleSuperAdmin, method, models.RouteTestTarget{Type: "all_nodes"})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), models.ErrorCodeUnsafeMethodForAllNodes) {
			t.Errorf("%s: want 400 %s, got %d %s", method, models.ErrorCodeUnsafeMethodForAllNodes, rec.Code, rec.Body.String())
		}
	}
	for _, method := range []string{"GET", "HEAD", "OPTIONS", "get"} {
		rec := runTargeted(t, models.RoleSuperAdmin, method, models.RouteTestTarget{Type: "all_nodes"})
		if strings.Contains(rec.Body.String(), models.ErrorCodeUnsafeMethodForAllNodes) {
			t.Errorf("%s is safe and must pass the method check, got %d %s", method, rec.Code, rec.Body.String())
		}
	}
}

// TestRouteTest_OneNodeIsNotSuperAdminOnly — spec amended 2026-12-02: the
// node target stays open to whoever may test the route.
func TestRouteTest_OneNodeIsNotSuperAdminOnly(t *testing.T) {
	rec := runTargeted(t, models.RoleDeveloper, http.MethodPost, models.RouteTestTarget{Type: "node", NodeID: "node1"})
	if strings.Contains(rec.Body.String(), models.ErrorCodeAllNodesSuperAdminOnly) {
		t.Errorf("a developer may test one node, got %d %s", rec.Code, rec.Body.String())
	}
}

// cgnatConfig is a mockConfigReader that blocks CGNAT.
type cgnatConfig struct{ mockConfigReader }

func (cgnatConfig) GetNodeBlockCGNAT() bool { return true }

// TestRouteTest_ClientTakesNodeBlockCGNAT — the route test reaches nodes
// through the same guard as the poller, so NODE_BLOCK_CGNAT applies to it.
func TestRouteTest_ClientTakesNodeBlockCGNAT(t *testing.T) {
	for _, tc := range []struct {
		cfg  configReader
		want bool
	}{{&mockConfigReader{}, false}, {&cgnatConfig{}, true}} {
		h := NewRouteTestHandler(&mockOwnerReader{}, &mockNodeReader{}, tc.cfg)
		builder, ok := h.clientBuilder.(*realClientBuilder)
		if !ok || builder.blockCGNAT != tc.want {
			t.Errorf("blockCGNAT: got %+v, want %v", h.clientBuilder, tc.want)
		}
	}
}

// TestRouteTest_OneNodeWithoutGateway — spec v3.1 §7: a test aimed at one
// node that has no traffic address is a 422 node_has_no_gateway, not an empty
// result; a node that does not exist is a 404 with its code.
func TestRouteTest_OneNodeWithoutGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := newTestHandler(&mockOwnerReader{}, &mockNodeReader{
		nodes: map[string]*models.Node{
			"instance1:bare": {ID: "bare", InstanceID: "instance1", Name: "Bare", Enabled: true},
		},
	}, &mockConfigReader{})

	run := func(nodeID string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/test-route", nil)
		c.Set(middleware.RoleKey, models.RoleDeveloper)
		handler.testRouteTargeted(c, &models.Instance{ID: "instance1"}, &TestRouteRequest{
			RouteID: "route1", Method: http.MethodGet, Path: "/test",
			Target: &models.RouteTestTarget{Type: "node", NodeID: nodeID},
		})
		return rec
	}

	if rec := run("bare"); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), models.ErrorCodeNodeHasNoGateway) {
		t.Errorf("want 422 %s, got %d %s", models.ErrorCodeNodeHasNoGateway, rec.Code, rec.Body.String())
	}
	if rec := run("ghost"); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), models.ErrorCodeNodeNotFound) {
		t.Errorf("want 404 %s, got %d %s", models.ErrorCodeNodeNotFound, rec.Code, rec.Body.String())
	}
}

// TestRouteTest_NodeAddressIsTheSuperAdmins: whoever else tests a route on a
// node reads its name and why it failed, never its address.
func TestRouteTest_NodeAddressIsTheSuperAdmins(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stopped := httptest.NewServer(http.NotFoundHandler())
	stopped.Close()
	hung := newMockGateway(t, http.StatusOK, "", 1500*time.Millisecond)
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.Write([]byte("short"))
	}))
	t.Cleanup(cut.Close)
	redirects := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://"+r.Host+"/elsewhere?a=b")
		w.WriteHeader(http.StatusMovedPermanently)
	}))
	t.Cleanup(redirects.Close)

	admin := newMockAdminAPI(t, map[string]apisixRoute{"route1": {URI: "/test"}})
	instance := &models.Instance{ID: "instance1", AdminAPIURL: admin.URL}

	for _, tt := range []struct {
		name, gateway, code, location string
	}{
		{"stopped", stopped.URL, models.RouteTestErrorUnreachable, ""},
		{"hung", hung.URL, models.RouteTestErrorTimeout, ""},
		{"cut short", cut.URL, models.RouteTestErrorUnreachable, ""},
		{"unreadable address", "http://127.0.0.1:%zz", models.RouteTestErrorUnreachable, ""},
		{"redirecting", redirects.URL, "", "/elsewhere?a=b"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			node := &models.Node{ID: "node1", InstanceID: "instance1", Name: "N1", Enabled: true, GatewayURL: tt.gateway}
			handler := newTestHandler(
				&mockOwnerReader{owners: map[string]string{"instance1:routes:route1": "team-a"}},
				&mockNodeReader{nodes: map[string]*models.Node{"instance1:node1": node}},
				&mockConfigReader{pollTimeout: 1})
			handler.clientBuilder = &realClientBuilder{}
			run := func(role string) (models.RouteTestResult, string) {
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/test-route", nil)
				c.Set(middleware.RoleKey, role)
				c.Set(middleware.UserInstanceKey, &models.UserInstance{Role: role, TeamIDs: []string{"team-a"}})
				handler.testRouteTargeted(c, instance, &TestRouteRequest{
					RouteID: "route1", Method: http.MethodGet, Path: "/test",
					Target: &models.RouteTestTarget{Type: "node", NodeID: "node1"},
				})
				var body models.RouteTestResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Results) != 1 {
					t.Fatalf("role %s: want one result, got %d %s", role, rec.Code, rec.Body.String())
				}
				return body.Results[0], rec.Body.String()
			}

			for _, role := range []string{models.RoleDeveloper, models.RoleInstanceAdmin} {
				result, body := run(role)
				if strings.Contains(body, "127.0.0.1") {
					t.Errorf("role %s reads the node's address: %s", role, body)
				}
				if result.ErrorCode != tt.code || result.Headers["Location"] != tt.location || result.NodeName != "N1" {
					t.Errorf("role %s: got %s", role, body)
				}
			}
			if result, body := run(models.RoleSuperAdmin); !strings.Contains(body, "127.0.0.1") && result.Error == "" {
				t.Errorf("the super admin must read the detail, got %s", body)
			}
		})
	}
}

// TestRouteTest_AnswerIsBounded: an answer is kept up to a limit.
func TestRouteTest_AnswerIsBounded(t *testing.T) {
	gw := newMockGateway(t, http.StatusOK, strings.Repeat("x", maxRouteTestBody+10), 0)
	result := newTestHandler(&mockOwnerReader{}, &mockNodeReader{}, &mockConfigReader{}).
		executeRouteTest(context.Background(), gw.URL, &TestRouteRequest{Method: http.MethodGet}, mustParsePath("/test"))
	if result.Error != "" || len(result.Body) != maxRouteTestBody {
		t.Errorf("want %d bytes, got %d, error %q", maxRouteTestBody, len(result.Body), result.Error)
	}
}

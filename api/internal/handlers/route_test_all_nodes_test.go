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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

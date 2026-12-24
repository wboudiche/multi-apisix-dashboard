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

// callCluster runs GET /instances/<pathID>/cluster as a role, with the
// instance rbac pinned (X-Instance-ID) set to headerID when not empty.
func callCluster(t *testing.T, handler *NodeHandler, pathID, role, headerID string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/instances/"+pathID+"/cluster", nil)
	c.Set(middleware.RoleKey, role)
	if headerID != "" {
		c.Set(middleware.InstanceIDKey, headerID)
	}
	c.Params = gin.Params{{Key: "id", Value: pathID}}
	handler.GetCluster(c)
	return rec
}

// createClusterNode adds a node to inst-1 as a super admin and returns its ID.
func createClusterNode(t *testing.T, handler *NodeHandler, body string) string {
	t.Helper()
	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin, body)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Node.ID == "" {
		t.Fatalf("bad create response: %v %s", err, rec.Body.String())
	}
	return created.Node.ID
}

// TestGetCluster_ViewerSeesStatesWithoutAddresses — spec v3.1 §5.2/§5.3: a
// viewer of the instance reads the cluster and node states, never an
// address nor last_error.
func TestGetCluster_ViewerSeesStatesWithoutAddresses(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	up := createClusterNode(t, handler,
		`{"name":"DP1","control_api_url":"http://127.0.0.1:19991","gateway_url":"http://127.0.0.1:19981"}`)
	down := createClusterNode(t, handler, `{"name":"DP2","control_api_url":"http://127.0.0.1:19992"}`)
	disabled := createClusterNode(t, handler, `{"name":"DP3","control_api_url":"http://127.0.0.1:19993"}`)
	if rec := callNode(t, handler, http.MethodPut, "/instances/inst-1/nodes/"+disabled, models.RoleSuperAdmin,
		`{"name":"DP3","control_api_url":"http://127.0.0.1:19993","enabled":false}`); rec.Code != http.StatusOK {
		t.Fatalf("disable failed: %d %s", rec.Code, rec.Body.String())
	}

	checked := time.Now().Add(-10 * time.Second)
	handler.statusCache.Update("inst-1", up, func(s *models.NodeStatusCache) {
		s.State = models.NodeStateHealthy
		s.LastCheckAt = checked
		s.ControlAPI.Reachable = true
		s.Gateway.State = models.GatewayStateUp
		s.Config.State = models.ConfigSyncInSync
		s.Config.RoutesState = models.ConfigSyncInSync
		s.Config.ServicesState = models.ConfigSyncInSync
		s.Config.UpstreamsState = models.ConfigSyncInSync
	})
	handler.statusCache.Update("inst-1", down, func(s *models.NodeStatusCache) {
		s.State = models.NodeStateUnreachable
		s.LastCheckAt = checked
		s.LastError = "dial tcp 10.1.2.3:9090: connect: connection refused"
	})

	rec := callCluster(t, handler, "inst-1", models.RoleViewer, "inst-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer must read the cluster, got %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, leak := range []string{"127.0.0.1", ":1999", ":1998", "10.1.2.3", "last_error", "control_api_url", "gateway_url"} {
		if strings.Contains(body, leak) {
			t.Errorf("the cluster view must not carry %q, got %s", leak, body)
		}
	}

	var got models.InstanceCluster
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	if got.ClusterHealth != models.ClusterHealthDegraded || got.ClusterReason != models.ClusterReasonNodeDown {
		t.Errorf("one node up and one unreachable is degraded/node_down, got %s/%s", got.ClusterHealth, got.ClusterReason)
	}
	if got.NodesActiveCount != 2 || got.NodeDisabledCount != 1 || got.NodesHealthy != 1 || got.NodesUnreachable != 1 {
		t.Errorf("wrong counters: %+v", got.ClusterSummary)
	}
	if len(got.Nodes) != 3 {
		t.Fatalf("every node is listed, the disabled one too: got %d", len(got.Nodes))
	}
	for _, n := range got.Nodes {
		switch n.Name {
		case "DP1":
			if n.State != "healthy" || n.RoutesState != "in_sync" || n.LastCheckAt == nil || !n.HasGateway {
				t.Errorf("DP1 must show its states, last check and that it has a gateway, got %+v", n)
			}
		case "DP2":
			if n.HasGateway {
				t.Errorf("DP2 has no gateway_url, got %+v", n)
			}
		case "DP3":
			if n.State != "disabled" || n.DisabledAt == nil {
				t.Errorf("DP3 must read disabled with its date, got %+v", n)
			}
		}
	}
}

// TestGetCluster_PathMustMatchCheckedInstance — rbac checks the role on the
// X-Instance-ID instance: a viewer of inst-std must not read inst-1 by
// naming it in the path.
func TestGetCluster_PathMustMatchCheckedInstance(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	for _, header := range []string{"inst-std", ""} {
		rec := callCluster(t, handler, "inst-1", models.RoleViewer, header)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("header %q: want 400, got %d", header, rec.Code)
		}
	}
}

// TestGetCluster_SuperAdminNeedsNoHeader — a super admin reads any instance.
func TestGetCluster_SuperAdminNeedsNoHeader(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	rec := callCluster(t, handler, "inst-1", models.RoleSuperAdmin, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d %s", rec.Code, rec.Body.String())
	}
	var got models.InstanceCluster
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	if got.ClusterHealth != models.ClusterHealthAbsent || got.Nodes == nil || len(got.Nodes) != 0 {
		t.Errorf("a decoupled instance without nodes is absent with an empty list, got %+v", got)
	}
}

// TestGetCluster_StandardInstanceIsAbsent — no node source, today's behaviour.
func TestGetCluster_StandardInstanceIsAbsent(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	rec := callCluster(t, handler, "inst-std", models.RoleDeveloper, "inst-std")
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"cluster_health":"absent"`) || !strings.Contains(rec.Body.String(), `"type":"standard"`) {
		t.Errorf("a standard instance answers absent, got %s", rec.Body.String())
	}
}

// TestGetCluster_UnknownInstance — 404, as the node endpoints.
func TestGetCluster_UnknownInstance(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	rec := callCluster(t, handler, "nope", models.RoleSuperAdmin, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("want 404, got %d", rec.Code)
	}
}

// TestGetCluster_SaysWhetherTheInstanceHasAGateway — a route test goes through
// the load balancer of a cluster only if it has one. The address stays out.
func TestGetCluster_SaysWhetherTheInstanceHasAGateway(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	store := handler.instanceService.(*instanceServiceFake).store
	for _, gateway := range []string{"", "http://10.1.2.3:9080"} {
		if err := store.PutJSON(context.Background(), models.KeyPrefixInstances+"inst-1", &models.Instance{
			ID: "inst-1", Name: "CP", Type: models.InstanceTypeDecoupled, GatewayURL: gateway,
		}); err != nil {
			t.Fatal(err)
		}
		rec := callCluster(t, handler, "inst-1", models.RoleViewer, "inst-1")
		var got models.InstanceCluster
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("bad response: %v", err)
		}
		if got.HasGateway != (gateway != "") {
			t.Errorf("gateway %q: has_gateway = %v", gateway, got.HasGateway)
		}
		if strings.Contains(rec.Body.String(), "10.1.2.3") {
			t.Errorf("the cluster view must not carry the address, got %s", rec.Body.String())
		}
	}
}

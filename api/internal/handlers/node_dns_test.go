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
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

// newDNSTestHandler is newNodeTestHandler, where inst-1 takes its nodes from a
// name that has these addresses, or that cannot be read when there is none.
func newDNSTestHandler(t *testing.T, port string, addresses ...string) *NodeHandler {
	t.Helper()
	store := newFakeInstanceStore()
	cfg := &config.Config{Node: config.NodeConfig{MaxPerInstance: 50, AllowLoopback: true, TestTimeoutSec: 3, PollConcurrency: 2}}
	store.PutJSON(context.Background(), models.KeyPrefixInstances+"inst-1", &models.Instance{
		ID: "inst-1", Type: models.InstanceTypeStandard, NodeSource: models.NodeSourceDNS, NodeDNS: "dp.test:" + port,
	})
	service := services.NewNodeServiceWithStore(store, cfg)
	service.DNS().WithLookup(func(context.Context, string) ([]netip.Addr, error) {
		if len(addresses) == 0 {
			return nil, errors.New("lookup dp.test on 10.96.0.10:53: no such host")
		}
		var out []netip.Addr
		for _, a := range addresses {
			out = append(out, netip.MustParseAddr(a))
		}
		return out, nil
	})
	return NewNodeHandler(service, &instanceServiceFake{store: store}, cfg, cache.NewNodeStatusCache(), nil)
}

func listedNodes(t *testing.T, h *NodeHandler) []models.Node {
	t.Helper()
	rec := callNode(t, h, http.MethodGet, "/instances/inst-1/nodes", models.RoleSuperAdmin, "")
	var nodes []models.Node
	if err := json.Unmarshal(rec.Body.Bytes(), &nodes); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return nodes
}

// TestNodesFromDNS_AreNotEdited — clusters spec §5.2, §7.2.
func TestNodesFromDNS_AreNotEdited(t *testing.T) {
	h := newDNSTestHandler(t, "9090", "10.0.0.1")
	nodes := listedNodes(t, h)
	if len(nodes) != 1 || nodes[0].ControlAPIURL != "http://10.0.0.1:9090" {
		t.Fatalf("got %+v", nodes)
	}
	one := "/instances/inst-1/nodes/" + nodes[0].ID
	for _, tt := range []struct{ method, path, body string }{
		{http.MethodPost, "/instances/inst-1/nodes", `{"name":"n","control_api_url":"http://10.0.0.9:9090"}`},
		{http.MethodPut, one, `{"name":"n","control_api_url":"http://10.0.0.9:9090","enabled":false}`},
		{http.MethodDelete, one, ""},
	} {
		rec := callNode(t, h, tt.method, tt.path, models.RoleSuperAdmin, tt.body)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"nodes_from_dns"`) {
			t.Errorf("%s: %d %s", tt.method, rec.Code, rec.Body)
		}
	}
	if rec := callNode(t, h, http.MethodGet, one, models.RoleSuperAdmin, ""); rec.Code != http.StatusOK {
		t.Errorf("reading it: %d %s", rec.Code, rec.Body)
	}
	// An unknown instance is still one.
	if rec := callNode(t, h, http.MethodPost, "/instances/ghost/nodes", models.RoleSuperAdmin, `{}`); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown instance: %d %s", rec.Code, rec.Body)
	}
}

// TestGetCluster_FromDNS — acceptance 12, 13.
func TestGetCluster_FromDNS(t *testing.T) {
	for _, h := range []*NodeHandler{newDNSTestHandler(t, "9090", "10.0.0.1"), newDNSTestHandler(t, "9090")} {
		rec := callCluster(t, h, "inst-1", models.RoleViewer, "inst-1")
		for _, address := range []string{"10.0.", "10.96", "dp.test"} {
			if strings.Contains(rec.Body.String(), address) {
				t.Errorf("%s is in %s", address, rec.Body)
			}
		}
		var got models.InstanceCluster
		json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != 200 || (len(got.Nodes) == 0) != (got.ClusterReason == models.ClusterReasonDNSFailed) {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
}

func resolve(h *NodeHandler, role, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/nodes/resolve", strings.NewReader(body))
	c.Set(middleware.RoleKey, role)
	h.ResolveNodes(c)
	return rec
}

// TestResolveNodes — clusters spec §5.1.
func TestResolveNodes(t *testing.T) {
	dp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/healthcheck" || r.Header.Get("X-API-KEY") != "" {
			t.Errorf("asked %s", r.URL.Path)
		}
	}))
	defer dp.Close()
	u, _ := url.Parse(dp.URL)
	body := `{"node_dns":"dp.test:` + u.Port() + `"}`

	type answer struct {
		Nodes   []resolvedNode `json:"nodes"`
		LeftOut int            `json:"left_out"`
		Problem string         `json:"problem"`
		Detail  string         `json:"detail"`
	}
	read := func(rec *httptest.ResponseRecorder) (got answer) {
		t.Helper()
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return got
	}
	// The server listens on 127.0.0.1 alone.
	h := newDNSTestHandler(t, u.Port(), "127.0.0.1", "127.0.0.2", "169.254.169.254")
	got := read(resolve(h, models.RoleSuperAdmin, body))
	answers := map[string]bool{}
	for _, n := range got.Nodes {
		answers[n.Address] = n.Reachable
		if n.Reachable == (n.Error != "") {
			t.Errorf("%+v", n)
		}
	}
	if len(answers) != 3 || !answers["127.0.0.1"] || answers["127.0.0.2"] || answers["169.254.169.254"] || got.Problem != "" {
		t.Errorf("got %+v", got)
	}

	got = read(resolve(newDNSTestHandler(t, "1"), models.RoleSuperAdmin, body))
	if got.Nodes == nil || got.Problem != "dns_failed" || !strings.Contains(got.Detail, "no such host") {
		t.Errorf("got %+v", got)
	}

	for role, body := range map[string]string{
		models.RoleInstanceAdmin: body, models.RoleDeveloper: body, models.RoleViewer: body,
	} {
		if rec := resolve(h, role, body); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", role, rec.Code)
		}
	}
	for _, bad := range []string{``, `{}`, `{"node_dns":"dp.test"}`, `{"node_dns":"10.0.0.1:9090"}`,
		`{"node_dns":"dp.test:9090","node_dns_scheme":"ftp"}`, `{"node_dns":"dp.test:9090","node_dns_gateway_port":70000}`} {
		if rec := resolve(h, models.RoleSuperAdmin, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}
}

func TestNodeDNSFields_ApplyTo(t *testing.T) {
	stored := models.Instance{NodeSource: models.NodeSourceDNS, NodeDNS: "dp.test:9090", NodeDNSScheme: "https", NodeDNSGatewayPort: 9080}

	instance := stored
	if err := (nodeDNSFields{}).applyTo(&instance); err != nil || instance.NodeDNS != stored.NodeDNS ||
		instance.NodeDNSScheme != "https" || instance.NodeDNSGatewayPort != 9080 {
		t.Errorf("nothing asked: %+v, %v", instance, err)
	}
	if err := (nodeDNSFields{NodeDNSGatewayPort: new(int)}).applyTo(&instance); err != nil || instance.NodeDNSGatewayPort != 0 {
		t.Errorf("no traffic port: %+v, %v", instance, err)
	}
	instance = models.Instance{NodeSource: models.NodeSourceDNS}
	if err := (nodeDNSFields{NodeDNS: new(" dp.test:9090 ")}).applyTo(&instance); err != nil ||
		instance.NodeDNS != "dp.test:9090" || instance.NodeDNSScheme != "http" {
		t.Errorf("the name alone: %+v, %v", instance, err)
	}
	if err := (nodeDNSFields{}).applyTo(&models.Instance{NodeSource: models.NodeSourceDNS}); err == nil {
		t.Error("no name is asked for")
	}
	// The nodes are not found by DNS any more: nothing of it is kept.
	instance = stored
	instance.NodeSource = models.NodeSourceStatic
	if err := (nodeDNSFields{NodeDNS: new("dp.test:9090")}).applyTo(&instance); err != nil ||
		instance.NodeDNS != "" || instance.NodeDNSScheme != "" || instance.NodeDNSGatewayPort != 0 {
		t.Errorf("another source: %+v, %v", instance, err)
	}
}

// TestInstanceRequests_ReadNodeDNS: the fields are read from the top of the
// body.
func TestInstanceRequests_ReadNodeDNS(t *testing.T) {
	body := []byte(`{"node_dns":"dp.test:9090","node_dns_scheme":"https","node_dns_gateway_port":9080}`)
	var create CreateInstanceRequest
	var update UpdateInstanceRequest
	if err := errors.Join(json.Unmarshal(body, &create), json.Unmarshal(body, &update)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []nodeDNSFields{create.nodeDNSFields, update.nodeDNSFields} {
		if f.NodeDNS == nil || f.NodeDNSScheme == nil || f.NodeDNSGatewayPort == nil || *f.NodeDNSGatewayPort != 9080 {
			t.Errorf("got %+v", f)
		}
	}
}

// TestTrimInstance — acceptance 13.
func TestTrimInstance(t *testing.T) {
	for _, role := range []string{models.RoleSuperAdmin, models.RoleInstanceAdmin, models.RoleDeveloper, models.RoleViewer} {
		instance := models.Instance{AdminKey: "k", NodeDNS: "dp.test:9090", NodeDNSScheme: "https", NodeDNSGatewayPort: 9080}
		trimInstance(&instance, role)
		shown := instance.NodeDNS != "" || instance.NodeDNSScheme != "" || instance.NodeDNSGatewayPort != 0
		if instance.AdminKey != "" || shown != (role == models.RoleSuperAdmin) {
			t.Errorf("%s: %+v", role, instance)
		}
	}
}

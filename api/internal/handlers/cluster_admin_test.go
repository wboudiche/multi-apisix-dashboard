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

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

type fakeComparer services.ConfigMatch

func (f fakeComparer) Compare(context.Context, *models.Instance, *models.Node) services.ConfigMatch {
	return services.ConfigMatch(f)
}

// TestNodeHandler_AdminAPI — clusters spec §4.2, §4.4.
func TestNodeHandler_AdminAPI(t *testing.T) {
	const std, dec = "/instances/inst-std/nodes", "/instances/inst-1/nodes"
	for _, tt := range []struct {
		name, path, url string
		match           services.ConfigMatch
		status          int
		code            string
		verified        bool
	}{
		{"the same configuration", std, "http://gw1b:9180", services.ConfigSame, 201, "", true},
		{"a different one", std, "http://gw1b:9180", services.ConfigDifferent, 409, differentConfigurationCode, false},
		{"one that cannot be read", std, "http://gw1b:9180", services.ConfigUnknown, 201, "", false},
		// Every instance of the test handler has this one: the other's.
		{"another instance's", std, "http://cp:9180", services.ConfigSame, 409, adminAPIInUseCode, false},
		{"on a data plane", dec, "http://gw1b:9180", services.ConfigSame, 400, adminAPINotAllowedCode, false},
		{"one a node may not have", std, "http://169.254.169.254", services.ConfigSame, 400, "", false},
		{"not an address", std, "gw1b", services.ConfigSame, 400, "", false},
		{"none", std, "", services.ConfigDifferent, 201, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newNodeTestHandler(t, 50).WithClusterAdmin(fakeComparer(tt.match))
			body := `{"name":"gw1b","control_api_url":"http://127.0.0.1:1","admin_api_url":"` + tt.url + `"`
			if tt.url != "" {
				body += `,"admin_key":"k"`
			}
			body += "}"
			rec := callNode(t, h, http.MethodPost, tt.path, models.RoleSuperAdmin, body)
			var got struct {
				Code string      `json:"code"`
				Node models.Node `json:"node"`
			}
			json.Unmarshal(rec.Body.Bytes(), &got)
			if rec.Code != tt.status || got.Code != tt.code || got.Node.AdminAPIVerified() != tt.verified {
				t.Errorf("got %d %s", rec.Code, rec.Body)
			}
			nodes, _ := h.nodeService.ListNodes(context.Background(), "inst-std")
			if tt.status != 201 && len(nodes) > 0 {
				t.Error("the node was stored all the same")
			}
		})
	}
}

func TestNodeHandler_UpdateAdminAPI(t *testing.T) {
	ctx := context.Background()
	h := newNodeTestHandler(t, 50).WithClusterAdmin(fakeComparer(services.ConfigSame))
	node := &models.Node{Name: "gw1b", ControlAPIURL: "http://127.0.0.1:1", Enabled: true,
		AdminAPIURL: "http://gw1b:9180", VerifiedAdminAPIURL: "http://gw1b:9180", AdminKey: "k"}
	if err := h.nodeService.CreateNode(ctx, "inst-std", node); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, field string
		match       services.ConfigMatch
		status      int
		url         string
		verified    bool
	}{
		{"left out", ``, services.ConfigDifferent, 200, "http://gw1b:9180", true},
		{"the same again", `,"admin_api_url":"http://gw1b:9180"`, services.ConfigDifferent, 200, "http://gw1b:9180", true},
		{"a different configuration", `,"admin_api_url":"http://new:9180","admin_key":"k2"`, services.ConfigDifferent, 409, "http://gw1b:9180", true},
		{"one that cannot be read", `,"admin_api_url":"http://new:9180","admin_key":"k2"`, services.ConfigUnknown, 200, "http://new:9180", false},
		{"the same configuration", `,"admin_api_url":"http://newer:9180","admin_key":"k2"`, services.ConfigSame, 200, "http://newer:9180", true},
		{"removed", `,"admin_api_url":""`, services.ConfigSame, 200, "", false},
	} {
		h.admin = fakeComparer(tt.match)
		rec := callNode(t, h, http.MethodPut, "/instances/inst-std/nodes/"+node.ID, models.RoleSuperAdmin,
			`{"name":"gw1b","control_api_url":"http://127.0.0.1:1"`+tt.field+`}`)
		got, _ := h.nodeService.GetNode(ctx, "inst-std", node.ID)
		if rec.Code != tt.status || got.AdminAPIURL != tt.url || got.AdminAPIVerified() != tt.verified {
			t.Errorf("%s: %d, %+v", tt.name, rec.Code, got)
		}
	}
}

// TestApplyDeployment — clusters spec §3.3.
func TestApplyDeployment(t *testing.T) {
	const std, dec = models.InstanceTypeStandard, models.InstanceTypeDecoupled
	const none, static, dns = models.NodeSourceNone, models.NodeSourceStatic, models.NodeSourceDNS
	toDNS := nodeDNSFields{NodeDNS: new("dp.test:9090")}
	str := func(s string) *string { return &s }
	for _, tt := range []struct {
		name         string
		typ, source  string
		nodes        bool
		req          UpdateInstanceRequest
		status       int
		wantType     string
		wantSource   string
		drop, dropAd bool
	}{
		{"neither given", std, "", true, UpdateInstanceRequest{}, 0, std, "", false, false},
		{"an old client saves a gateway", std, "", false, UpdateInstanceRequest{Type: str(std)}, 0, std, none, false, false},
		{"an old client saves a standard cluster", std, "", true, UpdateInstanceRequest{Type: str(std)}, 0, std, static, false, false},
		{"an old client saves a decoupled cluster", dec, "", true, UpdateInstanceRequest{Type: str(dec)}, 0, dec, static, false, false},
		{"a gateway to a cluster", std, none, false, UpdateInstanceRequest{NodeSource: str(static)}, 0, std, static, false, false},
		{"an empty cluster to a gateway", std, static, false, UpdateInstanceRequest{NodeSource: str(none)}, 0, std, none, false, false},
		{"a cluster to a gateway", std, static, true, UpdateInstanceRequest{NodeSource: str(none)}, 409, std, static, false, false},
		{"a cluster to a gateway, confirmed", std, static, true, UpdateInstanceRequest{NodeSource: str(none), DropStaticNodes: true}, 0, std, none, true, false},
		{"a gateway to decoupled", std, none, false, UpdateInstanceRequest{Type: str(dec)}, 0, dec, static, false, true},
		{"a standard cluster to decoupled", std, static, true, UpdateInstanceRequest{Type: str(dec), NodeSource: str(static)}, 0, dec, static, false, true},
		{"decoupled to a gateway", dec, static, false, UpdateInstanceRequest{Type: str(std)}, 0, std, none, false, false},
		{"decoupled to a standard cluster", dec, static, false, UpdateInstanceRequest{Type: str(std), NodeSource: str(static)}, 0, std, static, false, false},
		{"decoupled with nodes to a standard cluster", dec, static, true, UpdateInstanceRequest{Type: str(std), NodeSource: str(static)}, 409, dec, static, false, false},
		{"decoupled with nodes to a gateway, confirmed", dec, static, true, UpdateInstanceRequest{Type: str(std), NodeSource: str(none), DropStaticNodes: true}, 409, dec, static, false, false},
		{"decoupled without a source", dec, static, false, UpdateInstanceRequest{NodeSource: str(none)}, 400, dec, static, false, false},
		{"an unknown type", std, none, false, UpdateInstanceRequest{Type: str("x")}, 400, std, none, false, false},
		{"an unknown source", std, none, false, UpdateInstanceRequest{NodeSource: str("x")}, 400, std, none, false, false},
		{"a gateway to DNS", std, none, false, UpdateInstanceRequest{NodeSource: str(dns), nodeDNSFields: toDNS}, 0, std, dns, false, false},
		{"a cluster to DNS", std, static, true, UpdateInstanceRequest{NodeSource: str(dns), nodeDNSFields: toDNS}, 409, std, static, false, false},
		{"a cluster to DNS, confirmed", std, static, true, UpdateInstanceRequest{NodeSource: str(dns), nodeDNSFields: toDNS, DropStaticNodes: true}, 0, std, dns, true, false},
		{"decoupled to DNS", dec, static, true, UpdateInstanceRequest{NodeSource: str(dns), nodeDNSFields: toDNS}, 409, dec, static, false, false},
		{"decoupled to DNS, confirmed", dec, static, true, UpdateInstanceRequest{NodeSource: str(dns), nodeDNSFields: toDNS, DropStaticNodes: true}, 0, dec, dns, true, false},
		{"decoupled by DNS to a standard cluster", dec, dns, false, UpdateInstanceRequest{Type: str(std), nodeDNSFields: toDNS}, 0, std, dns, false, false},
		{"a standard cluster by DNS to decoupled", std, dns, false, UpdateInstanceRequest{Type: str(dec), nodeDNSFields: toDNS}, 0, dec, dns, false, true},
		{"DNS to nodes by hand", dec, dns, false, UpdateInstanceRequest{NodeSource: str(static)}, 0, dec, static, false, false},
		{"DNS to a gateway", std, dns, false, UpdateInstanceRequest{NodeSource: str(none)}, 0, std, none, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeInstanceStore()
			instance := &models.Instance{ID: "i", Type: tt.typ, NodeSource: tt.source}
			store.PutJSON(context.Background(), models.KeyPrefixInstances+"i", instance)
			if tt.nodes {
				store.PutJSON(context.Background(), models.KeyPrefixNodes+"i/n", models.Node{ID: "n", InstanceID: "i", Name: "n"})
			}
			h := &InstanceHandler{nodeService: services.NewNodeServiceWithStore(store, &config.Config{})}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPut, "/", nil)

			drop, dropAd, ok := h.applyDeployment(c, instance, &tt.req)
			if ok != (tt.status == 0) || (!ok && rec.Code != tt.status) {
				t.Fatalf("ok %v, answered %d %s", ok, rec.Code, rec.Body)
			}
			if instance.Type != tt.wantType || instance.NodeSource != tt.wantSource || drop != tt.drop || dropAd != tt.dropAd {
				t.Errorf("got %s/%s, drop nodes %v, Admin APIs %v", instance.Type, instance.NodeSource, drop, dropAd)
			}
		})
	}
}

func TestNodeSourceFor(t *testing.T) {
	for _, tt := range []struct {
		typ, asked, want string
		bad              bool
	}{
		{models.InstanceTypeStandard, "", models.NodeSourceNone, false},
		{models.InstanceTypeStandard, "static", "static", false},
		{models.InstanceTypeDecoupled, "", models.NodeSourceStatic, false},
		{models.InstanceTypeDecoupled, "none", "", true},
		{models.InstanceTypeStandard, "x", "", true},
		{models.InstanceTypeStandard, "dns", "dns", false},
		{models.InstanceTypeDecoupled, "dns", "dns", false},
	} {
		if got, err := nodeSourceFor(tt.typ, tt.asked); got != tt.want || (err != nil) != tt.bad {
			t.Errorf("%s, %q: got %q, %v", tt.typ, tt.asked, got, err)
		}
	}
}

// TestAdminAPIsStaySuperAdmins: what every role reads carries no Admin API;
// AddAdminAPIs is what adds them, for the super admin.
func TestAdminAPIsStaySuperAdmins(t *testing.T) {
	nodes := []*models.Node{
		{ID: "gw1", Enabled: true, AdminAPIURL: "http://gw1:9180"},
		{ID: "gw1b", Enabled: true},
	}
	status := cache.NewNodeStatusCache()
	status.Update("i", "gw1", func(s *models.NodeStatusCache) { s.AdminAPIState = models.AdminAPIStateUp })

	healths := services.BuildInstanceNodeHealths(nodes, status, "i")
	for _, seen := range []any{healths, services.BuildClusterNodes(nodes, status, "i")} {
		if data, _ := json.Marshal(seen); strings.Contains(string(data), "9180") || strings.Contains(string(data), "admin_api") {
			t.Errorf("got %s", data)
		}
	}

	services.AddAdminAPIs(healths, nodes, status, "i")
	if healths[0].AdminAPIURL != "http://gw1:9180" || healths[0].AdminAPIState != models.AdminAPIStateUp ||
		healths[1].AdminAPIURL != "" || healths[1].AdminAPIState != models.AdminAPIStateNotConfigured {
		t.Errorf("got %+v", healths)
	}
}

// TestRefusesAdminAPI: a cluster whose first server would be refused is
// refused itself, outright, rather than created with none.
func TestRefusesAdminAPI(t *testing.T) {
	store := newFakeInstanceStore()
	store.PutJSON(context.Background(), models.KeyPrefixInstances+"i", models.Instance{ID: "i", Name: "other", AdminAPIURL: "http://gw1:9180"})
	h := &InstanceHandler{nodeService: services.NewNodeServiceWithStore(store, &config.Config{})}
	for _, tt := range []struct {
		source  string
		refused bool
	}{
		// Confirmed or not, which is for the caller.
		{models.NodeSourceNone, false},
		{models.NodeSourceDNS, false},
		{models.NodeSourceStatic, true},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/?force=true", nil)
		refused := h.refusesAdminAPI(c, &models.Instance{AdminAPIURL: "http://gw1:9180/", Type: models.InstanceTypeStandard, NodeSource: tt.source})
		if refused != tt.refused {
			t.Errorf("%s: refused %v", tt.source, refused)
		}
		if body := rec.Body.String(); refused && (rec.Code != http.StatusConflict ||
			!strings.Contains(body, adminAPIInUseCode) || !strings.Contains(body, `"conflicting_instance":"other"`)) {
			t.Errorf("answered %d %s", rec.Code, body)
		}
	}
}

// TestResolveDeployment: an instance registered before there were types, or
// node sources, says both, as a gateway on its own or as a cluster.
func TestResolveDeployment(t *testing.T) {
	ctx := context.Background()
	store := newFakeInstanceStore()
	h := &InstanceHandler{nodeService: services.NewNodeServiceWithStore(store, &config.Config{})}
	resolves := func(instance models.Instance, typ, source string) {
		t.Helper()
		h.resolveDeployment(ctx, &instance)
		if instance.Type != typ || instance.NodeSource != source {
			t.Errorf("got %q, %q, want %q, %q", instance.Type, instance.NodeSource, typ, source)
		}
	}
	resolves(models.Instance{ID: "i"}, models.InstanceTypeStandard, models.NodeSourceNone)
	resolves(models.Instance{ID: "i", NodeSource: models.NodeSourceDNS}, models.InstanceTypeStandard, models.NodeSourceDNS)
	resolves(models.Instance{ID: "i", Type: models.InstanceTypeDecoupled}, models.InstanceTypeDecoupled, models.NodeSourceStatic)
	store.PutJSON(ctx, models.KeyPrefixNodes+"i/n", models.Node{ID: "n", InstanceID: "i", Name: "n"})
	resolves(models.Instance{ID: "i"}, models.InstanceTypeStandard, models.NodeSourceStatic)
}

// TestNodeHandler_AdminKey: the key goes with the Admin API, is kept when an
// update gives none, and is in no answer (clusters spec §4.1).
func TestNodeHandler_AdminKey(t *testing.T) {
	ctx := context.Background()
	const nodes = "/instances/inst-std/nodes"
	h := newNodeTestHandler(t, 50).WithClusterAdmin(fakeComparer(services.ConfigSame))
	call := func(method, path, body string, status int, code string) string {
		t.Helper()
		rec := callNode(t, h, method, path, models.RoleSuperAdmin, body)
		if rec.Code != status || (code != "" && !strings.Contains(rec.Body.String(), `"`+code+`"`)) {
			t.Errorf("%s %s: %d %s, want %d %s", method, body, rec.Code, rec.Body, status, code)
		}
		if strings.Contains(rec.Body.String(), "secret-") {
			t.Errorf("%s %s answers the key: %s", method, path, rec.Body)
		}
		return rec.Body.String()
	}
	const gw1b = `{"name":"gw1b","control_api_url":"http://127.0.0.1:1"`

	call(http.MethodPost, nodes, gw1b+`,"admin_api_url":"http://gw1b:9180"}`, 400, adminKeyRequiredCode)
	call(http.MethodPost, nodes, gw1b+`,"admin_api_url":"http://gw1b:9180","admin_key":"  "}`, 400, adminKeyRequiredCode)
	call(http.MethodPost, nodes, gw1b+`,"admin_key":"secret-1"}`, 400, "")

	var created struct{ Node models.Node }
	json.Unmarshal([]byte(call(http.MethodPost, nodes, gw1b+`,"admin_api_url":"http://gw1b:9180","admin_key":" secret-1 "}`, 201, "")), &created)
	node := nodes + "/" + created.Node.ID
	holds := func(step, want string) {
		t.Helper()
		if got, _ := h.nodeService.GetNode(ctx, "inst-std", created.Node.ID); got == nil || got.AdminKey != want {
			t.Errorf("%s: got %+v, want the key %q", step, got, want)
		}
	}
	holds("created", "secret-1")
	call(http.MethodGet, nodes, "", 200, "")
	call(http.MethodGet, node, "", 200, "")
	call(http.MethodPut, node, gw1b+`,"admin_api_url":"http://gw1b:9180","admin_key":""}`, 200, "")
	holds("given none", "secret-1")
	call(http.MethodPut, node, gw1b+`,"admin_key":"secret-2"}`, 200, "")
	holds("given another", "secret-2")
	call(http.MethodPut, node, gw1b+`,"admin_api_url":"http://gw9:9180"}`, 400, adminKeyRequiredCode)
	holds("moved without its key", "secret-2")
	call(http.MethodPut, node, gw1b+`,"admin_api_url":"http://GW1B:9180/"}`, 200, "")
	holds("the same address, written otherwise", "secret-2")
	call(http.MethodPut, node, gw1b+`,"admin_api_url":"http://gw9:9180","admin_key":"secret-3"}`, 200, "")
	holds("moved with its key", "secret-3")
	call(http.MethodPut, node, gw1b+`,"admin_api_url":""}`, 200, "")
	holds("its Admin API removed", "")
}

// TestRefusesClusterKey: a cluster has no key but the one of the server whose
// Admin API is its own.
func TestRefusesClusterKey(t *testing.T) {
	store := newFakeInstanceStore()
	store.PutJSON(context.Background(), models.KeyPrefixNodes+"i/gw2",
		models.Node{ID: "gw2", InstanceID: "i", Name: "gw2", AdminAPIURL: "http://gw2:9180", AdminKey: "key-2"})
	h := &InstanceHandler{nodeService: services.NewNodeServiceWithStore(store, &config.Config{})}
	for _, tt := range []struct {
		name, url, given string
		changed          bool
		code, key        string
	}{
		{"moved to a server", "http://GW2:9180/", "", true, "", "key-2"},
		{"moved to a server, with its key", "http://gw2:9180", "key-2", true, "", "key-2"},
		{"another key for a server", "http://gw2:9180", "other", false, adminKeyOfNodeCode, ""},
		{"moved to no server", "http://gw9:9180", "", true, adminAPINotANodeCode, ""},
		{"moved to no server, with a key", "http://gw9:9180", "key-9", true, "", "key-9"},
		// Its servers are not added yet, or the one it had was deleted.
		{"left on no server", "http://gw1:9180", "", false, "", "key-1"},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPut, "/", nil)
		instance := &models.Instance{ID: "i", AdminAPIURL: tt.url, AdminKey: "key-1", NodeSource: models.NodeSourceStatic}
		if tt.given != "" {
			instance.AdminKey = tt.given
		}
		refused := h.refusesClusterKey(c, instance, tt.given, tt.changed)
		if refused != (tt.code != "") || (refused && (rec.Code != 409 || !strings.Contains(rec.Body.String(), tt.code))) {
			t.Errorf("%s: refused %v, %d %s", tt.name, refused, rec.Code, rec.Body)
		}
		if !refused && instance.AdminKey != tt.key {
			t.Errorf("%s: got the key %s, want %s", tt.name, instance.AdminKey, tt.key)
		}
	}
}

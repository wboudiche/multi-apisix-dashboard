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
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

// fakeInstanceStore is an in-memory services.NodeStore for handler tests.
type fakeInstanceStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newFakeInstanceStore() *fakeInstanceStore {
	return &fakeInstanceStore{data: map[string][]byte{}}
}

func (f *fakeInstanceStore) GetJSON(_ context.Context, key string, dest interface{}) error {
	f.mu.Lock()
	v, ok := f.data[key]
	f.mu.Unlock()
	if !ok {
		return nil
	}
	return json.Unmarshal(v, dest)
}

func (f *fakeInstanceStore) PutJSON(_ context.Context, key string, value interface{}) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[key] = data
	return nil
}

func (f *fakeInstanceStore) PutJSONIfAbsent(_ context.Context, key string, value interface{}) (bool, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.data[key]; exists {
		return false, nil
	}
	f.data[key] = data
	return true, nil
}

func (f *fakeInstanceStore) UpdateJSON(_ context.Context, key string, update func(current []byte) (interface{}, error)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	next, err := update(f.data[key])
	if err != nil || next == nil {
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	f.data[key] = data
	return nil
}

func (f *fakeInstanceStore) WriteAll(_ context.Context, put map[string]interface{}, del ...string) error {
	data := make(map[string][]byte, len(put))
	for key, value := range put {
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		data[key] = b
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, b := range data {
		f.data[key] = b
	}
	for _, key := range del {
		delete(f.data, key)
	}
	return nil
}

func (f *fakeInstanceStore) List(_ context.Context, prefix string) (map[string][]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string][]byte)
	for k, v := range f.data {
		if strings.HasPrefix(k, prefix) {
			out[strings.TrimPrefix(k, prefix)] = v
		}
	}
	return out, nil
}

func (f *fakeInstanceStore) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.data, key)
	return nil
}

func (f *fakeInstanceStore) DeletePrefix(_ context.Context, prefix string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.data {
		if strings.HasPrefix(k, prefix) {
			delete(f.data, k)
		}
	}
	return nil
}

// newNodeTestHandler builds a NodeHandler over in-memory stores holding a
// decoupled instance ("inst-1") and, optionally, a standard one ("inst-std").
func newNodeTestHandler(t *testing.T, maxPerInstance int) *NodeHandler {
	t.Helper()
	store := newFakeInstanceStore()
	cfg := &config.Config{
		Node: config.NodeConfig{
			MaxPerInstance: maxPerInstance,
			AllowLoopback:  true,
			TestTimeoutSec: 10,
		},
	}
	ctx := context.Background()
	seed := func(id, name, instanceType string) {
		if err := store.PutJSON(ctx, models.KeyPrefixInstances+id, map[string]interface{}{
			"id":            id,
			"name":          name,
			"admin_api_url": "http://cp:9180",
			"type":          instanceType,
		}); err != nil {
			t.Fatalf("failed to seed instance: %v", err)
		}
	}
	seed("inst-1", "CP", models.InstanceTypeDecoupled)
	seed("inst-std", "Standard", models.InstanceTypeStandard)

	nodeSvc := services.NewNodeServiceWithStore(store, cfg)
	return NewNodeHandler(nodeSvc, &instanceServiceFake{store: store}, cfg, cache.NewNodeStatusCache(), nil)
}

// instanceServiceFake serves GetInstance from the same in-memory store.
type instanceServiceFake struct {
	store *fakeInstanceStore
}

func (f *instanceServiceFake) GetInstance(_ context.Context, id string) (*models.Instance, error) {
	var instance models.Instance
	if err := f.store.GetJSON(context.Background(), models.KeyPrefixInstances+id, &instance); err != nil {
		return nil, err
	}
	if instance.ID == "" {
		return nil, nil
	}
	return &instance, nil
}

// callNode runs a node handler endpoint as a given role.
func callNode(t *testing.T, handler *NodeHandler, method, path, role string, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		c.Request.Header.Set("Content-Type", "application/json")
	}
	c.Set(middleware.RoleKey, role)
	// path is /instances/<id>/nodes[/<nodeId>]
	parts := strings.Split(strings.Trim(path, "/"), "/")
	c.Params = gin.Params{
		{Key: "id", Value: parts[1]},
	}
	if len(parts) > 3 {
		c.Params = append(c.Params, gin.Param{Key: "nodeId", Value: parts[3]})
	}
	switch method {
	case http.MethodGet:
		if len(parts) > 3 {
			handler.GetNode(c)
		} else {
			handler.ListNodes(c)
		}
	case http.MethodPost:
		if len(parts) > 3 {
			handler.TestNodeConnection(c)
		} else {
			handler.CreateNode(c)
		}
	case http.MethodPut:
		handler.UpdateNode(c)
	case http.MethodDelete:
		handler.DeleteNode(c)
	}
	return rec
}

// TestNodeHandler_ForbiddenForNonSuperAdmin — RBAC R1 (spec v3.0 §5.3): every
// node action requires super_admin, every other role gets 403.
func TestNodeHandler_ForbiddenForNonSuperAdmin(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	for _, role := range []string{models.RoleInstanceAdmin, models.RoleDeveloper, models.RoleViewer} {
		for _, tc := range []struct{ method, path, body string }{
			{http.MethodGet, "/instances/inst-1/nodes", ""},
			{http.MethodPost, "/instances/inst-1/nodes", `{"name":"n","control_api_url":"http://dp:9090"}`},
			{http.MethodGet, "/instances/inst-1/nodes/n1", ""},
			{http.MethodPut, "/instances/inst-1/nodes/n1", `{"name":"n","control_api_url":"http://dp:9090"}`},
			{http.MethodDelete, "/instances/inst-1/nodes/n1", ""},
			{http.MethodPost, "/instances/inst-1/nodes/n1/test", ""},
		} {
			rec := callNode(t, handler, tc.method, tc.path, role, tc.body)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s: expected 403, got %d", tc.method, tc.path, role, rec.Code)
			}
		}
	}
}

// TestNodeHandler_CreateNode_OnStandardInstance: a standard instance accepts
// nodes, which makes it a standard cluster.
func TestNodeHandler_CreateNode_OnStandardInstance(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-std/nodes", models.RoleSuperAdmin,
		`{"name":"GW2","control_api_url":"http://gw2:9090"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestNodeHandler_CreateNode_RequiresControlURL — spec v3.0 §4: control_api_url
// is required, gateway_url is optional.
func TestNodeHandler_CreateNode_RequiresControlURL(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin, `{"name":"DP1"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for a missing control API URL, got %d", rec.Code)
	}
}

// TestNodeHandler_CreateNode_OptionalGatewayURL — a node without gateway_url
// is created fine and enabled defaults to true.
func TestNodeHandler_CreateNode_OptionalGatewayURL(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1:9090"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	if !payload.Node.Enabled {
		t.Error("enabled must default to true when omitted")
	}
	if payload.Node.GatewayURL != "" {
		t.Error("gateway_url must stay empty when omitted")
	}
}

// TestNodeHandler_CreateNode_ValidatesURLs — spec v3.0 §5.4: metadata
// addresses refused, credentials in URL refused.
func TestNodeHandler_CreateNode_ValidatesURLs(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://169.254.169.254/v1"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "control API URL") {
		t.Errorf("metadata address must be refused at validation, got %d %s", rec.Code, rec.Body.String())
	}

	rec = callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://user:pass@dp1:9090"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("credentials in URL must be refused, got %d %s", rec.Code, rec.Body.String())
	}
}

// TestNodeHandler_CreateNode_ConflictNamesNode — duplicate_node_name carries
// conflicting_node, which the UI renders.
func TestNodeHandler_CreateNode_ConflictNamesNode(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1:9090"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first create failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp2:9090"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "duplicate_node_name") {
		t.Fatalf("expected 409 duplicate_node_name, got %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"conflicting_node":"DP1"`) {
		t.Errorf("conflict must name the conflicting node, got %s", rec.Body.String())
	}
}

// TestNodeHandler_UpdateNode_PartialPreservesEnabled — an update body without
// enabled must not disable the node (spec v3.0 §3.1: disabling is declared).
func TestNodeHandler_UpdateNode_PartialPreservesEnabled(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1:9090"}`)
	var created struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("bad create response: %v", err)
	}

	path := "/instances/inst-1/nodes/" + created.Node.ID
	rec = callNode(t, handler, http.MethodPut, path, models.RoleSuperAdmin, `{"name":"DP1-renamed","control_api_url":"http://dp1:9090"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update failed: %d %s", rec.Code, rec.Body.String())
	}
	var stored models.Node
	if err := json.Unmarshal(rec.Body.Bytes(), &stored); err != nil {
		t.Fatalf("bad update response: %v", err)
	}
	if !stored.Enabled {
		t.Error("a partial update must preserve enabled")
	}
	if stored.Name != "DP1-renamed" {
		t.Errorf("name not applied: %q", stored.Name)
	}
}

// TestNodeHandler_UpdateNode_DisableSetsDisabledAt — PUT enabled=false sets
// disabled_at (spec v3.0 §3.1).
func TestNodeHandler_UpdateNode_DisableSetsDisabledAt(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1:9090"}`)
	var created struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("bad create response: %v", err)
	}

	path := "/instances/inst-1/nodes/" + created.Node.ID
	rec = callNode(t, handler, http.MethodPut, path, models.RoleSuperAdmin, `{"name":"DP1","control_api_url":"http://dp1:9090","enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable failed: %d %s", rec.Code, rec.Body.String())
	}
	var stored models.Node
	if err := json.Unmarshal(rec.Body.Bytes(), &stored); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	if stored.Enabled || stored.DisabledAt == nil {
		t.Errorf("enabled=false must persist and set disabled_at, got %+v", stored)
	}
}

// TestNodeHandler_UpdateNode_DisabledReadsAtOnce: a node just disabled reads as
// disabled in the answer and in the list, not as it was last seen until the
// poller's next cycle.
func TestNodeHandler_UpdateNode_DisabledReadsAtOnce(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1.invalid:9090"}`)
	var created struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("bad create response: %v", err)
	}
	handler.statusCache.Update("inst-1", created.Node.ID, func(status *models.NodeStatusCache) {
		status.State = models.NodeStateHealthy
	})

	rec = callNode(t, handler, http.MethodPut, "/instances/inst-1/nodes/"+created.Node.ID, models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1.invalid:9090","enabled":false}`)
	if !strings.Contains(rec.Body.String(), `"state":"disabled"`) {
		t.Errorf("the update answer must read as disabled, got %d %s", rec.Code, rec.Body.String())
	}
	rec = callNode(t, handler, http.MethodGet, "/instances/inst-1/nodes", models.RoleSuperAdmin, "")
	if !strings.Contains(rec.Body.String(), `"state":"disabled"`) {
		t.Errorf("the list must read as disabled, got %s", rec.Body.String())
	}
}

// TestNodeHandler_WarnsOfAnUnreachableNode — ticket #476 §6: a node is tested
// when it is saved, and the save says so when it does not answer.
func TestNodeHandler_WarnsOfAnUnreachableNode(t *testing.T) {
	controlAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer controlAPI.Close()
	// An answer that is not a Control API's: the gateway's port, say.
	gateway := httptest.NewServer(http.NotFoundHandler())
	defer gateway.Close()

	handler := newNodeTestHandler(t, 50)
	save := func(method, path, body string) map[string]any {
		t.Helper()
		rec := callNode(t, handler, method, path, models.RoleSuperAdmin, body)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("%s failed: %d %s", method, rec.Code, rec.Body.String())
		}
		var answer map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
			t.Fatalf("bad response: %v", err)
		}
		return answer
	}

	created := save(http.MethodPost, "/instances/inst-1/nodes", `{"name":"DP1","control_api_url":"`+controlAPI.URL+`"}`)
	if warning, ok := created["connection_warning"]; ok {
		t.Errorf("a node that answers must not warn, got %v", warning)
	}

	path := "/instances/inst-1/nodes/" + created["node"].(map[string]any)["id"].(string)
	moved := save(http.MethodPut, path, `{"name":"DP1","control_api_url":"`+gateway.URL+`"}`)
	if warning, _ := moved["connection_warning"].(string); !strings.Contains(warning, "HTTP 404") {
		t.Errorf("an address that is not a Control API must warn with what it answered, got %q", warning)
	}

	// Nothing to test: the address is the one already warned of.
	renamed := save(http.MethodPut, path, `{"name":"DP1-renamed","control_api_url":"`+gateway.URL+`"}`)
	if warning, ok := renamed["connection_warning"]; ok {
		t.Errorf("an unchanged address must not be tested again, got %v", warning)
	}

	disabled := save(http.MethodPost, "/instances/inst-1/nodes", `{"name":"DP2","control_api_url":"http://dp2.invalid:9090","enabled":false}`)
	if warning, ok := disabled["connection_warning"]; ok {
		t.Errorf("a disabled node is not tested, got %v", warning)
	}
}

// TestNodeHandler_NotFoundForWrongInstance — a nodeId of another instance is
// a 404 everywhere (spec v3.0 §5.2).
func TestNodeHandler_NotFoundForWrongInstance(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1:9090"}`)
	var created struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("bad create response: %v", err)
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/instances/inst-std/nodes/" + created.Node.ID},
		{http.MethodPut, "/instances/inst-std/nodes/" + created.Node.ID},
		{http.MethodDelete, "/instances/inst-std/nodes/" + created.Node.ID},
		{http.MethodPost, "/instances/inst-std/nodes/" + created.Node.ID + "/test"},
	} {
		rec := callNode(t, handler, tc.method, tc.path, models.RoleSuperAdmin, "{}")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s on a foreign node: expected 404, got %d", tc.method, rec.Code)
		}
	}
}

// TestNodeHandler_TestDisabledNode_Returns409 — spec v3.0 §7 revue §9: a
// disabled node exists, so the answer is 409 node_disabled, not 404.
func TestNodeHandler_TestDisabledNode_Returns409(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1:9090","enabled":false}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create disabled node failed: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("bad create response: %v", err)
	}

	rec = callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes/"+created.Node.ID+"/test", models.RoleSuperAdmin, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "node_disabled") {
		t.Errorf("expected 409 node_disabled, got %d %s", rec.Code, rec.Body.String())
	}
}

// TestNodeHandler_ListNodes_IncludesStatus — spec v3.0 §5.2: the list carries
// the poller's current status.
func TestNodeHandler_ListNodes_IncludesStatus(t *testing.T) {
	handler := newNodeTestHandler(t, 50)

	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP1","control_api_url":"http://dp1:9090"}`)
	var created struct {
		Node models.Node `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("bad create response: %v", err)
	}

	// Simulate one poller cycle
	handler.statusCache.Update("inst-1", created.Node.ID, func(status *models.NodeStatusCache) {
		status.State = models.NodeStateHealthy
		status.ControlAPI.Reachable = true
	})

	rec = callNode(t, handler, http.MethodGet, "/instances/inst-1/nodes", models.RoleSuperAdmin, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list failed: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"state":"healthy"`) || !strings.Contains(rec.Body.String(), `"reachable":true`) {
		t.Errorf("the node list must embed the poller status, got %s", rec.Body.String())
	}
}

// TestNodeHandler_CreateNode_LimitReached — spec v3.0 §4: the (N+1)th node is
// a 409 node_limit_reached.
func TestNodeHandler_CreateNode_LimitReached(t *testing.T) {
	handler := newNodeTestHandler(t, 2)

	for i := 1; i <= 2; i++ {
		rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
			`{"name":"DP`+string(rune('0'+i))+`","control_api_url":"http://dp`+string(rune('0'+i))+`:9090"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %d failed: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec := callNode(t, handler, http.MethodPost, "/instances/inst-1/nodes", models.RoleSuperAdmin,
		`{"name":"DP3","control_api_url":"http://dp3:9090"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "node_limit_reached") {
		t.Errorf("expected 409 node_limit_reached, got %d %s", rec.Code, rec.Body.String())
	}
}

// ctxProber hands the context of the immediate probe to the test, once the
// test says the request is over.
type ctxProber struct {
	requestDone chan struct{}
	err         chan error
}

func (p *ctxProber) ProbeNodeNow(ctx context.Context, _ string, _ *models.Node) {
	<-p.requestDone
	p.err <- ctx.Err()
}

// TestNodeHandler_ImmediateProbeOutlivesRequest: the probe of a new node runs
// after the response, when the request's context is already cancelled.
func TestNodeHandler_ImmediateProbeOutlivesRequest(t *testing.T) {
	handler := newNodeTestHandler(t, 50)
	prober := &ctxProber{requestDone: make(chan struct{}), err: make(chan error, 1)}
	handler.poller = prober

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	ctx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest(http.MethodPost, "/instances/inst-1/nodes",
		strings.NewReader(`{"name":"DP1","control_api_url":"http://dp1:9090"}`)).WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(middleware.RoleKey, models.RoleSuperAdmin)
	c.Params = gin.Params{{Key: "id", Value: "inst-1"}}

	handler.CreateNode(c)
	cancel()
	close(prober.requestDone)

	if err := <-prober.err; err != nil {
		t.Fatalf("the probe's context ended with the request: %v", err)
	}
}

// TestNewNodeHandler_TestsWithinProbeCeiling: the node tests a caller waits
// on - on create, on edit, the test button, a name tried in the form - hold
// slots of the dashboard's ceiling on the connections it opens for a caller
// (#330), as the connection test of an instance does.
func TestNewNodeHandler_TestsWithinProbeCeiling(t *testing.T) {
	h := NewNodeHandler(nil, nil, &config.Config{}, nil, nil)
	if !h.guard.ProbeSlots {
		t.Error("the node tests must hold probe slots")
	}
}

// TestNodeHandler_TrimsWhatWasTyped: the spaces around a name and an address
// are not part of them, and a name made of spaces is no name.
func TestNodeHandler_TrimsWhatWasTyped(t *testing.T) {
	h := newNodeTestHandler(t, 50)
	created := callNode(t, h, http.MethodPost, "/instances/inst-std/nodes", models.RoleSuperAdmin,
		`{"name":" gw1 ","control_api_url":" http://127.0.0.1:1 ","gateway_url":"http://127.0.0.1:2 ","admin_api_url":" http://gw1:9180 ","admin_key":"k"}`)
	var answer struct{ Node models.Node }
	if err := json.Unmarshal(created.Body.Bytes(), &answer); err != nil || created.Code != http.StatusCreated {
		t.Fatalf("answered %d %s: %v", created.Code, created.Body, err)
	}
	if n := answer.Node; n.Name != "gw1" || n.ControlAPIURL != "http://127.0.0.1:1" || n.GatewayURL != "http://127.0.0.1:2" || n.AdminAPIURL != "http://gw1:9180" {
		t.Errorf("stored %+v", n)
	}

	for _, name := range []string{"", "   "} {
		body := `{"name":"` + name + `","control_api_url":"http://127.0.0.1:3"}`
		if rec := callNode(t, h, http.MethodPost, "/instances/inst-std/nodes", models.RoleSuperAdmin, body); rec.Code != http.StatusBadRequest {
			t.Errorf("created with the name %q: %d %s", name, rec.Code, rec.Body)
		}
		if rec := callNode(t, h, http.MethodPut, "/instances/inst-std/nodes/"+answer.Node.ID, models.RoleSuperAdmin, body); rec.Code != http.StatusBadRequest {
			t.Errorf("saved with the name %q: %d %s", name, rec.Code, rec.Body)
		}
	}
}

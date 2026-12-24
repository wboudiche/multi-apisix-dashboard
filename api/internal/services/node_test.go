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

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// memStore is an in-memory nodeStore fake. It mirrors the etcd client's
// contract closely enough for the node CRUD: List reports keys with the
// queried prefix trimmed, GetJSON leaves dest untouched when the key is
// missing, and PutJSONIfAbsent is a real compare-and-set, which is what the
// uniqueness-under-concurrency test needs.
type memStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemStore() *memStore { return &memStore{data: map[string][]byte{}} }

func (m *memStore) GetJSON(_ context.Context, key string, dest interface{}) error {
	m.mu.Lock()
	v, ok := m.data[key]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return json.Unmarshal(v, dest)
}

func (m *memStore) PutJSON(_ context.Context, key string, value interface{}) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = data
	return nil
}

func (m *memStore) PutJSONIfAbsent(_ context.Context, key string, value interface{}) (bool, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.data[key]; exists {
		return false, nil
	}
	m.data[key] = data
	return true, nil
}

// UpdateJSON reads and writes under the store's lock: nothing can write in
// between, which a real compare-and-set guarantees.
func (m *memStore) UpdateJSON(_ context.Context, key string, update func(current []byte) (interface{}, error)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next, err := update(m.data[key])
	if err != nil || next == nil {
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	m.data[key] = data
	return nil
}

// WriteAll writes under the store's lock, every value marshalled first: all
// of it or none, as in a transaction.
func (m *memStore) WriteAll(_ context.Context, put map[string]interface{}, del ...string) error {
	data := make(map[string][]byte, len(put))
	for key, value := range put {
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		data[key] = b
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, b := range data {
		m.data[key] = b
	}
	for _, key := range del {
		delete(m.data, key)
	}
	return nil
}

func (m *memStore) List(_ context.Context, prefix string) (map[string][]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string][]byte)
	for k, v := range m.data {
		if strings.HasPrefix(k, prefix) {
			out[strings.TrimPrefix(k, prefix)] = v
		}
	}
	return out, nil
}

func (m *memStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *memStore) DeletePrefix(_ context.Context, prefix string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			delete(m.data, k)
		}
	}
	return nil
}

// newNodeTestService builds a NodeService over a fresh memStore holding one
// instance of the given type.
func newNodeTestService(t *testing.T, instanceType string, maxPerInstance int) (*NodeService, *memStore, string) {
	t.Helper()
	store := newMemStore()
	cfg := &config.Config{
		Node: config.NodeConfig{
			MaxPerInstance: maxPerInstance,
			AllowLoopback:  true,
			TestTimeoutSec: 10,
		},
	}
	svc := &NodeService{store: store, cfg: cfg}
	id := "inst-1"
	if err := store.PutJSON(context.Background(), models.KeyPrefixInstances+id, map[string]interface{}{
		"id":            id,
		"name":          "CP",
		"admin_api_url": "http://cp:9180",
		"type":          instanceType,
	}); err != nil {
		t.Fatalf("failed to seed instance: %v", err)
	}
	return svc, store, id
}

func nodeCreateInput(name, controlURL string) *models.Node {
	return &models.Node{
		Name:          name,
		ControlAPIURL: controlURL,
		GatewayURL:    "",
	}
}

// TestCreateNode_HappyPath tests successful node creation (spec v3.0 §4: the
// stored node carries enabled=true, a null disabled_at and timestamps).
func TestCreateNode_HappyPath(t *testing.T) {
	svc, store, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	node := nodeCreateInput("DP1", "http://dp1:9090")
	node.Enabled = true // the handler resolves the omitted-field default
	if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	if node.ID == "" || node.InstanceID != instanceID {
		t.Fatalf("node fields not initialized: %+v", node)
	}
	if !node.Enabled {
		t.Error("enabled must default to true")
	}
	if node.DisabledAt != nil {
		t.Error("disabled_at must be null on a fresh node")
	}
	if node.CreatedAt.IsZero() || node.UpdatedAt.IsZero() {
		t.Error("timestamps must be set")
	}

	// Round-trip through the store
	stored, err := svc.GetNode(context.Background(), instanceID, node.ID)
	if err != nil {
		t.Fatalf("GetNode failed: %v", err)
	}
	if stored.Name != "DP1" || !stored.Enabled {
		t.Errorf("stored node mismatch: %+v", stored)
	}
	_ = store
}

// TestCreateNode_DisabledIsDated — spec v3.0 §3.1 (amended 2026-12-02): a
// node created disabled carries disabled_at from its creation, stored, so
// its reminder fires like any other disabled node's.
func TestCreateNode_DisabledIsDated(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	node := nodeCreateInput("DP1", "http://dp1:9090")
	node.Enabled = false
	if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	if node.DisabledAt == nil || node.DisabledAt.IsZero() {
		t.Fatal("a node created disabled must be dated")
	}
	if node.DisabledAt.Time() != node.CreatedAt.Time() {
		t.Errorf("disabled_at %v must be the creation time %v", node.DisabledAt.Time(), node.CreatedAt.Time())
	}

	stored, err := svc.GetNode(context.Background(), instanceID, node.ID)
	if err != nil {
		t.Fatalf("GetNode failed: %v", err)
	}
	if stored.Enabled || stored.DisabledAt == nil || stored.DisabledAt.IsZero() {
		t.Errorf("the date must be stored: %+v", stored)
	}
}

// TestCreateNode_StandardInstance: a standard instance carries nodes too, the
// servers of a standard cluster (spec v3.1 change 7), typed or not.
func TestCreateNode_StandardInstance(t *testing.T) {
	for _, instanceType := range []string{models.InstanceTypeStandard, ""} {
		svc, _, instanceID := newNodeTestService(t, instanceType, 50)
		if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("GW2", "http://gw2:9090")); err != nil {
			t.Errorf("type %q: expected the node to be created, got %v", instanceType, err)
		}
	}
}

// TestCreateNode_LimitExceeded tests node limit enforcement (spec v3.0 §4/§9:
// NODE_MAX_PER_INSTANCE is configurable).
func TestCreateNode_LimitExceeded(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 2)

	if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP1", "http://dp1:9090")); err != nil {
		t.Fatalf("first create failed: %v", err)
	}
	if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP2", "http://dp2:9090")); err != nil {
		t.Fatalf("second create failed: %v", err)
	}
	err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP3", "http://dp3:9090"))
	if !errors.Is(err, ErrNodeLimitExceeded) {
		t.Errorf("expected ErrNodeLimitExceeded, got %v", err)
	}
}

// TestCreateNode_DuplicateName tests name uniqueness enforcement with the
// conflicting node's name surfaced (spec v3.0 §4: 409 duplicate_node_name).
func TestCreateNode_DuplicateName(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP1", "http://dp1:9090")); err != nil {
		t.Fatalf("first create failed: %v", err)
	}
	err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("dp1", "http://dp2:9090"))
	if !errors.Is(err, ErrDuplicateNodeName) {
		t.Fatalf("expected ErrDuplicateNodeName, got %v", err)
	}
	var conflict *NodeConflictError
	if !errors.As(err, &conflict) || conflict.NodeName != "DP1" {
		t.Errorf("conflict must name the conflicting node, got %+v", conflict)
	}
}

// TestCreateNode_DuplicateURL tests control API URL uniqueness after
// normalization (spec v3.0 §4: 409 duplicate_node_url). A trailing slash and
// a case difference must collide.
func TestCreateNode_DuplicateURL(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP1", "http://dp1:9090")); err != nil {
		t.Fatalf("first create failed: %v", err)
	}
	err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP2", "http://DP1:9090/"))
	if !errors.Is(err, ErrDuplicateNodeURL) {
		t.Errorf("expected ErrDuplicateNodeURL after normalization, got %v", err)
	}
}

// TestCreateNode_TwoNodesWithoutGatewayURL tests that the optional gateway_url
// does not participate in uniqueness — two nodes without one coexist (this
// used to fail: the uniqueness ran on gateway_url, where two empty values
// collided).
func TestCreateNode_TwoNodesWithoutGatewayURL(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP1", "http://dp1:9090")); err != nil {
		t.Fatalf("first create failed: %v", err)
	}
	if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP2", "http://dp2:9090")); err != nil {
		t.Fatalf("second create without gateway_url failed: %v", err)
	}
}

// TestCreateNode_ConcurrentUniqueness tests that uniqueness holds under
// concurrency (spec v3.0 §4: "testé en concurrence"). Ten goroutines race to
// create the same name and URL; exactly one wins.
func TestCreateNode_ConcurrentUniqueness(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	const n = 10
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes, duplicateNames, duplicateURLs, others := 0, 0, 0, 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("DP-X", "http://dp-x:9090"))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrDuplicateNodeName):
				duplicateNames++
			case errors.Is(err, ErrDuplicateNodeURL):
				duplicateURLs++
			default:
				others++
			}
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Errorf("exactly one create must succeed, got %d", successes)
	}
	if duplicateNames+duplicateURLs != n-1 {
		t.Errorf("the other %d creates must be conflicts, got %d name + %d url (%d other)", n-1, duplicateNames, duplicateURLs, others)
	}
}

// meanwhile is a memStore that runs something once, as another caller would,
// while a create is under way: once the instance was read, when the first
// uniqueness slot is claimed.
type meanwhile struct {
	*memStore
	once sync.Once
	do   func()
}

func (m *meanwhile) PutJSONIfAbsent(ctx context.Context, key string, value interface{}) (bool, error) {
	m.once.Do(m.do)
	return m.memStore.PutJSONIfAbsent(ctx, key, value)
}

// TestCreateNode_KeepsAnEditOfTheInstance: the first node of a plain
// instance makes it a cluster, and an edit of the instance made while the
// node was being created stays. The whole record read at the start used to
// be written back, which put a new admin key back to the old one.
func TestCreateNode_KeepsAnEditOfTheInstance(t *testing.T) {
	svc, store, instanceID := newNodeTestService(t, models.InstanceTypeStandard, 50)
	ctx := context.Background()
	svc.store = &meanwhile{memStore: store, do: func() {
		store.PutJSON(ctx, models.KeyPrefixInstances+instanceID, map[string]interface{}{
			"id": instanceID, "name": "CP", "admin_api_url": "http://cp:9180",
			"type": models.InstanceTypeStandard, "admin_key": "the-new-key",
		})
	}}

	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("GW2", "http://gw2:9090")); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	var instance models.Instance
	store.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance)
	if instance.AdminKey != "the-new-key" {
		t.Errorf("the edit made meanwhile was undone: admin key %q", instance.AdminKey)
	}
	if instance.NodeSource != models.NodeSourceStatic {
		t.Errorf("the instance must be a cluster now, got node_source %q", instance.NodeSource)
	}
}

// TestCreateNode_InstanceMovedToDNSMeanwhile: an instance given its nodes by
// DNS while a node was being entered by hand is not turned back, and the node
// is not kept.
func TestCreateNode_InstanceMovedToDNSMeanwhile(t *testing.T) {
	svc, store, instanceID := newNodeTestService(t, models.InstanceTypeStandard, 50)
	ctx := context.Background()
	svc.store = &meanwhile{memStore: store, do: func() {
		store.PutJSON(ctx, models.KeyPrefixInstances+instanceID, map[string]interface{}{
			"id": instanceID, "name": "CP", "admin_api_url": "http://cp:9180",
			"type": models.InstanceTypeStandard, "node_source": models.NodeSourceDNS,
			"node_dns": "apisix.example:9090",
		})
	}}

	err := svc.CreateNode(ctx, instanceID, nodeCreateInput("GW2", "http://gw2:9090"))
	if !errors.Is(err, ErrNodesFromDNS) {
		t.Fatalf("expected ErrNodesFromDNS, got %v", err)
	}
	var instance models.Instance
	store.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance)
	if instance.NodeSource != models.NodeSourceDNS {
		t.Errorf("the instance must keep its nodes from DNS, got %q", instance.NodeSource)
	}
	if nodes, _ := svc.StoredNodes(ctx, instanceID); len(nodes) != 0 {
		t.Errorf("the node must not be kept, got %d", len(nodes))
	}
}

// TestCreateNode_ConcurrentLimit: creates racing for the last places of an
// instance get no more than there are. Each used to count the nodes before
// any of them was written, and all found room.
func TestCreateNode_ConcurrentLimit(t *testing.T) {
	const limit, n = 2, 10
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, limit)

	var wg sync.WaitGroup
	var created, refused atomic.Int32
	for i := range n {
		wg.Go(func() {
			err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput(
				fmt.Sprintf("DP%d", i), fmt.Sprintf("http://dp%d:9090", i)))
			switch {
			case err == nil:
				created.Add(1)
			case errors.Is(err, ErrNodeLimitExceeded):
				refused.Add(1)
			default:
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
	wg.Wait()

	if created.Load() != limit || refused.Load() != n-limit {
		t.Errorf("want %d created and %d refused, got %d and %d", limit, n-limit, created.Load(), refused.Load())
	}
	if nodes, _ := svc.StoredNodes(context.Background(), instanceID); len(nodes) != limit {
		t.Errorf("want %d nodes stored, got %d", limit, len(nodes))
	}
}

// TestCreateNode_LimitReachedByAnotherBackend: a node a second backend on the
// same etcd added while this one was creating its own, which the
// lock of this one does not see, takes the last place: this one gives its
// node up, and leaves nothing of it.
func TestCreateNode_LimitReachedByAnotherBackend(t *testing.T) {
	svc, store, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 2)
	ctx := context.Background()
	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("DP1", "http://dp1:9090")); err != nil {
		t.Fatalf("first create failed: %v", err)
	}
	svc.store = &meanwhile{memStore: store, do: func() {
		store.PutJSON(ctx, nodeKey(instanceID, "elsewhere"), models.Node{
			ID: "elsewhere", InstanceID: instanceID, Name: "DP2", ControlAPIURL: "http://dp2:9090", Enabled: true,
		})
	}}

	err := svc.CreateNode(ctx, instanceID, nodeCreateInput("DP3", "http://dp3:9090"))
	if !errors.Is(err, ErrNodeLimitExceeded) {
		t.Fatalf("expected ErrNodeLimitExceeded, got %v", err)
	}
	nodes, _ := svc.StoredNodes(ctx, instanceID)
	if len(nodes) != 2 {
		t.Errorf("want the 2 nodes of the limit, got %d", len(nodes))
	}
	for _, kind := range []struct{ kind, value string }{{"name", "dp3"}, {"url", "http://dp3:9090"}} {
		if holder, _ := svc.reserveIndex(ctx, instanceID, kind.kind, kind.value, "check"); holder != "" {
			t.Errorf("the %s of the node given up must be free, held by %q", kind.kind, holder)
		}
	}
}

// TestUpdateNode_DisabledAtTransitions tests the disabled_at lifecycle
// (spec v3.0 §3.1: set on enabled→disabled, cleared on the way back,
// preserved when unchanged).
func TestUpdateNode_DisabledAtTransitions(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	node := nodeCreateInput("DP1", "http://dp1:9090")
	node.Enabled = true
	if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("create failed: %v", err)
	}

	// Disable: disabled_at is set
	node.Enabled = false
	if err := svc.UpdateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("disable update failed: %v", err)
	}
	if node.DisabledAt == nil || node.DisabledAt.IsZero() {
		t.Fatal("disabled_at must be set when disabling")
	}
	disabledAt := *node.DisabledAt

	// Re-enable: disabled_at is cleared
	node.Enabled = true
	if err := svc.UpdateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("enable update failed: %v", err)
	}
	if node.DisabledAt != nil {
		t.Fatal("disabled_at must be cleared when re-enabling")
	}

	// Disable again, then update a field without touching enabled: the date
	// is preserved.
	node.Enabled = false
	if err := svc.UpdateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("second disable failed: %v", err)
	}
	disabledAt = *node.DisabledAt
	node.Description = "maintaining"
	if err := svc.UpdateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("neutral update failed: %v", err)
	}
	if node.DisabledAt == nil || !node.DisabledAt.Time().Equal(disabledAt.Time()) {
		t.Errorf("disabled_at must be preserved on unrelated updates: %v vs %v", node.DisabledAt, disabledAt)
	}
}

// TestUpdateNode_PreservesCreatedAt tests that updating preserves the creation
// timestamp and refreshes the update one.
func TestUpdateNode_PreservesCreatedAt(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	node := nodeCreateInput("DP1", "http://dp1:9090")
	if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	createdAt := node.CreatedAt

	node.Description = "edited"
	if err := svc.UpdateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if !node.CreatedAt.Time().Equal(createdAt.Time()) {
		t.Error("created_at must be preserved on update")
	}
}

// TestDeleteNode_ReleasesIndexes tests that deleting a node frees its
// uniqueness slots, so the same name and URL can be reused right away.
func TestDeleteNode_ReleasesIndexes(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	node := nodeCreateInput("DP1", "http://dp1:9090")
	if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if err := svc.DeleteNode(context.Background(), instanceID, node.ID); err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	reuse := nodeCreateInput("DP1", "http://dp1:9090")
	if err := svc.CreateNode(context.Background(), instanceID, reuse); err != nil {
		t.Errorf("recreating with the same name and URL after delete must succeed, got %v", err)
	}
}

// TestListNodes_EmptyInstance tests listing nodes from an instance with none.
func TestListNodes_EmptyInstance(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	nodes, err := svc.ListNodes(context.Background(), instanceID)
	if err != nil {
		t.Fatalf("ListNodes failed: %v", err)
	}
	if nodes == nil || len(nodes) != 0 {
		t.Errorf("expected an empty (non-nil) list, got %+v", nodes)
	}
}

// TestDisableEnableNode tests the dedicated endpoints' semantics: disable
// stamps disabled_at, enable clears it (spec v3.0 §3.1).
func TestDisableEnableNode(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	node := nodeCreateInput("DP1", "http://dp1:9090")
	node.Enabled = true
	if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("create failed: %v", err)
	}

	if err := svc.DisableNode(context.Background(), instanceID, node.ID); err != nil {
		t.Fatalf("disable failed: %v", err)
	}
	stored, _ := svc.GetNode(context.Background(), instanceID, node.ID)
	if stored.Enabled || stored.DisabledAt == nil {
		t.Errorf("DisableNode must set enabled=false and stamp disabled_at, got %+v", stored)
	}

	if err := svc.EnableNode(context.Background(), instanceID, node.ID); err != nil {
		t.Fatalf("enable failed: %v", err)
	}
	stored, _ = svc.GetNode(context.Background(), instanceID, node.ID)
	if !stored.Enabled || stored.DisabledAt != nil {
		t.Errorf("EnableNode must set enabled=true and clear disabled_at, got %+v", stored)
	}
}

// TestCascadeDeleteNodes tests that deleting the instance removes every node
// and index entry (spec v3.0 §5.6: cascade on /nodes/<instanceID>/*).
func TestCascadeDeleteNodes(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	for _, n := range []struct{ name, url string }{
		{"DP1", "http://dp1:9090"},
		{"DP2", "http://dp2:9090"},
	} {
		node := nodeCreateInput(n.name, n.url)
		node.Enabled = true
		if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
			t.Fatalf("create %s failed: %v", n.name, err)
		}
	}

	if err := svc.CascadeDeleteNodes(context.Background(), instanceID); err != nil {
		t.Fatalf("cascade failed: %v", err)
	}

	nodes, err := svc.ListNodes(context.Background(), instanceID)
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if len(nodes) != 0 {
		t.Errorf("cascade must leave no node behind, got %d", len(nodes))
	}
}

// TestUpdateNode_ErrorPaths tests the update guards: missing required fields
// and uniqueness conflicts.
func TestUpdateNode_ErrorPaths(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	first := nodeCreateInput("DP1", "http://dp1:9090")
	first.Enabled = true
	if err := svc.CreateNode(context.Background(), instanceID, first); err != nil {
		t.Fatalf("create first failed: %v", err)
	}
	second := nodeCreateInput("DP2", "http://dp2:9090")
	second.Enabled = true
	if err := svc.CreateNode(context.Background(), instanceID, second); err != nil {
		t.Fatalf("create second failed: %v", err)
	}

	// Blank name refused
	blank := *first
	blank.Name = "  "
	if err := svc.UpdateNode(context.Background(), instanceID, &blank); err == nil {
		t.Error("a blank name must be refused")
	}

	// Missing control URL refused
	missingURL := *first
	missingURL.ControlAPIURL = ""
	if err := svc.UpdateNode(context.Background(), instanceID, &missingURL); err == nil {
		t.Error("a missing control API URL must be refused")
	}

	// Renaming onto another node's name conflicts and names the holder
	rename := *first
	rename.Name = "dp2"
	err := svc.UpdateNode(context.Background(), instanceID, &rename)
	if !errors.Is(err, ErrDuplicateNodeName) {
		t.Errorf("expected ErrDuplicateNodeName, got %v", err)
	}
	var conflict *NodeConflictError
	if !errors.As(err, &conflict) || conflict.NodeName != "DP2" {
		t.Errorf("conflict must name the holder, got %+v", conflict)
	}

	// Moving onto another node's URL conflicts too
	reurl := *first
	reurl.ControlAPIURL = "http://dp2:9090"
	if err := svc.UpdateNode(context.Background(), instanceID, &reurl); !errors.Is(err, ErrDuplicateNodeURL) {
		t.Errorf("expected ErrDuplicateNodeURL, got %v", err)
	}
}

// TestUpdateNode_RefusedEditKeepsItsSlots: an edit of the name and the
// address, refused for the address, leaves the node holding its name. The
// name used to be given up before the address was checked, so another node
// could take it while the record still had it, and the same rename tried
// again with a free address was refused as a duplicate of the node itself.
func TestUpdateNode_RefusedEditKeepsItsSlots(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)
	ctx := context.Background()

	first := nodeCreateInput("DP1", "http://dp1:9090")
	if err := svc.CreateNode(ctx, instanceID, first); err != nil {
		t.Fatalf("create first failed: %v", err)
	}
	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("DP2", "http://dp2:9090")); err != nil {
		t.Fatalf("create second failed: %v", err)
	}

	edit := *first
	edit.Name, edit.ControlAPIURL = "DP3", "http://dp2:9090"
	if err := svc.UpdateNode(ctx, instanceID, &edit); !errors.Is(err, ErrDuplicateNodeURL) {
		t.Fatalf("expected ErrDuplicateNodeURL, got %v", err)
	}

	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("dp1", "http://dp4:9090")); !errors.Is(err, ErrDuplicateNodeName) {
		t.Errorf("DP1 must still be its node's, got %v", err)
	}
	retry := *first
	retry.Name, retry.ControlAPIURL = "DP3", "http://dp3:9090"
	if err := svc.UpdateNode(ctx, instanceID, &retry); err != nil {
		t.Fatalf("the same rename with a free address must pass, got %v", err)
	}
	// Saved, the node gives up its old name and address.
	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("DP1", "http://dp1:9090")); err != nil {
		t.Errorf("DP1 and its address must be free once the rename is saved, got %v", err)
	}
}

// failingNodePut is a memStore that cannot write one key.
type failingNodePut struct {
	*memStore
	key string
}

func (f *failingNodePut) PutJSON(ctx context.Context, key string, value interface{}) error {
	if key == f.key {
		return errors.New("etcd is not answering")
	}
	return f.memStore.PutJSON(ctx, key, value)
}

// WriteAll cannot write it either: a transaction that holds it is not made.
func (f *failingNodePut) WriteAll(ctx context.Context, put map[string]interface{}, del ...string) error {
	if _, ok := put[f.key]; ok {
		return errors.New("etcd is not answering")
	}
	return f.memStore.WriteAll(ctx, put, del...)
}

// TestUpdateNode_FailedWriteKeepsItsSlots: an edit whose record could not be
// written gives back the name and address it claimed, and keeps the old ones.
func TestUpdateNode_FailedWriteKeepsItsSlots(t *testing.T) {
	svc, store, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)
	ctx := context.Background()

	node := nodeCreateInput("DP1", "http://dp1:9090")
	if err := svc.CreateNode(ctx, instanceID, node); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	svc.store = &failingNodePut{memStore: store, key: nodeKey(instanceID, node.ID)}

	edit := *node
	edit.Name, edit.ControlAPIURL = "DP2", "http://dp2:9090"
	if err := svc.UpdateNode(ctx, instanceID, &edit); err == nil {
		t.Fatal("the edit must fail with its record")
	}

	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("DP2", "http://dp2:9090")); err != nil {
		t.Errorf("the name and address the failed edit claimed must be free, got %v", err)
	}
	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("DP1", "http://dp3:9090")); !errors.Is(err, ErrDuplicateNodeName) {
		t.Errorf("DP1 must still be its node's, got %v", err)
	}
	if err := svc.CreateNode(ctx, instanceID, nodeCreateInput("DP4", "http://dp1:9090")); !errors.Is(err, ErrDuplicateNodeURL) {
		t.Errorf("its address must still be its node's, got %v", err)
	}
}

// TestUpdateNode_LeftoverSlotIsItsOwn: a name a node holds already, as a
// refused edit left behind before it gave back what it claimed, does not
// refuse that node its own rename.
func TestUpdateNode_LeftoverSlotIsItsOwn(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)
	ctx := context.Background()

	node := nodeCreateInput("DP1", "http://dp1:9090")
	if err := svc.CreateNode(ctx, instanceID, node); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if holder, err := svc.reserveIndex(ctx, instanceID, "name", "dp2", node.ID); err != nil || holder != "" {
		t.Fatalf("could not leave a slot behind: %q, %v", holder, err)
	}

	edit := *node
	edit.Name = "DP2"
	if err := svc.UpdateNode(ctx, instanceID, &edit); err != nil {
		t.Errorf("the node's own slot must not refuse it, got %v", err)
	}
}

// TestGetNode_WrongInstanceIsNotFound tests the belongs-to enforcement
// (spec v3.0 §5.2: a nodeId of another instance is a 404).
func TestGetNode_WrongInstanceIsNotFound(t *testing.T) {
	svc, _, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 50)

	node := nodeCreateInput("DP1", "http://dp1:9090")
	if err := svc.CreateNode(context.Background(), instanceID, node); err != nil {
		t.Fatalf("create failed: %v", err)
	}

	if _, err := svc.GetNode(context.Background(), "other-instance", node.ID); !errors.Is(err, ErrNodeNotFound) {
		t.Errorf("expected ErrNodeNotFound for a foreign instance, got %v", err)
	}
}

// TestTestNodeConnection_HappyPath tests a successful connection test: the
// probe hits the node's Control API healthcheck (spec v3.0 §5.2), and
// reachable means 2xx (§3.3).
func TestTestNodeConnection_HappyPath(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/healthcheck" {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("healthy"))
		}
	}))
	defer ts.Close()

	cfg := &config.Config{
		Node: config.NodeConfig{
			MaxPerInstance: 50,
			AllowLoopback:  true,
			TestTimeoutSec: 10,
		},
	}
	service := &NodeService{store: newMemStore(), cfg: cfg}

	node := &models.Node{
		ID:            "test-node-1",
		InstanceID:    "test-instance",
		Name:          "Test Node",
		ControlAPIURL: ts.URL,
		Enabled:       true,
	}

	result, err := service.TestNodeConnection(context.Background(), node, NodeGuard{AllowLoopback: true, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !result.Reachable {
		t.Error("expected node to be reachable")
	}
	if result.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", result.StatusCode)
	}
}

// TestTestNodeConnection_Non2xxIsUnreachable pins the 2xx rule of §3.3: a 404
// response is a reply, but not a reachable Control API.
func TestTestNodeConnection_Non2xxIsUnreachable(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer ts.Close()

	cfg := &config.Config{Node: config.NodeConfig{AllowLoopback: true, TestTimeoutSec: 10}}
	service := &NodeService{store: newMemStore(), cfg: cfg}

	node := &models.Node{ID: "n1", ControlAPIURL: ts.URL, Enabled: true}
	result, err := service.TestNodeConnection(context.Background(), node, NodeGuard{AllowLoopback: true, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if result.Reachable {
		t.Errorf("a 404 Control API must not count as reachable")
	}
	if !strings.Contains(result.Error, "HTTP 404") {
		t.Errorf("the failure must say what answered, got %q", result.Error)
	}
}

// TestTestNodeConnection_DisabledNode tests that testing a disabled node is a conflict.
func TestTestNodeConnection_DisabledNode(t *testing.T) {
	cfg := &config.Config{Node: config.NodeConfig{AllowLoopback: true, TestTimeoutSec: 10}}
	service := &NodeService{store: newMemStore(), cfg: cfg}

	node := &models.Node{
		ID:         "test-node-1",
		InstanceID: "test-instance",
		Name:       "Test Node",
		GatewayURL: "http://example.com:9080",
		Enabled:    false,
	}

	_, err := service.TestNodeConnection(context.Background(), node, NodeGuard{AllowLoopback: true, Timeout: 10 * time.Second})
	if !errors.Is(err, ErrNodeDisabled) {
		t.Errorf("expected ErrNodeDisabled, got: %v", err)
	}
}

// TestNodeListLess orders two nodes newest-first by creation time, unknown
// dates last, id as the tie-break — the comparator ListNodes is sorted with.
func TestNodeListLess(t *testing.T) {
	t0 := models.NullTime(time.Now().Add(-3 * time.Hour))
	t1 := models.NullTime(time.Now().Add(-1 * time.Hour))

	cases := []struct {
		name string
		a, b *models.Node
		want bool
	}{
		{"newer first", &models.Node{ID: "a", CreatedAt: t1}, &models.Node{ID: "b", CreatedAt: t0}, true},
		{"equal date, lower id first", &models.Node{ID: "a", CreatedAt: t0}, &models.Node{ID: "b", CreatedAt: t0}, true},
		{"unknown date last", &models.Node{ID: "a", CreatedAt: t0}, &models.Node{ID: "b"}, true},
		{"older is not before newer", &models.Node{ID: "a", CreatedAt: t0}, &models.Node{ID: "b", CreatedAt: t1}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := nodeListLess(tc.a, tc.b); got != tc.want {
				t.Errorf("nodeListLess(%s,%s) = %v, want %v", tc.a.ID, tc.b.ID, got, tc.want)
			}
		})
	}
}

// TestListNodes_NewestFirst — ListNodes reads an etcd map (random order) and
// must return the nodes newest-first, with an unknown-created node last.
func TestListNodes_NewestFirst(t *testing.T) {
	store := newMemStore()
	cfg := &config.Config{Node: config.NodeConfig{MaxPerInstance: 50, AllowLoopback: true}}
	svc := &NodeService{store: store, cfg: cfg}
	instanceID := "inst-ord"
	ctx := context.Background()

	if err := store.PutJSON(ctx, models.KeyPrefixInstances+instanceID, map[string]interface{}{"id": instanceID, "type": models.InstanceTypeDecoupled}); err != nil {
		t.Fatalf("seed instance: %v", err)
	}

	makeNode := func(id string, created models.NullTime) {
		if err := store.PutJSON(ctx, nodeKey(instanceID, id), models.Node{ID: id, Name: id, Enabled: true, CreatedAt: created}); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	newer := models.NullTime(time.Now().Add(-1 * time.Hour))
	older := models.NullTime(time.Now().Add(-3 * time.Hour))
	makeNode("n3", newer)             // newest
	makeNode("n1", models.NullTime{}) // unknown -> last
	makeNode("n2", older)             // oldest

	got, err := svc.ListNodes(ctx, instanceID)
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(got))
	}
	var ids []string
	for _, n := range got {
		ids = append(ids, n.ID)
	}
	want := []string{"n3", "n2", "n1"}
	for i := range want {
		if ids[i] != want[i] {
			t.Errorf("order[%d] = %s, want %s (full: %v)", i, ids[i], want[i], ids)
		}
	}
}

// hookedStore honours its context, as etcd's client does, and calls a hook
// once: before a node's record is written, or after it is read.
type hookedStore struct {
	*memStore
	beforePut, afterGet func()
}

func isNodeRecord(key string) bool {
	return strings.HasPrefix(key, models.KeyPrefixNodes) && !strings.Contains(key, "/__idx_")
}

func once(hook *func()) {
	if call := *hook; call != nil {
		*hook = nil
		call()
	}
}

func (h *hookedStore) GetJSON(ctx context.Context, key string, dest interface{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := h.memStore.GetJSON(ctx, key, dest)
	if isNodeRecord(key) {
		once(&h.afterGet)
	}
	return err
}

func (h *hookedStore) PutJSON(ctx context.Context, key string, value interface{}) error {
	if isNodeRecord(key) {
		once(&h.beforePut)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.memStore.PutJSON(ctx, key, value)
}

// WriteAll is a write of the record when it puts one, as PutJSON is.
func (h *hookedStore) WriteAll(ctx context.Context, put map[string]interface{}, del ...string) error {
	for key := range put {
		if isNodeRecord(key) {
			once(&h.beforePut)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.memStore.WriteAll(ctx, put, del...)
}

func (h *hookedStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.memStore.Delete(ctx, key)
}

func (h *hookedStore) List(ctx context.Context, prefix string) (map[string][]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return h.memStore.List(ctx, prefix)
}

func (h *hookedStore) DeletePrefix(ctx context.Context, prefix string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.memStore.DeletePrefix(ctx, prefix)
}

// TestNodeWrites_OutliveTheCaller: a browser closed while a node is created,
// edited or deleted leaves no name or address taken by nobody.
func TestNodeWrites_OutliveTheCaller(t *testing.T) {
	svc, mem, instanceID := newNodeTestService(t, models.InstanceTypeStandard, 50)
	store := &hookedStore{memStore: mem}
	svc.store = store

	ctx, leave := context.WithCancel(context.Background())
	store.beforePut = leave
	node := nodeCreateInput("gw2", "http://gw2:9090")
	if err := svc.CreateNode(ctx, instanceID, node); err != nil {
		t.Fatalf("create: %v", err)
	}

	ctx, leave = context.WithCancel(context.Background())
	store.beforePut = leave
	edit := *node
	edit.Name, edit.ControlAPIURL = "gw3", "http://gw3:9090"
	if err := svc.UpdateNode(ctx, instanceID, &edit); err != nil {
		t.Fatalf("edit: %v", err)
	}

	ctx, leave = context.WithCancel(context.Background())
	store.afterGet = leave
	if err := svc.DeleteNode(ctx, instanceID, node.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	for key := range mem.data {
		if strings.HasPrefix(key, models.KeyPrefixNodes) {
			t.Errorf("%s was left behind", key)
		}
	}
}

// TestSettleWrites_OutliveTheCaller: what a saved instance asks of its nodes
// is made whole when the caller leaves. Stopped at the first node, the others
// kept an Admin API, and its key, that a decoupled instance's do not have.
func TestSettleWrites_OutliveTheCaller(t *testing.T) {
	svc, mem, instanceID := newNodeTestService(t, models.InstanceTypeStandard, 50)
	store := &hookedStore{memStore: mem}
	svc.store = store
	for _, id := range []string{"gw1", "gw2"} {
		admin := "http://" + id + ":9180"
		if err := mem.PutJSON(context.Background(), nodeKey(instanceID, id), models.Node{
			ID: id, InstanceID: instanceID, Name: id, Enabled: true, ControlAPIURL: "http://" + id + ":9090",
			AdminAPIURL: admin, AdminKey: "k-" + id,
		}); err != nil {
			t.Fatal(err)
		}
	}

	ctx, leave := context.WithCancel(context.Background())
	store.beforePut = leave
	if err := svc.DropAdminAPIs(ctx, instanceID); err != nil {
		t.Fatalf("Admin APIs of an instance made decoupled: %v", err)
	}
	nodes, err := svc.StoredNodes(context.Background(), instanceID)
	if err != nil || len(nodes) != 2 {
		t.Fatalf("nodes: %v, %v", nodes, err)
	}
	for _, node := range nodes {
		if node.AdminAPIURL != "" || node.AdminKey != "" {
			t.Errorf("%s still has its Admin API, or its key", node.Name)
		}
	}

	ctx, leave = context.WithCancel(context.Background())
	leave()
	if err := svc.CascadeDeleteNodes(ctx, instanceID); err != nil {
		t.Fatalf("nodes of a static cluster dropped: %v", err)
	}
	for key := range mem.data {
		if strings.HasPrefix(key, models.KeyPrefixNodes) {
			t.Errorf("%s was left behind", key)
		}
	}
}

// unansweredPut writes a node's record, and says it did not.
type unansweredPut struct{ *memStore }

func (u *unansweredPut) PutJSON(ctx context.Context, key string, value interface{}) error {
	if err := u.memStore.PutJSON(ctx, key, value); err != nil || !isNodeRecord(key) {
		return err
	}
	return errors.New("no answer")
}

// TestCreateNode_FailedWriteLeavesNothing: a node whose creation is reported
// as failed is not there, and can be created again.
func TestCreateNode_FailedWriteLeavesNothing(t *testing.T) {
	svc, mem, instanceID := newNodeTestService(t, models.InstanceTypeStandard, 50)
	svc.store = &unansweredPut{mem}
	if err := svc.CreateNode(context.Background(), instanceID, nodeCreateInput("gw2", "http://gw2:9090")); err == nil {
		t.Fatal("expected the failure of the write")
	}
	for key := range mem.data {
		if strings.HasPrefix(key, models.KeyPrefixNodes) {
			t.Errorf("%s was left behind", key)
		}
	}
}

// TestCascadeDeleteNodes_WaitsForAWrite: a node the poller is recording
// something on is not written back once the nodes are deleted.
func TestCascadeDeleteNodes_WaitsForAWrite(t *testing.T) {
	ctx := context.Background()
	svc, mem, instanceID := newNodeTestService(t, models.InstanceTypeStandard, 50)
	node := nodeCreateInput("gw2", "http://gw2:9090")
	node.AdminAPIURL = "http://gw2:9180"
	if err := svc.CreateNode(ctx, instanceID, node); err != nil {
		t.Fatal(err)
	}

	store := &hookedStore{memStore: mem}
	svc.store = store
	deleted := make(chan error, 1)
	store.afterGet = func() {
		go func() { deleted <- svc.CascadeDeleteNodes(ctx, instanceID) }()
		// Time for it to go through, if nothing held it.
		time.Sleep(50 * time.Millisecond)
	}
	if err := svc.SetAdminAPIVerified(ctx, &models.Instance{ID: instanceID, AdminAPIURL: "http://gw1:9180"}, node.ID, node.AdminAPIURL, true); err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	if nodes, err := svc.StoredNodes(ctx, instanceID); err != nil || len(nodes) != 0 {
		t.Errorf("%d nodes are back, %v", len(nodes), err)
	}
}

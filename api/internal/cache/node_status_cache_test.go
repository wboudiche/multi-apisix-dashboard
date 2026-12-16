// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements. See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership. The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

package cache

import (
	"sync"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

func TestNewNodeStatusCache(t *testing.T) {
	cache := NewNodeStatusCache()
	if cache == nil {
		t.Fatal("NewNodeStatusCache returned nil")
	}

	all := cache.GetAll()
	if len(all) != 0 {
		t.Errorf("expected empty cache, got %d entries", len(all))
	}
}

func TestNodeStatusCache_SetGet(t *testing.T) {
	cache := NewNodeStatusCache()
	
	status := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: time.Now(),
	}
	status.ControlAPI.Reachable = true
	status.ControlAPI.LatencyMs = 10
	status.Gateway.State = models.GatewayStateUp
	status.Gateway.HTTPStatus = 200
	status.Gateway.LatencyMs = 15

	// Set and get round-trip
	cache.Set("inst1", "node1", status)
	
	retrieved, ok := cache.Get("inst1", "node1")
	if !ok {
		t.Fatal("expected to find status, got not found")
	}
	
	if retrieved.State != status.State {
		t.Errorf("State mismatch: expected %v, got %v", status.State, retrieved.State)
	}
	if retrieved.ControlAPI.Reachable != status.ControlAPI.Reachable {
		t.Errorf("ControlAPI.Reachable mismatch: expected %v, got %v", status.ControlAPI.Reachable, retrieved.ControlAPI.Reachable)
	}
	if retrieved.Gateway.State != status.Gateway.State {
		t.Errorf("Gateway.State mismatch: expected %v, got %v", status.Gateway.State, retrieved.Gateway.State)
	}

	// Get with wrong instanceID
	_, ok = cache.Get("wrong-inst", "node1")
	if ok {
		t.Error("expected not found with wrong instanceID, but found entry")
	}

	// Get with wrong nodeID
	_, ok = cache.Get("inst1", "wrong-node")
	if ok {
		t.Error("expected not found with wrong nodeID, but found entry")
	}
}

func TestNodeStatusCache_Delete(t *testing.T) {
	cache := NewNodeStatusCache()
	
	status := models.NodeStatusCache{
		State: models.NodeStateHealthy,
	}
	
	// Set a status
	cache.Set("inst1", "node1", status)
	
	// Verify it exists
	_, ok := cache.Get("inst1", "node1")
	if !ok {
		t.Fatal("expected to find status before delete")
	}
	
	// Delete it
	cache.Delete("inst1", "node1")
	
	// Verify it's gone
	_, ok = cache.Get("inst1", "node1")
	if ok {
		t.Error("expected not found after delete, but found entry")
	}
	
	// Delete non-existent key (should be a no-op)
	cache.Delete("inst1", "node1")
	cache.Delete("nonexistent", "key")
}

func TestNodeStatusCache_GetAllForInstance(t *testing.T) {
	cache := NewNodeStatusCache()
	
	status1 := models.NodeStatusCache{State: models.NodeStateHealthy}
	status2 := models.NodeStatusCache{State: models.NodeStateDegraded}
	status3 := models.NodeStatusCache{State: models.NodeStateUnreachable}
	
	// Set entries for instance-A and instance-B
	cache.Set("instance-A", "node1", status1)
	cache.Set("instance-A", "node2", status2)
	cache.Set("instance-B", "node1", status3)
	
	// Get all for instance-A
	results := cache.GetAllForInstance("instance-A")
	
	if len(results) != 2 {
		t.Errorf("expected 2 entries for instance-A, got %d", len(results))
	}
	
	// Verify keys are node IDs (without instance prefix)
	if _, ok := results["node1"]; !ok {
		t.Error("expected to find node1 in instance-A results")
	}
	if _, ok := results["node2"]; !ok {
		t.Error("expected to find node2 in instance-A results")
	}
	
	// Verify correct states
	if results["node1"].State != models.NodeStateHealthy {
		t.Errorf("expected node1 to be healthy, got %v", results["node1"].State)
	}
	if results["node2"].State != models.NodeStateDegraded {
		t.Errorf("expected node2 to be degraded, got %v", results["node2"].State)
	}
	
	// Verify instance-B's node is not included
	if _, ok := results["instance-B/node1"]; ok {
		t.Error("instance-B entries should not appear in instance-A results")
	}
	
	// Verify GetAllForInstance for instance-B
	resultsB := cache.GetAllForInstance("instance-B")
	if len(resultsB) != 1 {
		t.Errorf("expected 1 entry for instance-B, got %d", len(resultsB))
	}
	if resultsB["node1"].State != models.NodeStateUnreachable {
		t.Errorf("expected node1 in instance-B to be unreachable, got %v", resultsB["node1"].State)
	}
}

func TestNodeStatusCache_GetAll(t *testing.T) {
	cache := NewNodeStatusCache()
	
	status1 := models.NodeStatusCache{State: models.NodeStateHealthy}
	status2 := models.NodeStatusCache{State: models.NodeStateDegraded}
	status3 := models.NodeStatusCache{State: models.NodeStateUnreachable}
	
	// Set 3 different instance/node combinations
	cache.Set("inst1", "node1", status1)
	cache.Set("inst2", "node2", status2)
	cache.Set("inst3", "node3", status3)
	
	// Get all entries
	all := cache.GetAll()
	
	if len(all) != 3 {
		t.Errorf("expected 3 entries, got %d", len(all))
	}
	
	// Verify full "instanceID/nodeID" keys
	if _, ok := all["inst1/node1"]; !ok {
		t.Error("expected to find inst1/node1")
	}
	if _, ok := all["inst2/node2"]; !ok {
		t.Error("expected to find inst2/node2")
	}
	if _, ok := all["inst3/node3"]; !ok {
		t.Error("expected to find inst3/node3")
	}
	
	// Verify states
	if all["inst1/node1"].State != models.NodeStateHealthy {
		t.Errorf("expected inst1/node1 to be healthy, got %v", all["inst1/node1"].State)
	}
	if all["inst2/node2"].State != models.NodeStateDegraded {
		t.Errorf("expected inst2/node2 to be degraded, got %v", all["inst2/node2"].State)
	}
	if all["inst3/node3"].State != models.NodeStateUnreachable {
		t.Errorf("expected inst3/node3 to be unreachable, got %v", all["inst3/node3"].State)
	}
}

func TestNodeStatusCache_ConcurrentAccess(t *testing.T) {
	cache := NewNodeStatusCache()
	var wg sync.WaitGroup
	
	numGoroutines := 50
	opsPerGoroutine := 20
	
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			
			instanceID := "inst"
			for j := 0; j < opsPerGoroutine; j++ {
				nodeID := "node" + string(rune('0'+((id+j)%10)))
				
				// Set
				status := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: time.Now(),
				}
				cache.Set(instanceID, nodeID, status)
				
				// Get
				_, _ = cache.Get(instanceID, nodeID)
				
				// Delete (some operations)
				if j%3 == 0 {
					cache.Delete(instanceID, nodeID)
				}
			}
		}(i)
	}
	
	wg.Wait()
	
	// No assertion failures or panics means success
	// This test is meaningful only with `go test -race`
}

func TestNodeStatusCache_KeyFormat(t *testing.T) {
	cache := NewNodeStatusCache()
	
	status := models.NodeStatusCache{State: models.NodeStateHealthy}
	
	// Set status for "inst-a/node-b"
	cache.Set("inst-a", "node-b", status)
	
	// Get with correct instanceID/nodeID should succeed
	_, ok := cache.Get("inst-a", "node-b")
	if !ok {
		t.Error("expected to find entry with instanceID='inst-a' and nodeID='node-b'")
	}
	
	// Get with transposed args should fail
	// If we pass instanceID="inst-a/node" and nodeID="b",
	// the key would be "inst-a/node/b" which should not exist
	_, ok = cache.Get("inst-a/node", "b")
	if ok {
		t.Error("expected not to find entry with transposed key format")
	}
	
	// Verify the cache uses exactly "instanceID/nodeID" as the key
	all := cache.GetAll()
	if _, ok := all["inst-a/node-b"]; !ok {
		t.Error("expected key to be 'inst-a/node-b' in GetAll results")
	}
	if _, ok := all["inst-a/node/b"]; ok {
		t.Error("did not expect key 'inst-a/node/b' to exist")
	}
}

// TestNodeStatusCache_StaleReadsUnknown — spec v3.0 §3.2: a state whose last
// check is older than 3 x the poll interval reads as unknown, on every read
// path, without changing what is stored. Disabled and never-checked entries
// do not age.
func TestNodeStatusCache_StaleReadsUnknown(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := NewNodeStatusCache()
	c.now = func() time.Time { return now }
	c.SetStaleAfter(90 * time.Second) // 3 x 30s

	set := func(id string, state models.NodeState, age time.Duration) {
		c.Set("inst", id, models.NodeStatusCache{
			State:          state,
			DegradedReason: "gateway_down",
			LastCheckAt:    now.Add(-age),
		})
	}
	set("fresh", models.NodeStateHealthy, 89*time.Second)
	set("stale", models.NodeStateDegraded, 91*time.Second)
	set("disabled", models.NodeStateDisabled, 30*24*time.Hour)
	c.Set("inst", "never", models.NodeStatusCache{State: models.NodeStateHealthy})

	want := map[string]models.NodeState{
		"fresh":    models.NodeStateHealthy,
		"stale":    models.NodeStateUnknown,
		"disabled": models.NodeStateDisabled,
		"never":    models.NodeStateHealthy,
	}
	for id, state := range want {
		got, ok := c.Get("inst", id)
		if !ok || got.State != state {
			t.Errorf("Get %s: got %s, want %s", id, got.State, state)
		}
	}
	if got, _ := c.Get("inst", "stale"); got.DegradedReason != "" {
		t.Errorf("a stale state carries no degraded reason, got %q", got.DegradedReason)
	}
	all := c.GetAllForInstance("inst")
	if all["stale"].State != models.NodeStateUnknown || all["fresh"].State != models.NodeStateHealthy {
		t.Errorf("GetAllForInstance must read the same: %+v", all)
	}
	if c.GetAll()["inst/stale"].State != models.NodeStateUnknown {
		t.Error("GetAll must read the same")
	}

	// What is stored is unchanged: the next cycle's Update starts from it.
	c.Update("inst", "stale", func(s *models.NodeStatusCache) {
		if s.State != models.NodeStateDegraded {
			t.Errorf("the stored state must stay degraded, got %s", s.State)
		}
		s.LastCheckAt = now
	})
	if got, _ := c.Get("inst", "stale"); got.State != models.NodeStateDegraded {
		t.Errorf("a new check makes it current again, got %s", got.State)
	}

	// Without a threshold nothing ages.
	c.SetStaleAfter(0)
	set("old", models.NodeStateHealthy, 365*24*time.Hour)
	if got, _ := c.Get("inst", "old"); got.State != models.NodeStateHealthy {
		t.Errorf("staleAfter 0 turns aging off, got %s", got.State)
	}
}

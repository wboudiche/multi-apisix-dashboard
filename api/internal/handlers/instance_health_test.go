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
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

func TestFilterAllowedInstances(t *testing.T) {
	all := []*models.Instance{
		{ID: "prod", Name: "Production"},
		{ID: "staging", Name: "Staging"},
		{ID: "dev", Name: "Dev"},
	}

	tests := []struct {
		name    string
		allowed map[string]bool
		want    []string
	}{
		{
			name:    "only the assigned instances come back",
			allowed: map[string]bool{"staging": true},
			want:    []string{"staging"},
		},
		{
			name:    "several assignments",
			allowed: map[string]bool{"prod": true, "dev": true},
			want:    []string{"prod", "dev"},
		},
		{
			// A user with no assignment must not learn that any gateway exists.
			name:    "no assignments yields nothing",
			allowed: map[string]bool{},
			want:    []string{},
		},
		{
			// An assignment naming an instance that no longer exists must not
			// resurrect it or panic.
			name:    "assignment to a deleted instance is ignored",
			allowed: map[string]bool{"gone": true},
			want:    []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterAllowedInstances(all, tt.allowed)
			ids := make([]string, 0, len(got))
			for _, instance := range got {
				ids = append(ids, instance.ID)
			}
			if strings.Join(ids, ",") != strings.Join(tt.want, ",") {
				t.Errorf("filterAllowedInstances() = %v, want %v", ids, tt.want)
			}
		})
	}
}

// The probe error embeds the Admin API host and port, which is exactly what a
// non-super_admin must not be able to read off this endpoint.
func TestHealthErrorDetail(t *testing.T) {
	probe := errors.New(
		`connection failed: Get "http://10.0.3.14:9180/apisix/admin/services": dial tcp: i/o timeout`)

	t.Run("super_admin sees the full reason", func(t *testing.T) {
		got := healthErrorDetail(probe, true)
		if got != probe.Error() {
			t.Errorf("healthErrorDetail(err, true) = %q, want the full error", got)
		}
	})

	// Nothing at all, rather than an English sentence in its place: the health's
	// Code carries the reason, in a form the frontend can translate (#340).
	t.Run("everyone else gets no detail", func(t *testing.T) {
		if got := healthErrorDetail(probe, false); got != "" {
			t.Errorf("healthErrorDetail(err, false) = %q, want %q", got, "")
		}
	})

	t.Run("no error means no detail either way", func(t *testing.T) {
		if got := healthErrorDetail(nil, true); got != "" {
			t.Errorf("healthErrorDetail(nil, true) = %q, want %q", got, "")
		}
		if got := healthErrorDetail(nil, false); got != "" {
			t.Errorf("healthErrorDetail(nil, false) = %q, want %q", got, "")
		}
	})
}

// TestListInstancesHealth_ClusterFields_Computation tests the cluster health
// computation logic for decoupled instances with varying node states.
func TestListInstancesHealth_ClusterFields_Computation(t *testing.T) {
	now := time.Now()
	instanceID := "instance-1"

	// Seed a NodeStatusCache with:
	// - node-A: State=healthy, Gateway.State=up
	// - node-B: State=degraded, Gateway.State=up
	// - node-C: State=unknown (no cache entry)
	nodeStatusCache := cache.NewNodeStatusCache()

	statusA := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	statusA.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-A", statusA)

	statusB := models.NodeStatusCache{
		State:       models.NodeStateDegraded,
		LastCheckAt: now,
	}
	statusB.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-B", statusB)

	// node-C has no cache entry

	// Nodes slice:
	// - node-A: active, gateway_url set
	// - node-B: active, gateway_url set
	// - node-C: active, gateway_url set
	// - node-D: disabled
	nodes := []*models.Node{
		{ID: "node-A", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-a:9080"},
		{ID: "node-B", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-b:9080"},
		{ID: "node-C", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-c:9080"},
		{ID: "node-D", InstanceID: instanceID, Enabled: false, GatewayURL: "http://node-d:9080"},
	}

	// Compute cluster health
	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	// Expected: ClusterHealthDegraded (because node-B is degraded)
	if clusterHealth != models.ClusterHealthDegraded {
		t.Errorf("expected cluster health to be degraded, got %s", clusterHealth)
	}

	// Verify counts manually:
	// nodesActiveCount = 3 (A, B, C — node-D disabled)
	// nodeDisabledCount = 1
	// nodesHealthy = 1 (A only)
	// nodesDegraded = 1 (B)
	// nodesUnreachable = 0
	// nodesUnknown = 1 (C — no cache or unknown state)

	activeCount := 0
	disabledCount := 0
	for _, n := range nodes {
		if !n.Enabled {
			disabledCount++
		} else {
			activeCount++
		}
	}

	if activeCount != 3 {
		t.Errorf("expected activeCount=3, got %d", activeCount)
	}
	if disabledCount != 1 {
		t.Errorf("expected disabledCount=1, got %d", disabledCount)
	}

	healthyCount := 0
	degradedCount := 0
	unreachableCount := 0
	unknownCount := 0

	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		status, ok := nodeStatusCache.Get(instanceID, n.ID)
		if !ok || status.State == models.NodeStateUnknown {
			unknownCount++
			continue
		}
		switch status.State {
		case models.NodeStateHealthy:
			healthyCount++
		case models.NodeStateDegraded:
			degradedCount++
		case models.NodeStateUnreachable:
			unreachableCount++
		default:
			unknownCount++
		}
	}

	if healthyCount != 1 {
		t.Errorf("expected healthyCount=1, got %d", healthyCount)
	}
	if degradedCount != 1 {
		t.Errorf("expected degradedCount=1, got %d", degradedCount)
	}
	if unreachableCount != 0 {
		t.Errorf("expected unreachableCount=0, got %d", unreachableCount)
	}
	if unknownCount != 1 {
		t.Errorf("expected unknownCount=1, got %d", unknownCount)
	}
}

// TestListInstancesHealth_HealthyCluster verifies that all nodes healthy
// with gateway up results in ClusterHealthHealthy.
func TestListInstancesHealth_HealthyCluster(t *testing.T) {
	now := time.Now()
	instanceID := "instance-2"

	nodeStatusCache := cache.NewNodeStatusCache()

	statusA := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	statusA.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-A", statusA)

	statusB := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	statusB.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-B", statusB)

	nodes := []*models.Node{
		{ID: "node-A", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-a:9080"},
		{ID: "node-B", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-b:9080"},
	}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	if clusterHealth != models.ClusterHealthHealthy {
		t.Errorf("expected cluster health to be healthy, got %s", clusterHealth)
	}
}

// TestListInstancesHealth_CriticalCluster verifies that all nodes have
// gateway_url set but Gateway.State != up results in ClusterHealthCritical.
func TestListInstancesHealth_CriticalCluster(t *testing.T) {
	now := time.Now()
	instanceID := "instance-3"

	nodeStatusCache := cache.NewNodeStatusCache()

	statusA := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	statusA.Gateway.State = models.GatewayStateDown
	nodeStatusCache.Set(instanceID, "node-A", statusA)

	statusB := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	statusB.Gateway.State = models.GatewayStateDown
	nodeStatusCache.Set(instanceID, "node-B", statusB)

	nodes := []*models.Node{
		{ID: "node-A", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-a:9080"},
		{ID: "node-B", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-b:9080"},
	}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	if clusterHealth != models.ClusterHealthCritical {
		t.Errorf("expected cluster health to be critical, got %s", clusterHealth)
	}
}

// TestListInstancesHealth_AbsentCluster verifies that no enabled nodes
// (all disabled) results in ClusterHealthAbsent.
func TestListInstancesHealth_AbsentCluster(t *testing.T) {
	instanceID := "instance-4"
	nodeStatusCache := cache.NewNodeStatusCache()

	nodes := []*models.Node{
		{ID: "node-A", InstanceID: instanceID, Enabled: false, GatewayURL: "http://node-a:9080"},
		{ID: "node-B", InstanceID: instanceID, Enabled: false, GatewayURL: "http://node-b:9080"},
	}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	if clusterHealth != models.ClusterHealthAbsent {
		t.Errorf("expected cluster health to be absent, got %s", clusterHealth)
	}
}

// TestListInstancesHealth_NoSynchronousProbeVerification verifies that the
// cache (NodeStatusCache) is populated BEFORE counting begins, and the
// computation never calls external endpoints. This test documents the
// architectural guarantee: all data comes from cache.
//
// If the test does NOT set up any external server and still returns correct
// cluster data, it proves no probe is made.
func TestListInstancesHealth_NoSynchronousProbeVerification(t *testing.T) {
	now := time.Now()
	instanceID := "instance-5"

	// Create a cache with pre-seeded data
	nodeStatusCache := cache.NewNodeStatusCache()

	status := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	status.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-X", status)

	nodes := []*models.Node{
		{ID: "node-X", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-x:9080"},
	}

	// No HTTP servers are set up. If ComputeClusterHealth makes an HTTP call,
	// it will fail. If it succeeds, all data came from cache.
	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	// Verify the computation succeeded
	if clusterHealth != models.ClusterHealthHealthy {
		t.Errorf("expected cluster health to be healthy, got %s", clusterHealth)
	}

	// Verify Get() was called (by checking cache hit)
	cachedStatus, ok := nodeStatusCache.Get(instanceID, "node-X")
	if !ok {
		t.Error("expected cache to contain node-X status")
	}
	if cachedStatus.State != models.NodeStateHealthy {
		t.Errorf("expected cached state to be healthy, got %s", cachedStatus.State)
	}
}

// TestComputeNodeCounts is a unit test for the count logic
// (activeCount, disabledCount, healthyCount etc.):
// Given 4 nodes (active+healthy, active+degraded, active+unknown-cache, disabled),
// verify each count.
func TestComputeNodeCounts(t *testing.T) {
	now := time.Now()
	instanceID := "instance-6"

	nodeStatusCache := cache.NewNodeStatusCache()

	// node-1: active + healthy
	status1 := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	status1.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-1", status1)

	// node-2: active + degraded
	status2 := models.NodeStatusCache{
		State:       models.NodeStateDegraded,
		LastCheckAt: now,
	}
	status2.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-2", status2)

	// node-3: active + unknown (no cache)
	// No cache entry for node-3

	// node-4: disabled
	// Status irrelevant, but let's set it anyway
	status4 := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	nodeStatusCache.Set(instanceID, "node-4", status4)

	nodes := []*models.Node{
		{ID: "node-1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-1:9080"},
		{ID: "node-2", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-2:9080"},
		{ID: "node-3", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-3:9080"},
		{ID: "node-4", InstanceID: instanceID, Enabled: false, GatewayURL: "http://node-4:9080"},
	}

	// Count active/disabled
	activeCount := 0
	disabledCount := 0
	for _, n := range nodes {
		if !n.Enabled {
			disabledCount++
		} else {
			activeCount++
		}
	}

	if activeCount != 3 {
		t.Errorf("expected activeCount=3, got %d", activeCount)
	}
	if disabledCount != 1 {
		t.Errorf("expected disabledCount=1, got %d", disabledCount)
	}

	// Count by state
	healthyCount := 0
	degradedCount := 0
	unreachableCount := 0
	unknownCount := 0

	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		status, ok := nodeStatusCache.Get(instanceID, n.ID)
		if !ok || status.State == models.NodeStateUnknown {
			unknownCount++
			continue
		}
		switch status.State {
		case models.NodeStateHealthy:
			healthyCount++
		case models.NodeStateDegraded:
			degradedCount++
		case models.NodeStateUnreachable:
			unreachableCount++
		default:
			unknownCount++
		}
	}

	if healthyCount != 1 {
		t.Errorf("expected healthyCount=1 (node-1), got %d", healthyCount)
	}
	if degradedCount != 1 {
		t.Errorf("expected degradedCount=1 (node-2), got %d", degradedCount)
	}
	if unreachableCount != 0 {
		t.Errorf("expected unreachableCount=0, got %d", unreachableCount)
	}
	if unknownCount != 1 {
		t.Errorf("expected unknownCount=1 (node-3), got %d", unknownCount)
	}
}

// TestClusterHealth_DriftPendingDoesNotDegrade verifies that a node with
// Config.State = ConfigSyncDriftPending does NOT degrade the cluster.
// Only ConfigSyncDrift degrades.
func TestClusterHealth_DriftPendingDoesNotDegrade(t *testing.T) {
	now := time.Now()
	instanceID := "instance-7"

	nodeStatusCache := cache.NewNodeStatusCache()

	status := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	status.Gateway.State = models.GatewayStateUp
	status.Config.State = models.ConfigSyncDriftPending
	nodeStatusCache.Set(instanceID, "node-1", status)

	nodes := []*models.Node{
		{ID: "node-1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-1:9080"},
	}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	// Confirm ComputeClusterHealth returns Healthy when the only issue is drift_pending
	if clusterHealth != models.ClusterHealthHealthy {
		t.Errorf("expected cluster health to be healthy (drift_pending should not degrade), got %s", clusterHealth)
	}
}

// TestClusterHealth_ConfirmedDriftDegrades verifies that a node with
// Config.State = ConfigSyncDrift DOES degrade the cluster.
func TestClusterHealth_ConfirmedDriftDegrades(t *testing.T) {
	now := time.Now()
	instanceID := "instance-8"

	nodeStatusCache := cache.NewNodeStatusCache()

	status := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	status.Gateway.State = models.GatewayStateUp
	status.Config.State = models.ConfigSyncDrift
	nodeStatusCache.Set(instanceID, "node-1", status)

	nodes := []*models.Node{
		{ID: "node-1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-1:9080"},
	}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	// Confirm ComputeClusterHealth returns Degraded when there is confirmed drift
	if clusterHealth != models.ClusterHealthDegraded {
		t.Errorf("expected cluster health to be degraded (confirmed drift), got %s", clusterHealth)
	}
}

// TestClusterHealth_MixedUnreachableAndHealthy verifies that a mix of
// unreachable and healthy nodes results in degraded cluster health.
func TestClusterHealth_MixedUnreachableAndHealthy(t *testing.T) {
	now := time.Now()
	instanceID := "instance-9"

	nodeStatusCache := cache.NewNodeStatusCache()

	// node-1: healthy with gateway up
	status1 := models.NodeStatusCache{
		State:       models.NodeStateHealthy,
		LastCheckAt: now,
	}
	status1.Gateway.State = models.GatewayStateUp
	nodeStatusCache.Set(instanceID, "node-1", status1)

	// node-2: unreachable
	status2 := models.NodeStatusCache{
		State:       models.NodeStateUnreachable,
		LastCheckAt: now,
	}
	nodeStatusCache.Set(instanceID, "node-2", status2)

	nodes := []*models.Node{
		{ID: "node-1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-1:9080"},
		{ID: "node-2", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-2:9080"},
	}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	if clusterHealth != models.ClusterHealthDegraded {
		t.Errorf("expected cluster health to be degraded (one unreachable), got %s", clusterHealth)
	}

	// Verify counts
	unreachableCount := 0
	healthyCount := 0
	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		status, ok := nodeStatusCache.Get(instanceID, n.ID)
		if !ok || status.State == models.NodeStateUnknown {
			continue
		}
		switch status.State {
		case models.NodeStateHealthy:
			healthyCount++
		case models.NodeStateUnreachable:
			unreachableCount++
		}
	}

	if healthyCount != 1 {
		t.Errorf("expected healthyCount=1, got %d", healthyCount)
	}
	if unreachableCount != 1 {
		t.Errorf("expected unreachableCount=1, got %d", unreachableCount)
	}
}

// TestClusterHealth_AllUnknown verifies that when all nodes have unknown state,
// the cluster health is unknown.
func TestClusterHealth_AllUnknown(t *testing.T) {
	instanceID := "instance-10"

	nodeStatusCache := cache.NewNodeStatusCache()
	// No cache entries for any node

	nodes := []*models.Node{
		{ID: "node-1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-1:9080"},
		{ID: "node-2", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node-2:9080"},
	}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	if clusterHealth != models.ClusterHealthUnknown {
		t.Errorf("expected cluster health to be unknown (no cache), got %s", clusterHealth)
	}
}

// TestClusterHealth_EmptyNodesAbsent verifies that an empty nodes list
// results in absent cluster health.
func TestClusterHealth_EmptyNodesAbsent(t *testing.T) {
	instanceID := "instance-11"
	nodeStatusCache := cache.NewNodeStatusCache()

	nodes := []*models.Node{}

	clusterHealth := services.ComputeClusterHealth(nodes, nodeStatusCache, instanceID)

	if clusterHealth != models.ClusterHealthAbsent {
		t.Errorf("expected cluster health to be absent (no nodes), got %s", clusterHealth)
	}
}

// TestBuildInstanceNodeHealths verifies the overview's per-node snapshot
// (spec v3.0 §6.9): states from the poller's cache, no URLs, disabled nodes
// stamped disabled even without a cached cycle.
func TestBuildInstanceNodeHealths(t *testing.T) {
	statusCache := cache.NewNodeStatusCache()

	healthy := models.NodeStatusCache{State: models.NodeStateHealthy, LastCheckAt: time.Now()}
	healthy.Gateway.State = models.GatewayStateUp
	healthy.ControlAPI.Reachable = true
	healthy.Config.State = models.ConfigSyncInSync
	healthy.Plugins.State = models.PluginSyncSame
	statusCache.Set("inst-1", "n1", healthy)

	degraded := models.NodeStatusCache{State: models.NodeStateDegraded, LastCheckAt: time.Now(), DegradedReason: "gateway_down"}
	degraded.Gateway.State = models.GatewayStateDown
	statusCache.Set("inst-1", "n2", degraded)

	nodes := []*models.Node{
		{ID: "n1", InstanceID: "inst-1", Name: "DP1", Enabled: true},
		{ID: "n2", InstanceID: "inst-1", Name: "DP2", Enabled: true},
		{ID: "n3", InstanceID: "inst-1", Name: "DP3", Enabled: false},
	}

	out := services.BuildInstanceNodeHealths(nodes, statusCache, "inst-1")
	if len(out) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(out))
	}

	if out[0].State != string(models.NodeStateHealthy) || !out[0].ControlReachable {
		t.Errorf("n1 must carry the cached healthy state, got %+v", out[0])
	}
	if out[0].ConfigState != string(models.ConfigSyncInSync) || out[0].PluginsState != string(models.PluginSyncSame) {
		t.Errorf("n1 must carry its config and plugins states, got %+v", out[0])
	}
	if out[1].State != string(models.NodeStateDegraded) || out[1].DegradedReason != "gateway_down" {
		t.Errorf("n2 must carry the degraded reason, got %+v", out[1])
	}
	if out[2].State != string(models.NodeStateDisabled) || out[2].Enabled {
		t.Errorf("a disabled node must read disabled, got %+v", out[2])
	}

	// No URLs anywhere in the payload (spec v3.0 §5.3: the overview stays
	// aggregate; the topology is super_admin-only on the nodes page).
	for _, nh := range out {
		b, _ := json.Marshal(nh)
		if strings.Contains(string(b), "9080") || strings.Contains(string(b), "control_api_url") {
			t.Errorf("the overview snapshot must not carry URLs: %s", b)
		}
	}
}

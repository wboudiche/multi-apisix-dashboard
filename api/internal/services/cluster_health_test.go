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
	"testing"
	"time"

	cacheLib "github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

func TestComputeClusterHealth(t *testing.T) {
	now := time.Now()
	instanceID := "test-instance"

	cases := []struct {
		name     string
		nodes    []*models.Node
		setup    func(*cacheLib.NodeStatusCache)
		expected models.ClusterHealth
	}{
		{
			name:     "absent_no_nodes",
			nodes:    []*models.Node{},
			setup:    func(cache *cacheLib.NodeStatusCache) {},
			expected: models.ClusterHealthAbsent,
		},
		{
			name: "absent_all_disabled",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: false},
			},
			setup:    func(cache *cacheLib.NodeStatusCache) {},
			expected: models.ClusterHealthAbsent,
		},
		{
			name: "unknown_all_nodes_no_cache",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
			},
			setup:    func(cache *cacheLib.NodeStatusCache) {},
			expected: models.ClusterHealthUnknown,
		},
		{
			name: "unknown_all_nodes_unknown_state",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateUnknown,
					LastCheckAt: now,
				}
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthUnknown,
		},
		{
			name: "healthy_with_gateway_up",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status.Gateway.State = models.GatewayStateUp
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthHealthy,
		},
		{
			name: "healthy_without_gateway_url",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: ""},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthHealthy,
		},
		{
			name: "critical_with_gateway_url_not_up",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status.Gateway.State = models.GatewayStateDown
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthCritical,
		},
		{
			name: "critical_gateway_tls_error",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "https://node1:9443"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status.Gateway.State = models.GatewayStateTLSError
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthCritical,
		},
		{
			name: "critical_without_gateway_url_state_degraded",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: ""},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateDegraded,
					LastCheckAt: now,
				}
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthCritical,
		},
		{
			name: "degraded_node_state",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
				{ID: "node2", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node2:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status1 := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status1.Gateway.State = models.GatewayStateUp
				cache.Set(instanceID, "node1", status1)

				status2 := models.NodeStatusCache{
					State:       models.NodeStateDegraded,
					LastCheckAt: now,
				}
				status2.Gateway.State = models.GatewayStateUp
				cache.Set(instanceID, "node2", status2)
			},
			expected: models.ClusterHealthDegraded,
		},
		{
			name: "degraded_unreachable",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
				{ID: "node2", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node2:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status1 := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status1.Gateway.State = models.GatewayStateUp
				cache.Set(instanceID, "node1", status1)

				status2 := models.NodeStatusCache{
					State:       models.NodeStateUnreachable,
					LastCheckAt: now,
				}
				status2.Gateway.State = models.GatewayStateUp
				cache.Set(instanceID, "node2", status2)
			},
			expected: models.ClusterHealthDegraded,
		},
		{
			name: "degraded_confirmed_drift",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status.Gateway.State = models.GatewayStateUp
				status.Config.State = models.ConfigSyncDrift
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthDegraded,
		},
		{
			name: "not_degraded_drift_pending",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status.Gateway.State = models.GatewayStateUp
				status.Config.State = models.ConfigSyncDriftPending
				cache.Set(instanceID, "node1", status)
			},
			expected: models.ClusterHealthHealthy,
		},
		{
			name: "disabled_excluded_from_count",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
				{ID: "node2", InstanceID: instanceID, Enabled: false, GatewayURL: "http://node2:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				status1 := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status1.Gateway.State = models.GatewayStateUp
				cache.Set(instanceID, "node1", status1)

				// Disabled node's cache entry should be ignored
				status2 := models.NodeStatusCache{
					State:       models.NodeStateDegraded,
					LastCheckAt: now,
				}
				status2.Gateway.State = models.GatewayStateDown
				cache.Set(instanceID, "node2", status2)
			},
			expected: models.ClusterHealthHealthy,
		},
		{
			name: "mixed_some_unknown",
			nodes: []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
				{ID: "node2", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node2:9080"},
			},
			setup: func(cache *cacheLib.NodeStatusCache) {
				// node1 is healthy with traffic up
				status1 := models.NodeStatusCache{
					State:       models.NodeStateHealthy,
					LastCheckAt: now,
				}
				status1.Gateway.State = models.GatewayStateUp
				cache.Set(instanceID, "node1", status1)
				// node2 has no cache entry (unknown)
			},
			expected: models.ClusterHealthHealthy,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cache := cacheLib.NewNodeStatusCache()
			tc.setup(cache)

			got := ComputeClusterHealth(tc.nodes, cache, instanceID)

			if got != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, got)
			}
		})
	}
}

// TestComputeClusterHealth_HardenedCritical_GatewayURLSet verifies the
// hardened critical definition: a node with gateway_url set must have
// Gateway.State=GatewayStateUp to count as having traffic up, regardless
// of the node's overall State.
func TestComputeClusterHealth_HardenedCritical_GatewayURLSet(t *testing.T) {
	now := time.Now()
	instanceID := "test-instance"

	cases := []struct {
		name         string
		gatewayState models.GatewayState
		nodeState    models.NodeState
		expected     models.ClusterHealth
	}{
		{
			name:         "gateway_down_node_healthy",
			gatewayState: models.GatewayStateDown,
			nodeState:    models.NodeStateHealthy,
			expected:     models.ClusterHealthCritical,
		},
		{
			name:         "gateway_tls_error_node_healthy",
			gatewayState: models.GatewayStateTLSError,
			nodeState:    models.NodeStateHealthy,
			expected:     models.ClusterHealthCritical,
		},
		{
			name:         "gateway_unknown_node_healthy",
			gatewayState: models.GatewayStateUnknown,
			nodeState:    models.NodeStateHealthy,
			expected:     models.ClusterHealthCritical,
		},
		{
			name:         "gateway_not_configured_node_healthy",
			gatewayState: models.GatewayStateNotConfigured,
			nodeState:    models.NodeStateHealthy,
			expected:     models.ClusterHealthCritical,
		},
		{
			name:         "gateway_up_node_healthy",
			gatewayState: models.GatewayStateUp,
			nodeState:    models.NodeStateHealthy,
			expected:     models.ClusterHealthHealthy,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nodes := []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: "http://node1:9080"},
			}

			cache := cacheLib.NewNodeStatusCache()
			status := models.NodeStatusCache{
				State:       tc.nodeState,
				LastCheckAt: now,
			}
			status.Gateway.State = tc.gatewayState
			cache.Set(instanceID, "node1", status)

			got := ComputeClusterHealth(nodes, cache, instanceID)

			if got != tc.expected {
				t.Errorf("gatewayState=%s, nodeState=%s: expected %s, got %s",
					tc.gatewayState, tc.nodeState, tc.expected, got)
			}
		})
	}
}

// TestComputeClusterHealth_HardenedCritical_NoGatewayURL_StateHealthy verifies
// the fallback path: a node without gateway_url falls back to checking the
// overall State. If State=NodeStateHealthy, hasTrafficUp becomes true.
func TestComputeClusterHealth_HardenedCritical_NoGatewayURL_StateHealthy(t *testing.T) {
	now := time.Now()
	instanceID := "test-instance"

	cases := []struct {
		name      string
		nodeState models.NodeState
		expected  models.ClusterHealth
	}{
		{
			name:      "no_gateway_url_state_healthy",
			nodeState: models.NodeStateHealthy,
			expected:  models.ClusterHealthHealthy,
		},
		{
			name:      "no_gateway_url_state_degraded",
			nodeState: models.NodeStateDegraded,
			expected:  models.ClusterHealthCritical,
		},
		{
			name:      "no_gateway_url_state_unreachable",
			nodeState: models.NodeStateUnreachable,
			expected:  models.ClusterHealthCritical,
		},
		{
			name:      "no_gateway_url_state_unknown",
			nodeState: models.NodeStateUnknown,
			expected:  models.ClusterHealthUnknown,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nodes := []*models.Node{
				{ID: "node1", InstanceID: instanceID, Enabled: true, GatewayURL: ""},
			}

			cache := cacheLib.NewNodeStatusCache()
			if tc.nodeState != models.NodeStateUnknown {
				status := models.NodeStatusCache{
					State:       tc.nodeState,
					LastCheckAt: now,
				}
				cache.Set(instanceID, "node1", status)
			}
			// For unknown state, we leave the cache empty

			got := ComputeClusterHealth(nodes, cache, instanceID)

			if got != tc.expected {
				t.Errorf("nodeState=%s: expected %s, got %s", tc.nodeState, tc.expected, got)
			}
		})
	}
}

// TestSummarizeCluster_Reason — cluster_reason names why a cluster is
// critical or degraded, and is empty otherwise (spec v3.1 §3.6).
func TestSummarizeCluster_Reason(t *testing.T) {
	const instanceID = "inst"
	gw := func(id string) *models.Node {
		return &models.Node{ID: id, InstanceID: instanceID, Enabled: true, GatewayURL: "http://" + id + ":9080"}
	}
	set := func(c *cacheLib.NodeStatusCache, id string, state models.NodeState, gateway models.GatewayState, config models.ConfigSyncState) {
		c.Update(instanceID, id, func(s *models.NodeStatusCache) {
			s.State = state
			s.Gateway.State = gateway
			s.Config.State = config
		})
	}

	cases := []struct {
		name       string
		setup      func(*cacheLib.NodeStatusCache)
		wantHealth models.ClusterHealth
		wantReason models.ClusterReason
	}{
		{"healthy", func(c *cacheLib.NodeStatusCache) {
			set(c, "a", models.NodeStateHealthy, models.GatewayStateUp, models.ConfigSyncInSync)
			set(c, "b", models.NodeStateHealthy, models.GatewayStateUp, models.ConfigSyncInSync)
		}, models.ClusterHealthHealthy, ""},
		{"no traffic", func(c *cacheLib.NodeStatusCache) {
			set(c, "a", models.NodeStateUnreachable, models.GatewayStateDown, models.ConfigSyncNA)
			set(c, "b", models.NodeStateDegraded, models.GatewayStateDown, models.ConfigSyncInSync)
		}, models.ClusterHealthCritical, models.ClusterReasonNoTraffic},
		{"node down wins over drift", func(c *cacheLib.NodeStatusCache) {
			set(c, "a", models.NodeStateHealthy, models.GatewayStateUp, models.ConfigSyncDrift)
			set(c, "b", models.NodeStateUnreachable, models.GatewayStateDown, models.ConfigSyncNA)
		}, models.ClusterHealthDegraded, models.ClusterReasonNodeDown},
		{"drift only", func(c *cacheLib.NodeStatusCache) {
			set(c, "a", models.NodeStateHealthy, models.GatewayStateUp, models.ConfigSyncDrift)
			set(c, "b", models.NodeStateHealthy, models.GatewayStateUp, models.ConfigSyncInSync)
		}, models.ClusterHealthDegraded, models.ClusterReasonDrift},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := cacheLib.NewNodeStatusCache()
			tc.setup(c)
			got := SummarizeCluster([]*models.Node{gw("a"), gw("b")}, c, instanceID)
			if got.ClusterHealth != tc.wantHealth || got.ClusterReason != tc.wantReason {
				t.Errorf("got %s/%q, want %s/%q", got.ClusterHealth, got.ClusterReason, tc.wantHealth, tc.wantReason)
			}
			if got.NodesActiveCount != 2 {
				t.Errorf("active count: got %d, want 2", got.NodesActiveCount)
			}
		})
	}
}

// TestSummarizeCluster_StaleNodesAreUnknown — spec v3.0 §3.2: when the
// poller stops, the last states age out to unknown and the cluster reads
// unknown, not the healthy it last saw.
func TestSummarizeCluster_StaleNodesAreUnknown(t *testing.T) {
	const instanceID = "inst"
	c := cacheLib.NewNodeStatusCache()
	c.SetStaleAfter(90 * time.Second)
	nodes := []*models.Node{
		{ID: "a", InstanceID: instanceID, Enabled: true, GatewayURL: "http://a:9080"},
		{ID: "b", InstanceID: instanceID, Enabled: true, GatewayURL: "http://b:9080"},
	}
	for _, n := range nodes {
		c.Set(instanceID, n.ID, models.NodeStatusCache{
			State:       models.NodeStateHealthy,
			LastCheckAt: time.Now().Add(-10 * time.Minute),
			Gateway: struct {
				State      models.GatewayState `json:"state"`
				HTTPStatus int                 `json:"http_status,omitempty"`
				LatencyMs  int64               `json:"latency_ms"`
			}{State: models.GatewayStateUp},
		})
	}
	got := SummarizeCluster(nodes, c, instanceID)
	if got.ClusterHealth != models.ClusterHealthUnknown || got.NodesUnknown != 2 || got.NodesHealthy != 0 {
		t.Errorf("stale nodes must read unknown: %+v", got)
	}
}

// TestNodeStatusOf: whether a node is disabled is read from its record, which
// the poller's cache follows one cycle behind.
func TestNodeStatusOf(t *testing.T) {
	seen := func(state models.NodeState) *models.NodeStatusCache {
		return &models.NodeStatusCache{State: state, DegradedReason: models.DegradedReasonGatewayDown}
	}
	for _, tc := range []struct {
		name    string
		enabled bool
		cached  *models.NodeStatusCache
		want    models.NodeState
		found   bool
	}{
		{"enabled, seen", true, seen(models.NodeStateDegraded), models.NodeStateDegraded, true},
		{"enabled, never seen", true, nil, "", false},
		{"just disabled", false, seen(models.NodeStateDegraded), models.NodeStateDisabled, true},
		{"declared disabled", false, nil, models.NodeStateDisabled, true},
		{"just enabled again", true, seen(models.NodeStateDisabled), models.NodeStateUnknown, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			statusCache := cacheLib.NewNodeStatusCache()
			if tc.cached != nil {
				statusCache.Set("inst", "n1", *tc.cached)
			}

			status, found := NodeStatusOf(&models.Node{ID: "n1", Enabled: tc.enabled}, statusCache, "inst")

			if found != tc.found || status.State != tc.want {
				t.Errorf("got %q (found %v), want %q (found %v)", status.State, found, tc.want, tc.found)
			}
			if status.State == models.NodeStateDisabled && status.DegradedReason != "" {
				t.Errorf("a disabled node gives no reason for being degraded, got %q", status.DegradedReason)
			}
		})
	}
}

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
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// ComputeClusterHealth determines the overall health of a node cluster
// following the hardened critical definition from spec §3.4
func ComputeClusterHealth(nodes []*models.Node, statusCache *cache.NodeStatusCache, instanceID string) models.ClusterHealth {
	// Filter to enabled nodes only
	enabledNodes := make([]*models.Node, 0)
	for _, n := range nodes {
		if n.Enabled {
			enabledNodes = append(enabledNodes, n)
		}
	}

	if len(enabledNodes) == 0 {
		return models.ClusterHealthAbsent
	}

	// Count states
	unknownCount := 0
	hasTrafficUp := false
	degradedOrUnreachable := 0
	confirmedDrift := 0

	for _, node := range enabledNodes {
		status, ok := statusCache.Get(instanceID, node.ID)
		if !ok || status.State == models.NodeStateUnknown {
			unknownCount++
			continue
		}

		// Check traffic channel (hardened critical definition)
		if status.Gateway.State == models.GatewayStateUp {
			hasTrafficUp = true
		} else if node.GatewayURL == "" && status.State == models.NodeStateHealthy {
			// Node without gateway_url: falls back to overall state
			hasTrafficUp = true
		}

		// Count degraded/unreachable
		if status.State == models.NodeStateDegraded || status.State == models.NodeStateUnreachable {
			degradedOrUnreachable++
		}

		// Count confirmed drift (not drift_pending)
		if status.Config.State == models.ConfigSyncDrift {
			confirmedDrift++
		}
	}

	// Apply decision tree from spec §3.4
	if unknownCount == len(enabledNodes) {
		return models.ClusterHealthUnknown
	}

	if !hasTrafficUp {
		return models.ClusterHealthCritical
	}

	if degradedOrUnreachable > 0 || confirmedDrift > 0 {
		return models.ClusterHealthDegraded
	}

	return models.ClusterHealthHealthy
}

// NodeStatusOf is a node's status as its readers show it, false when there is
// none yet. Whether a node is disabled is for its record to say: the cache only
// learns it at the poller's next cycle, and until then a node just disabled
// still read as it was last seen, and one just enabled again as disabled.
func NodeStatusOf(n *models.Node, statusCache *cache.NodeStatusCache, instanceID string) (models.NodeStatusCache, bool) {
	status, ok := statusCache.Get(instanceID, n.ID)
	if !n.Enabled {
		status.State = models.NodeStateDisabled
		status.DegradedReason = ""
		status.LastError = ""
		status.ControlAPI.Reachable = false
		return status, true
	}
	if status.State == models.NodeStateDisabled {
		status.State = models.NodeStateUnknown
	}
	return status, ok
}

// BuildInstanceNodeHealths assembles the overview's read-only per-node
// snapshot (spec v3.0 §6.9): each node with its current state from the
// poller's cache. It carries states only — no URLs and no actions, since the
// overview is visible to every role while the topology stays super_admin-only
// (§5.3). A node no cycle has reached yet reads as disabled when it is
// disabled, and unknown otherwise.
func BuildInstanceNodeHealths(nodes []*models.Node, statusCache *cache.NodeStatusCache, instanceID string) []models.InstanceNodeHealth {
	out := make([]models.InstanceNodeHealth, 0, len(nodes))
	for _, n := range nodes {
		nh := models.InstanceNodeHealth{
			ID:         n.ID,
			Name:       n.Name,
			Enabled:    n.Enabled,
			State:      string(models.NodeStateUnknown),
			DisabledAt: n.DisabledAt,
		}
		if status, ok := NodeStatusOf(n, statusCache, instanceID); ok {
			nh.State = string(status.State)
			nh.DegradedReason = status.DegradedReason
			nh.GatewayState = string(status.Gateway.State)
			nh.ControlReachable = status.ControlAPI.Reachable
			nh.ConfigState = string(status.Config.State)
			nh.PluginsState = string(status.Plugins.State)
			nh.DisabledReminder = status.DisabledReminder
		}
		out = append(out, nh)
	}
	return out
}

// AddAdminAPIs adds to the nodes of a standard cluster, as
// BuildInstanceNodeHealths gives them, their Admin APIs: for the super admin
// alone, as they are addresses.
func AddAdminAPIs(healths []models.InstanceNodeHealth, nodes []*models.Node, statusCache *cache.NodeStatusCache, instanceID string) {
	for i, n := range nodes {
		healths[i].AdminAPIURL = n.AdminAPIURL
		if n.AdminAPIURL == "" {
			healths[i].AdminAPIState = models.AdminAPIStateNotConfigured
		} else if status, ok := NodeStatusOf(n, statusCache, instanceID); ok {
			healths[i].AdminAPIState = status.AdminAPIState
		}
	}
}

// SummarizeCluster counts an instance's nodes by state and computes the
// cluster state with its reason. Every reader of the cluster line (instance
// list, overview, GET /instances/:id/cluster) goes through it, so they agree.
func SummarizeCluster(nodes []*models.Node, statusCache *cache.NodeStatusCache, instanceID string) models.ClusterSummary {
	var s models.ClusterSummary
	for _, n := range nodes {
		if !n.Enabled {
			s.NodeDisabledCount++
			continue
		}
		s.NodesActiveCount++
		status, ok := statusCache.Get(instanceID, n.ID)
		if !ok {
			s.NodesUnknown++
			continue
		}
		switch status.State {
		case models.NodeStateHealthy:
			s.NodesHealthy++
		case models.NodeStateDegraded:
			s.NodesDegraded++
		case models.NodeStateUnreachable:
			s.NodesUnreachable++
		default:
			s.NodesUnknown++
		}
	}

	s.ClusterHealth = ComputeClusterHealth(nodes, statusCache, instanceID)
	switch s.ClusterHealth {
	case models.ClusterHealthCritical:
		s.ClusterReason = models.ClusterReasonNoTraffic
	case models.ClusterHealthDegraded:
		// ComputeClusterHealth degrades on a node down or a confirmed drift;
		// a node down is the one to name when both hold.
		if s.NodesDegraded+s.NodesUnreachable > 0 {
			s.ClusterReason = models.ClusterReasonNodeDown
		} else {
			s.ClusterReason = models.ClusterReasonDrift
		}
	}
	return s
}

// BuildClusterNodes is BuildInstanceNodeHealths with the per-type
// configuration states and the time of the last check: what the cluster view
// shows each role on the instance. Like it, it carries no address and no
// last_error.
func BuildClusterNodes(nodes []*models.Node, statusCache *cache.NodeStatusCache, instanceID string) []models.ClusterNode {
	base := BuildInstanceNodeHealths(nodes, statusCache, instanceID)
	out := make([]models.ClusterNode, len(nodes))
	for i, n := range nodes {
		out[i] = models.ClusterNode{InstanceNodeHealth: base[i], HasGateway: n.GatewayURL != ""}
		status, ok := statusCache.Get(instanceID, n.ID)
		if !ok {
			continue
		}
		out[i].RoutesState = string(status.Config.RoutesState)
		out[i].ServicesState = string(status.Config.ServicesState)
		out[i].UpstreamsState = string(status.Config.UpstreamsState)
		out[i].DriftTypes = status.Config.DriftTypes
		if !status.LastCheckAt.IsZero() {
			lastCheck := status.LastCheckAt
			out[i].LastCheckAt = &lastCheck
		}
	}
	return out
}

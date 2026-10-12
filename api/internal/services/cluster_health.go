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
		if n.Status != "disabled" {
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

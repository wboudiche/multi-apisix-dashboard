/**
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import { apiClient } from './client';
import type { InstanceNodeHealth } from './instances';
import type { ClusterHealth, ConfigSyncState } from './nodes';

export type ClusterReason = 'no_traffic' | 'node_down' | 'drift' | 'dns_failed' | 'dns_empty';

/**
 * One node as every role on an instance sees it: states only, never an
 * address nor last_error (GET /instances/:id/cluster).
 */
export type ClusterNode = InstanceNodeHealth & {
  /** The node has a traffic address, so a route test can target it. */
  has_gateway: boolean;
  routes_state?: ConfigSyncState;
  services_state?: ConfigSyncState;
  upstreams_state?: ConfigSyncState;
  drift_types?: string[];
  last_check_at?: string;
};

export type InstanceCluster = {
  instance_id: string;
  type: string;
  /** The instance has a traffic address, for a cluster its load balancer's. */
  has_gateway: boolean;
  cluster_health: ClusterHealth;
  cluster_reason?: ClusterReason;
  nodes_active_count: number;
  node_disabled_count: number;
  nodes_healthy: number;
  nodes_degraded: number;
  nodes_unreachable: number;
  nodes_unknown: number;
  /** How many more nodes DNS found than an instance may have. */
  nodes_left_out?: number;
  nodes: ClusterNode[];
};

/** There is something to show of a cluster: nodes, or that DNS gave none. */
export const hasCluster = (cluster: InstanceCluster): boolean =>
  cluster.nodes.length > 0 || cluster.cluster_health !== 'absent';

export const clusterApi = {
  /**
   * The cluster state and node states of one instance, for any role on it.
   * The backend holds the instance in the path to the X-Instance-ID header,
   * which apiClient fills with the current instance.
   */
  get: async (instanceId: string): Promise<InstanceCluster> => {
    const response = await apiClient.get<InstanceCluster>(
      `/api/v1/instances/${encodeURIComponent(instanceId)}/cluster`
    );
    return { ...response.data, nodes: response.data.nodes ?? [] };
  },
};

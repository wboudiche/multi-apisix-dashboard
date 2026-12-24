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

import axios from 'axios';

import { parseRecordList } from '@/utils/list-shape';

import { apiClient } from './client';
import type { NodeDns } from './instances';

export type NodeState = 'unknown' | 'healthy' | 'degraded' | 'unreachable' | 'disabled';
export type ConfigSyncState = 'unknown' | 'in_sync' | 'drift_pending' | 'drift' | 'too_large' | 'na';
export type GatewayState = 'up' | 'down' | 'tls_error' | 'not_configured' | 'unknown';
export type PluginSyncState = 'same' | 'different' | 'na' | 'unknown';
export type ClusterHealth = 'absent' | 'unknown' | 'critical' | 'degraded' | 'healthy';
/** How the Admin API of a server of a standard cluster is. */
export type AdminApiState =
  | 'up'
  | 'down'
  | 'key_refused'
  | 'not_verified'
  | 'different'
  | 'not_configured';
export type ConfigResourceType = 'routes' | 'services' | 'upstreams';
/**
 * The ids that differ, and how many in all. The first `held` are resources the
 * reference still holds; the others are left over on the node, deleted at the
 * reference. Absent from an older backend.
 */
export type ConfigDiff = { ids: string[]; total: number; held?: number };

export type Node = {
  id: string;
  instance_id: string;
  name: string;
  description: string;
  control_api_url: string;
  gateway_url: string;
  /** Where this server of a standard cluster can be configured, if anywhere. */
  admin_api_url?: string;
  enabled: boolean;
  disabled_at: string | null;
  created_at: string | null;
  updated_at: string | null;
};

export type NodeStatusCache = {
  state: NodeState;
  degraded_reason?: string;
  /** Absent for a node never checked: one declared disabled. */
  last_check_at?: string;
  last_error?: string;
  control_api: {
    reachable: boolean;
    latency_ms: number;
  };
  gateway: {
    state: GatewayState;
    http_status?: number;
    latency_ms: number;
  };
  config: {
    state: ConfigSyncState;
    routes_state: ConfigSyncState;
    services_state: ConfigSyncState;
    upstreams_state: ConfigSyncState;
    drift_types?: string[];
    drift_cycles: number;
    max_index_routes: number;
    max_index_services: number;
    max_index_upstreams: number;
    behind?: boolean;
    ahead?: boolean;
    /**
     * Per type, the ids the node holds otherwise than the reference: the
     * first (at most 20, those the reference still holds first) and how many
     * in all. Absent for a type that does not differ.
     */
    diff?: Partial<Record<ConfigResourceType, ConfigDiff>>;
  };
  plugins: {
    state: PluginSyncState;
    schema_fingerprint?: string;
  };
  /** Absent until it is first checked. */
  admin_api_state?: AdminApiState;
  disabled_reminder: boolean;
};

export type NodeWithStatus = Node & {
  status?: NodeStatusCache;
};

export type CreateNodeRequest = {
  name: string;
  description?: string;
  control_api_url: string;
  gateway_url?: string;
  admin_api_url?: string;
  /**
   * The key of that Admin API, which is this server's alone. Never answered;
   * empty on an update, the one stored is kept, unless the address changes: it is
   * then refused.
   */
  admin_key?: string;
  enabled?: boolean;
};

/** A node just saved, and why its connection test failed when it did. */
export type SavedNode = Node & { connection_warning?: string };

/** What a connection test found: a node that does not answer is a 200 too. */
export type NodeTestResult = {
  reachable: boolean;
  status_code?: number;
  duration_ms: number;
  error?: string;
};

/** What a DNS name gives, before an instance is saved with it. */
export type ResolvedNodes = {
  nodes: { address: string; reachable: boolean; error?: string }[];
  /** How many more addresses it has than an instance may have nodes. */
  left_out: number;
  /** Why it gives none: a ClusterReason, empty when it does. */
  problem: string;
  /** The problem in the resolver's words. */
  detail: string;
};

export type NodeConflict = {
  code?: string;
  error?: string;
  conflicting_node?: string;
  conflicting_instance?: string;
};

/** Machine-readable codes the backend puts on its 409 responses. */
export const NODE_CONFLICT = {
  duplicateName: 'duplicate_node_name',
  duplicateURL: 'duplicate_node_url',
  nodeNotFound: 'node_not_found',
  limitReached: 'node_limit_reached',
  nodeDisabled: 'node_disabled',
  adminApiInUse: 'admin_api_in_use',
  differentConfiguration: 'different_configuration',
  fromDNS: 'nodes_from_dns',
} as const;

/**
 * Extracts the backend's structured conflict payload from a rejected request,
 * or null when the failure was something else.
 */
export const getNodeConflict = (error: unknown): NodeConflict | null => {
  if (!axios.isAxiosError(error) || error.response?.status !== 409) {
    return null;
  }
  return (error.response.data as NodeConflict) ?? null;
};

// The nodes of an instance, and one of them. Each id is one segment of the
// path, as in clusterApi.get: the router hands a page's $id over decoded, and
// a slash in it would send the call to another endpoint of the API.
const nodesUrl = (instanceId: string) =>
  `/api/v1/instances/${encodeURIComponent(instanceId)}/nodes`;
const nodeUrl = (instanceId: string, nodeId: string) =>
  `${nodesUrl(instanceId)}/${encodeURIComponent(nodeId)}`;

export const nodeApi = {
  // List all nodes for an instance
  list: async (instanceId: string): Promise<NodeWithStatus[]> => {
    const response = await apiClient.get<NodeWithStatus[]>(nodesUrl(instanceId));
    return parseRecordList<NodeWithStatus>(response.data);
  },

  // Get a specific node
  get: async (instanceId: string, nodeId: string): Promise<NodeWithStatus> => {
    const response = await apiClient.get<NodeWithStatus>(nodeUrl(instanceId, nodeId));
    return response.data;
  },

  // Create a new node
  create: async (instanceId: string, data: CreateNodeRequest): Promise<SavedNode> => {
    const response = await apiClient.post<{ node: Node; connection_warning?: string }>(
      nodesUrl(instanceId),
      data
    );
    const { node, connection_warning } = response.data;
    return { ...node, connection_warning };
  },

  // Update a node
  update: async (
    instanceId: string,
    nodeId: string,
    data: Partial<CreateNodeRequest>
  ): Promise<SavedNode> => {
    const response = await apiClient.put<SavedNode>(nodeUrl(instanceId, nodeId), data);
    return response.data;
  },

  // Delete a node
  delete: async (instanceId: string, nodeId: string): Promise<void> => {
    await apiClient.delete(nodeUrl(instanceId, nodeId));
  },

  // Try the name the nodes of an instance are to be found from
  resolve: async (data: NodeDns): Promise<ResolvedNodes> => {
    const response = await apiClient.post<ResolvedNodes>('/api/v1/nodes/resolve', data);
    return response.data;
  },

  // Test connection to a node
  test: async (instanceId: string, nodeId: string): Promise<NodeTestResult> => {
    const response = await apiClient.post<NodeTestResult>(`${nodeUrl(instanceId, nodeId)}/test`);
    return response.data;
  },
};

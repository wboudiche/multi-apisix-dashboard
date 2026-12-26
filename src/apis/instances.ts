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
import type { AdminApiState, ClusterHealth } from './nodes';

export type Instance = {
  id: string;
  name: string;
  description: string;
  admin_api_url: string;
  admin_key: string;
  gateway_url: string;
  /**
   * Where this gateway serves APISIX's Control API, or empty. Optional and
   * usually empty: APISIX binds it to loopback by default, so exposing it is
   * deliberate. Upstream health is read from it (#281).
   */
  control_api_url: string;
  is_active: boolean;
  // null for a record the backend has no date for: it stopped serving Go's
  // zero time as though it were one (#321). recordDate reads both.
  created_at: string | null;
  updated_at: string | null;
  /**
   * Set by create/update when the instance was saved but its Admin API did not
   * answer. Never present on a listed instance.
   */
  connection_warning?: string;
  /**
   * Deployment type: standard (single gateway or traditional) or decoupled
   * (Control Plane + Data Plane nodes). Default 'standard' for backward
   * compatibility.
   */
  type: 'standard' | 'decoupled';
  /**
   * Where the nodes come from: none for a gateway on its own, static for a
   * cluster whose nodes are entered by hand, dns for one whose nodes are found
   * by DNS. Absent from an older backend.
   */
  node_source?: NodeSource;
} & InstancePlace &
  Partial<NodeDns>;

/**
 * Where an instance belongs (grouping spec §2). It has a group for each mode,
 * and the screens show the one of the mode chosen in the settings: the other is
 * kept for when it is chosen again. Absent or empty when it has none.
 */
export type InstancePlace = {
  department_id?: string;
  region_id?: string;
  /** Free text, shown with the regions only. */
  city?: string;
};

export type NodeSource = 'none' | 'static' | 'dns';

/** How nodes are found by DNS: the super admin's to read. */
export type NodeDns = {
  /** The name and port, `host:port`, whose addresses are the Control APIs. */
  node_dns: string;
  node_dns_scheme: 'http' | 'https';
  /** The port each node serves traffic on; 0 or absent when it is not given. */
  node_dns_gateway_port: number;
};

/** The nodes of an instance are found by DNS, so they are not to be edited. */
export const nodesFromDNS = (instance?: { node_source?: NodeSource }): boolean =>
  instance?.node_source === 'dns';

/** What kind of deployment an instance is. */
export type Deployment = 'standard' | 'standardCluster' | 'decoupled';

/** Undefined for an answer without a type, from an older backend. */
export const deploymentOf = (instance: {
  type?: 'standard' | 'decoupled';
  node_source?: NodeSource;
}): Deployment | undefined => {
  switch (instance.type) {
    case 'decoupled':
      return 'decoupled';
    case 'standard':
      return (instance.node_source ?? 'none') === 'none' ? 'standard' : 'standardCluster';
    default:
      return undefined;
  }
};

/** What is sent to make an instance one, with the nodes of a cluster found by DNS or not. */
export const deploymentFields = (
  deployment: Deployment,
  byDNS = false
): Required<Pick<CreateInstanceRequest, 'type' | 'node_source'>> => ({
  type: deployment === 'decoupled' ? 'decoupled' : 'standard',
  node_source: deployment === 'standard' ? 'none' : byDNS ? 'dns' : 'static',
});

/**
 * What still references an instance, reported by the backend when a delete is
 * held back. Gateway counts are only meaningful when `reachable` is true.
 */
export type InstanceDependencies = {
  routes: number;
  services: number;
  upstreams: number;
  consumers: number;
  stream_routes: number;
  user_assignments: number;
  ownership_records: number;
  /** The nodes entered by hand, deleted with the instance. */
  nodes: number;
  reachable: boolean;
  /** Why the gateway could not be counted; present only when reachable is false. */
  error?: string;
};

/** Machine-readable codes the backend puts on its 409 responses. */
export const INSTANCE_CONFLICT = {
  duplicateName: 'duplicate_instance_name',
  duplicateAdminAPIURL: 'duplicate_admin_api_url',
  hasDependencies: 'instance_has_dependencies',
  hasNodes: 'instance_has_nodes',
  adminApiInUse: 'admin_api_in_use',
  adminApiNotANode: 'admin_api_not_a_node',
} as const;

export type InstanceConflict = {
  code?: string;
  error?: string;
  conflicting_instance?: string;
  dependencies?: InstanceDependencies;
};

/**
 * Extracts the backend's structured conflict payload from a rejected request,
 * or null when the failure was something else.
 */
export const getInstanceConflict = (error: unknown): InstanceConflict | null => {
  if (!axios.isAxiosError(error) || error.response?.status !== 409) {
    return null;
  }
  return (error.response.data as InstanceConflict) ?? null;
};

export type InstanceHealth = {
  instance_id: string;
  name: string;
  // Deployment type: standard (single/traditional gateway) or decoupled
  // (Control Plane + Data Plane nodes). The overview renders it as a friendly
  // label in the instance-type column. Absent from an older backend.
  type?: 'standard' | 'decoupled';
  // As an instance's. Absent from an older backend.
  node_source?: NodeSource;
  // Unknown: the refresh did not get to this gateway - it ran out of the
  // budget for the round - so nothing is known about it. Not the same as
  // reached and unwell (#330).
  status: 'Connected' | 'Disconnected' | 'Unknown';
  last_check: string;
  // Why it is not Connected: 'unreachable', 'not_read' or 'unreadable'. A
  // string rather than that union, so a newer backend's code is not a type
  // lie; `healthReason` turns it into words (#340).
  code?: string;
  // The probe's own error, sent to a super_admin only.
  error?: string;
  // Cluster health fields for decoupled instances (Phase 2)
  nodes_active_count?: number;
  node_disabled_count?: number;
  nodes_healthy?: number;
  nodes_degraded?: number;
  nodes_unreachable?: number;
  nodes_unknown?: number;
  cluster_health?: ClusterHealth;
  // How many more nodes DNS found than an instance may have.
  nodes_left_out?: number;
  // Why the cluster is critical or degraded: one of ClusterReason.
  // A string, so a newer backend's code is not a type lie; clusterReasonLabel
  // turns it into words.
  cluster_reason?: string;
  // Per-node states for the overview's expandable CP row (spec v3.0 §6.9):
  // read-only, states only — no URLs, no actions.
  nodes?: InstanceNodeHealth[];
};

export type InstanceNodeHealth = {
  id: string;
  name: string;
  enabled: boolean;
  state: string;
  degraded_reason?: string;
  gateway_state?: string;
  control_reachable: boolean;
  config_state?: string;
  plugins_state?: string;
  disabled_at: string | null;
  disabled_reminder: boolean;
  // The Admin API of a server of a standard cluster: for the super admin, in
  // the health of the instance list only.
  admin_api_url?: string;
  admin_api_state?: AdminApiState;
};

export type CreateInstanceRequest = {
  name: string;
  description?: string;
  admin_api_url: string;
  admin_key: string;
  gateway_url?: string;
  control_api_url?: string;
  is_active?: boolean;
  type?: 'standard' | 'decoupled';
  node_source?: NodeSource;
} & InstancePlace &
  Partial<NodeDns>;

/** On an update, `drop_static_nodes` confirms that the nodes are to go. */
export type UpdateInstanceRequest = Partial<CreateInstanceRequest> & {
  drop_static_nodes?: boolean;
};

/** A role a team member holds: per team, since #394. */
export type TeamRole = 'developer' | 'viewer';

export type UserInstanceRole = {
  user_id: string;
  instance_id: string;
  /** Every team of the assignment (#301). Absent from a backend before it. */
  team_ids?: string[];
  /** The first of them, as the answer named it when an assignment held one. */
  team_id: string;
  /**
   * The role in each team. Absent from a backend before it, and from an
   * instance admin: every team then has `role`.
   */
  team_roles?: Record<string, TeamRole>;
  /**
   * The teams among `team_ids` that still exist, by name: in the access list
   * the account reads of itself, where it is the only place a developer or a
   * viewer learns what their teams are called (#301).
   */
  teams?: { id: string; name: string; role?: TeamRole }[];
  /** instance_admin, or the strongest team role. */
  role: 'instance_admin' | 'developer' | 'viewer';
};

/**
 * The teams of an assignment as the backend answered it: the list, or the one
 * team of an answer from before the list.
 */
export const teamsOf = (a: UserInstanceRole): string[] =>
  a.team_ids ?? (a.team_id ? [a.team_id] : []);

/** The role in one team of an assignment, as the backend's `RoleIn` reads it. */
export const roleInTeam = (a: UserInstanceRole, teamId: string): TeamRole | undefined => {
  if (!teamsOf(a).includes(teamId)) return undefined;
  const role = a.team_roles?.[teamId];
  if (role === 'developer' || role === 'viewer') return role;
  return a.role === 'developer' || a.role === 'viewer' ? a.role : undefined;
};

export type SetUserRoleRequest = {
  role: string;
  /** Every team of the assignment (#301). */
  team_ids: string[];
  /** The role in each team; left out for an instance admin (#394). */
  team_roles?: Record<string, TeamRole>;
};

// One instance's path. Its id is one segment of it, as in nodeApi: the nodes
// page passes the router's $id, which comes decoded, and a slash in it would
// send the call to another endpoint of the API.
const instanceUrl = (id: string) => `/api/v1/instances/${encodeURIComponent(id)}`;

export const instanceApi = {
  // List all instances
  list: async (): Promise<Instance[]> => {
    const response = await apiClient.get<Instance[]>('/api/v1/instances');
    return parseRecordList<Instance>(response.data);
  },

  // Get a specific instance
  get: async (id: string): Promise<Instance> => {
    const response = await apiClient.get<Instance>(instanceUrl(id));
    return response.data;
  },

  // Create a new instance. `force` confirms past a duplicate Admin API URL.
  create: async (data: CreateInstanceRequest, force = false): Promise<Instance> => {
    const response = await apiClient.post<Instance>('/api/v1/instances', data, {
      params: force ? { force: true } : undefined,
    });
    return response.data;
  },

  // Update an instance. `force` confirms past a duplicate Admin API URL.
  update: async (
    id: string,
    data: UpdateInstanceRequest,
    force = false
  ): Promise<Instance> => {
    const response = await apiClient.put<Instance>(instanceUrl(id), data, {
      params: force ? { force: true } : undefined,
    });
    return response.data;
  },

  // What still references an instance — shown before confirming a delete
  dependencies: async (id: string): Promise<InstanceDependencies> => {
    const response = await apiClient.get<InstanceDependencies>(`${instanceUrl(id)}/dependencies`);
    return response.data;
  },

  // Delete an instance. `force` confirms past the dependency check.
  delete: async (id: string, force = false): Promise<void> => {
    await apiClient.delete(instanceUrl(id), {
      params: force ? { force: true } : undefined,
    });
  },

  // Test connection to an instance
  testConnection: async (id: string): Promise<{ status: string }> => {
    const response = await apiClient.get(`${instanceUrl(id)}/test`);
    return response.data;
  },

  // Get health status for all instances
  listHealth: async (): Promise<InstanceHealth[]> => {
    const response = await apiClient.get<InstanceHealth[]>('/api/v1/instances/health');
    return parseRecordList<InstanceHealth>(response.data);
  },

  // Assign a role and teams to a user for an instance
  setUserRole: async (
    userId: string,
    instanceId: string,
    data: SetUserRoleRequest
  ): Promise<UserInstanceRole> => {
    const response = await apiClient.post<UserInstanceRole>(
      `/api/v1/user-access/${userId}/instances/${instanceId}/role`,
      data
    );
    return response.data;
  },

  /**
   * Take a user's access to an instance away entirely.
   *
   * Distinct from assigning a role of none, which the backend has no notion
   * of: a UserInstance record either exists or it does not, and while it does
   * the RBAC middleware reads a role out of it.
   */
  removeUserRole: async (userId: string, instanceId: string): Promise<void> => {
    await apiClient.delete(`/api/v1/user-access/${userId}/instances/${instanceId}/role`);
  },

  // Get user's instances
  getUserInstances: async (userId: string): Promise<UserInstanceRole[]> => {
    const response = await apiClient.get<UserInstanceRole[]>(`/api/v1/user-access/${userId}/instances`);
    return parseRecordList<UserInstanceRole>(response.data);
  },
};

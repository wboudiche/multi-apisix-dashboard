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
import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render as rtlRender, screen } from '@testing-library/react';
import { getDefaultStore } from 'jotai';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { User } from '@/apis/auth';
import { clusterApi, type ClusterNode, type InstanceCluster } from '@/apis/cluster';
import { type Instance, instanceApi, type InstanceHealth } from '@/apis/instances';
import { currentUserAtom } from '@/stores/auth';
import { instancesAtom } from '@/stores/instance';

import { ClusterPanel } from './ClusterPanel';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) => (opts ? `${key}:${JSON.stringify(opts)}` : key),
  }),
}));

vi.mock('@/apis/cluster', async (original) => ({
  ...(await original<typeof import('@/apis/cluster')>()),
  clusterApi: { get: vi.fn() },
}));

const node = (id: string, over: Partial<ClusterNode> = {}): ClusterNode => ({
  id,
  name: `dp-${id}`,
  enabled: true,
  state: 'healthy',
  control_reachable: true,
  disabled_at: null,
  disabled_reminder: false,
  has_gateway: true,
  gateway_state: 'up',
  config_state: 'in_sync',
  plugins_state: 'same',
  ...over,
});

const cluster = (nodes: ClusterNode[], over: Partial<InstanceCluster> = {}): InstanceCluster => ({
  instance_id: 'cp',
  type: 'decoupled',
  has_gateway: true,
  cluster_health: 'degraded',
  cluster_reason: 'node_down',
  nodes_active_count: 3,
  node_disabled_count: 1,
  nodes_healthy: 2,
  nodes_degraded: 1,
  nodes_unreachable: 0,
  nodes_unknown: 0,
  nodes,
  ...over,
});

const render = (data: InstanceCluster, props: { hideWhenEmpty?: boolean } = {}) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['cluster', 'cp'], data);
  // Read again as it is shown: to the same answer.
  vi.mocked(clusterApi.get).mockResolvedValue(data);
  return rtlRender(
    <MantineProvider>
      <QueryClientProvider client={client}>
        <ClusterPanel instanceId="cp" {...props} />
      </QueryClientProvider>
    </MantineProvider>
  );
};

/** The instance as the header lists it. */
const register = (kind: Pick<Instance, 'type' | 'node_source'>) =>
  getDefaultStore().set(instancesAtom, [{ id: 'cp', name: 'gw', ...kind } as Instance]);

describe('ClusterPanel', () => {
  // Its reads wait for an account, as in the app, where it is shown to one only.
  beforeEach(() => {
    getDefaultStore().set(currentUserAtom, { id: 'u1', username: 'admin' } as User);
  });
  afterEach(() => {
    cleanup();
    getDefaultStore().set(currentUserAtom, null);
    getDefaultStore().set(instancesAtom, []);
    vi.restoreAllMocks();
  });

  it('shows the cluster line and one row per node, with no address column', () => {
    render(cluster([node('a'), node('b', { state: 'degraded', degraded_reason: 'gateway_down' }), node('c', { enabled: false, state: 'disabled' })]));

    const line = screen.getByTestId('cluster-summary');
    expect(line.textContent).toContain('nodes.instance.clusterSummary:{"active":2,"total":3,"disabled":1}');
    expect(line.textContent).toContain('nodes.clusterReason.nodeDown');
    expect(screen.getByText('dp-a')).toBeTruthy();
    expect(screen.getByText('dp-c')).toBeTruthy();
    expect(screen.queryByText('nodes.columnControlApi')).toBeNull();
  });

  it('says there is no node', () => {
    register({ type: 'standard', node_source: 'static' });
    render(cluster([], { type: 'standard', cluster_health: 'absent' }));
    expect(screen.getByTestId('cluster-empty')).toBeTruthy();
    expect(screen.queryByTestId('standalone-instance')).toBeNull();
  });

  it('shows a gateway on its own in place of nodes, without its address', async () => {
    const error = 'dial tcp 10.0.0.1:9180: connection refused';
    vi.spyOn(instanceApi, 'listHealth').mockResolvedValue([
      { instance_id: 'cp', status: 'Disconnected', code: 'unreachable', error } as InstanceHealth,
    ]);
    register({ type: 'standard', node_source: 'none' });
    render(cluster([], { type: 'standard', cluster_health: 'absent' }));

    expect(screen.getByText('gw')).toBeTruthy();
    const badge = await screen.findByText('instances.unreachable');
    expect(screen.queryByTestId('cluster-empty')).toBeNull();

    fireEvent.mouseEnter(badge.closest('.mantine-Badge-root')!);
    expect(await screen.findByText('instances.healthReason.unreachable')).toBeTruthy();
    expect(screen.queryByText(error)).toBeNull();
  });

  it.each([true, false])('says why DNS gave no node, hidden when empty: %s', (hideWhenEmpty) => {
    render(
      cluster([], { type: 'standard', cluster_health: 'critical', cluster_reason: 'dns_empty' }),
      { hideWhenEmpty }
    );
    expect(screen.queryByTestId('cluster-empty')).toBeNull();
    expect(screen.getByTestId('cluster-summary').textContent).toContain('nodes.clusterReason.dnsEmpty');
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('says how many nodes are left out, when some are', () => {
    render(cluster([node('a')], { nodes_left_out: 10 }));
    expect(screen.getByText('nodes.leftOut:{"left":10}')).toBeTruthy();

    cleanup();
    render(cluster([node('a')]));
    expect(screen.queryByText(/nodes\.leftOut/)).toBeNull();
  });

  it('shows nothing for an instance with no node when asked to hide it', () => {
    register({ type: 'standard', node_source: 'none' });
    render(cluster([], { cluster_health: 'absent' }), { hideWhenEmpty: true });
    expect(screen.queryByTestId('cluster-empty')).toBeNull();
    expect(screen.queryByTestId('cluster-summary')).toBeNull();
    expect(screen.queryByTestId('standalone-instance')).toBeNull();
  });
});

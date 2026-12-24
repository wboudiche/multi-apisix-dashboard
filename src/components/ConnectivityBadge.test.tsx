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
import { cleanup, render as rtlRender, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { InstanceHealth } from '@/apis/instances';

import { ConnectivityBadge } from './ConnectivityBadge';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) => (opts ? `${key}:${JSON.stringify(opts)}` : key),
  }),
}));

const render = (health: InstanceHealth) =>
  rtlRender(
    <MantineProvider>
      <ConnectivityBadge health={health} loaded failed={false} />
    </MantineProvider>
  );

const cluster = (over: Partial<InstanceHealth>): InstanceHealth => ({
  instance_id: 'c1',
  name: 'c1',
  status: 'Connected',
  last_check: '',
  cluster_health: 'healthy',
  nodes_active_count: 2,
  nodes_healthy: 2,
  ...over,
});

describe('ConnectivityBadge of a cluster', () => {
  afterEach(cleanup);

  it('says the Admin API does not answer, beside healthy nodes', () => {
    // The nodes serve, but nothing can be configured: not all green.
    render(cluster({ status: 'Disconnected', code: 'unreachable' }));
    expect(screen.getByTestId('admin-api-unreachable')).toHaveTextContent('instances.adminApiUnreachable');
    expect(screen.getByText('nodes.clusterHealth.healthy')).toBeInTheDocument();
  });

  it('adds nothing while the Admin API answers', () => {
    render(cluster({}));
    expect(screen.queryByTestId('admin-api-unreachable')).not.toBeInTheDocument();
    expect(screen.getByText('nodes.clusterHealth.healthy')).toBeInTheDocument();
  });

  it('adds nothing for a gateway the refresh did not get to', () => {
    render(cluster({ status: 'Unknown', code: 'not_read' }));
    expect(screen.queryByTestId('admin-api-unreachable')).not.toBeInTheDocument();
  });

  it('counts the healthy nodes of a cluster whose state is not known yet', () => {
    // The backend says unknown only when no enabled node has a known state:
    // none is healthy, and the badge read 2/2 where the overview said 0/2.
    render(cluster({ cluster_health: 'unknown', nodes_active_count: 2, nodes_healthy: 0 }));
    expect(
      screen.getByText('nodes.instance.clusterSummaryNoDisabled:{"active":0,"total":2}')
    ).toBeInTheDocument();
  });

  it('keeps the count and the reminder of a cluster whose nodes are all disabled', () => {
    render(
      cluster({
        cluster_health: 'absent',
        nodes_active_count: 0,
        nodes_healthy: 0,
        node_disabled_count: 2,
        nodes: [
          {
            id: 'gw1',
            name: 'gw1',
            enabled: false,
            state: 'disabled',
            control_reachable: false,
            disabled_at: '2026-12-01T00:00:00Z',
            disabled_reminder: true,
          },
        ],
      })
    );
    expect(screen.getByText('instances.connected')).toBeInTheDocument();
    expect(
      screen.getByText('nodes.instance.clusterSummaryAllDisabled:{"disabled":2}')
    ).toBeInTheDocument();
    expect(screen.getByTestId('instance-disabled-reminder')).toBeInTheDocument();
  });

  it('shows the Admin API alone for a cluster with no node', () => {
    render(
      cluster({
        cluster_health: 'absent',
        nodes_active_count: 0,
        nodes_healthy: 0,
        node_disabled_count: 0,
      })
    );
    expect(screen.getByText('instances.connected')).toBeInTheDocument();
    expect(screen.queryByText(/clusterSummaryAllDisabled/)).toBeNull();
  });
});

describe('ConnectivityBadge of an instance with no node', () => {
  afterEach(cleanup);

  it('does not call unreachable a gateway the refresh did not get to', () => {
    // Its budget ran out before this one was read: nothing is known of it.
    render(cluster({ cluster_health: undefined, status: 'Unknown', code: 'not_read' }));
    expect(screen.queryByText('instances.unreachable')).not.toBeInTheDocument();
    expect(screen.getByText('instances.connectivityUnknown')).toBeInTheDocument();
  });

  it('calls unreachable one that did not answer', () => {
    render(cluster({ cluster_health: undefined, status: 'Disconnected', code: 'unreachable' }));
    expect(screen.getByText('instances.unreachable')).toBeInTheDocument();
  });
});

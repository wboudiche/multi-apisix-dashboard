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
});

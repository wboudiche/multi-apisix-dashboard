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
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { InstanceHealth } from '@/apis/instances';

import { ClusterHealthDot } from './ClusterHealthDot';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) => (opts ? `${key}:${JSON.stringify(opts)}` : key),
  }),
}));

vi.mock('@mantine/core', () => ({
  Tooltip: ({ children, label }: { children: React.ReactNode; label: string }) => (
    <div data-tooltip={label}>{children}</div>
  ),
  ThemeIcon: ({ children, ...props }: { children: React.ReactNode }) => <span {...props}>{children}</span>,
}));

const health = (over: Partial<InstanceHealth>): InstanceHealth => ({
  instance_id: 'cp',
  name: 'CP',
  status: 'Connected',
  last_check: '2026-12-02T12:00:00Z',
  nodes_active_count: 3,
  nodes_healthy: 2,
  ...over,
});

describe('ClusterHealthDot', () => {
  afterEach(cleanup);

  it('shows nothing without nodes or before the first check', () => {
    for (const state of [undefined, 'absent', 'unknown'] as const) {
      const { container } = render(<ClusterHealthDot health={health({ cluster_health: state })} />);
      expect(container).toBeEmptyDOMElement();
      cleanup();
    }
    const { container } = render(<ClusterHealthDot />);
    expect(container).toBeEmptyDOMElement();
  });

  it('says the state and the healthy nodes in words, not by colour alone', () => {
    render(<ClusterHealthDot health={health({ cluster_health: 'healthy' })} />);

    const dot = screen.getByTestId('header-cluster-health');
    expect(dot).toHaveAttribute('data-state', 'healthy');
    expect(dot).toHaveAttribute('role', 'img');
    expect(dot.getAttribute('aria-label')).toBe(
      'header.clusterHealth:{"state":"nodes.clusterHealth.healthy","healthy":2,"total":3}'
    );
  });

  it('gives the reason of a degraded or critical cluster', () => {
    render(<ClusterHealthDot health={health({ cluster_health: 'degraded', cluster_reason: 'node_down' })} />);

    expect(screen.getByTestId('header-cluster-health').getAttribute('aria-label')).toBe(
      'header.clusterHealthWhy:{"state":"nodes.clusterHealth.degraded","healthy":2,"total":3,"reason":"nodes.clusterReason.nodeDown"}'
    );
  });

  it('leaves out a reason this build does not know', () => {
    render(<ClusterHealthDot health={health({ cluster_health: 'critical', cluster_reason: 'from_a_newer_backend' })} />);

    const label = screen.getByTestId('header-cluster-health').getAttribute('aria-label');
    expect(label).toContain('header.clusterHealth:');
    expect(label).toContain('nodes.clusterHealth.critical');
  });
});

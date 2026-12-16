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
import { cleanup, fireEvent, render as rtlRender, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { NodeWithStatus } from '@/apis/nodes';

import { NodeDrawer, TypeSync } from './-NodeDrawer';

const render = (ui: React.ReactElement) => rtlRender(<MantineProvider>{ui}</MantineProvider>);

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) => (opts ? `${key}:${JSON.stringify(opts)}` : key),
  }),
}));

const navigate = vi.fn();
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }));
vi.mock('@/hooks/usePermission', () => ({ usePermission: () => ({ isSuperAdmin: true }) }));

vi.mock('@/components/ConfigSyncBadge', () => ({
  ConfigSyncBadge: ({ state }: { state: string }) => <span>{state}</span>,
}));

describe('TypeSync', () => {
  afterEach(cleanup);

  it('names the resources that differ, with how many more', () => {
    render(
      <TypeSync state="drift" maxIndex={120} diff={{ ids: ['r7', 'r9'], total: 5 }} />
    );

    const diff = screen.getByTestId('node-config-diff');
    expect(diff.textContent).toContain('nodes.drawer.differing:{"total":5}');
    expect(screen.getByText('r7')).toBeTruthy();
    expect(screen.getByText('r9')).toBeTruthy();
    expect(diff.textContent).toContain('nodes.drawer.differingMore:{"count":3}');
    expect(screen.getByText('nodes.drawer.maxRevision:{"index":120}')).toBeTruthy();
  });

  it('lists nothing for a type in sync', () => {
    render(<TypeSync state="in_sync" maxIndex={120} />);

    expect(screen.queryByTestId('node-config-diff')).toBeNull();
  });

  it('shows no "more" when every differing id is listed', () => {
    render(<TypeSync state="drift_pending" maxIndex={3} diff={{ ids: ['u3'], total: 1 }} />);

    expect(screen.getByTestId('node-config-diff').textContent).not.toContain('differingMore');
  });
});

describe('NodeDrawer, Test propagation', () => {
  afterEach(() => {
    cleanup();
    navigate.mockReset();
  });

  const inDrift = (routes: { ids: string[]; total: number; held?: number }) =>
    ({
      id: 'dp1',
      instance_id: 'c1',
      name: 'dp1',
      description: '',
      control_api_url: 'http://dp1:9090',
      gateway_url: '',
      enabled: true,
      disabled_at: null,
      created_at: null,
      updated_at: null,
      status: {
        state: 'healthy',
        control_api: { reachable: true, latency_ms: 1 },
        gateway: { state: 'not_configured', latency_ms: 0 },
        config: {
          state: 'drift',
          routes_state: 'drift',
          services_state: 'in_sync',
          upstreams_state: 'in_sync',
          drift_cycles: 2,
          max_index_routes: 9,
          max_index_services: 0,
          max_index_upstreams: 0,
          diff: { routes },
        },
        plugins: { state: 'same' },
        disabled_reminder: false,
      },
    }) as NodeWithStatus;

  const press = (routes: Parameters<typeof inDrift>[0]) => {
    render(<NodeDrawer node={inDrift(routes)} onClose={() => {}} />);
    fireEvent.click(screen.getByTestId('node-test-propagation'));
  };

  it('opens the differing route the control plane still holds', () => {
    press({ ids: ['r1', 'r9'], total: 2, held: 1 });
    expect(navigate).toHaveBeenCalledWith({ to: '/routes/detail/$id', params: { id: 'r1' } });
  });

  it('opens the route list for a route deleted at the control plane', () => {
    // Left on the node, it has no page to open.
    press({ ids: ['r9'], total: 1, held: 0 });
    expect(navigate).toHaveBeenCalledWith({ to: '/routes' });
  });
});

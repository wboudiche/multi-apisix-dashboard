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
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { getDefaultStore } from 'jotai';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import type { User } from '@/apis/auth';
import { instanceGroupingApi } from '@/apis/instance-grouping';
import {
  type Instance,
  instanceApi,
  type InstanceHealth,
  type InstanceNodeHealth,
} from '@/apis/instances';
import { currentUserAtom } from '@/stores/auth';
import { instancesAtom } from '@/stores/instance';

import { Route } from './index';

vi.mock('react-i18next', async (original) => {
  const t = (key: string, data?: { name?: string }) => (data?.name ? `${key} ${data.name}` : key);
  return {
    ...(await original<typeof import('react-i18next')>()),
    useTranslation: () => ({ t }),
  };
});
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('@/hooks/usePermission', () => ({ usePermission: () => ({ isSuperAdmin: true }) }));
// The links to the nodes page and to the settings need a router, which this
// list does not.
vi.mock('@/components/Btn', () => ({ RouteActionIconBtn: () => null, RouteAnchor: () => null }));

const instance = (id: string, more: Partial<Instance> = {}) =>
  ({
    id,
    name: id,
    type: 'standard',
    admin_api_url: `http://${id}:9180`,
    is_active: true,
    ...more,
  }) as Instance;
const cluster = (id: string) => instance(id, { node_source: 'static' });
const node = (name: string) =>
  ({ id: name, name, enabled: true, state: 'healthy' }) as InstanceNodeHealth;
const healthOf = (id: string, ...nodes: string[]) =>
  ({ instance_id: id, status: 'Connected', nodes: nodes.map(node) }) as unknown as InstanceHealth;

const show = () => {
  const Page = Route.options.component!;
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MantineProvider env="test">
        <Page />
      </MantineProvider>
    </QueryClientProvider>
  );
};
const arrow = (name: string) => screen.findByRole('button', { name: `instances.nodesOf ${name}` });

// Its reads wait for an account, as in the app, where it is shown to one only.
// The header, not shown here, writes the list it reads into instancesAtom,
// which the health of the rows is read for (useInstancesHealth).
beforeEach(() => {
  const list = [cluster('prod'), cluster('staging'), instance('alone')];
  getDefaultStore().set(currentUserAtom, { id: 'u1', username: 'admin' } as User);
  getDefaultStore().set(instancesAtom, list);
  vi.spyOn(instanceApi, 'list').mockResolvedValue(list);
  vi.spyOn(instanceGroupingApi, 'get').mockResolvedValue({
    mode: 'department',
    departments: [],
    regions: [],
    revision: 0,
  });
  vi.spyOn(instanceApi, 'listHealth').mockResolvedValue([
    healthOf('prod', 'gw1b', 'gw1'),
    healthOf('staging', 'st1'),
    healthOf('alone'),
  ]);
});
afterEach(() => {
  cleanup();
  getDefaultStore().set(currentUserAtom, null);
  getDefaultStore().set(instancesAtom, []);
  vi.restoreAllMocks();
});

it('keeps the clusters closed until one is opened, and closes it again', async () => {
  show();
  const prod = await arrow('prod');
  expect(prod).toHaveAttribute('aria-expanded', 'false');
  expect(screen.queryByTestId('cluster-server')).toBeNull();

  fireEvent.click(prod);
  expect(prod).toHaveAttribute('aria-expanded', 'true');
  const servers = screen.getAllByTestId('cluster-server');
  expect(servers).toHaveLength(2);
  // In the frame of their cluster.
  for (const row of servers) expect(row.closest('tbody')).toBe(prod.closest('tbody'));
  expect(prod.closest('tbody')).toHaveClass('cluster-frame');
  // Only that one.
  expect(await arrow('staging')).toHaveAttribute('aria-expanded', 'false');
  expect(screen.queryByText('st1')).toBeNull();

  fireEvent.click(prod);
  expect(screen.queryByTestId('cluster-server')).toBeNull();
});

it('has nothing to open on an instance of its own', async () => {
  show();
  await arrow('prod');
  expect(screen.queryByRole('button', { name: 'instances.nodesOf alone' })).toBeNull();
});

it('reads the groups again as often as the instances, which may be in a new one', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    show();
    await arrow('prod');
    const lists = vi.mocked(instanceApi.list).mock.calls.length;
    const groups = vi.mocked(instanceGroupingApi.get).mock.calls.length;

    await act(() => vi.advanceTimersByTimeAsync(30_000));
    expect(vi.mocked(instanceApi.list).mock.calls.length).toBeGreaterThan(lists);
    expect(vi.mocked(instanceGroupingApi.get).mock.calls.length).toBeGreaterThan(groups);
  } finally {
    vi.useRealTimers();
  }
});

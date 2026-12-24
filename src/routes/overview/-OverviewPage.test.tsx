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
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { getDefaultStore } from 'jotai';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { User } from '@/apis/auth';
import { clusterApi, type InstanceCluster } from '@/apis/cluster';
import { overviewApi, type OverviewData } from '@/apis/overview';
import { currentUserAtom } from '@/stores/auth';
import { currentInstanceIdAtom } from '@/stores/instance';

import { Route } from './index';

vi.mock('react-i18next', async (original) => {
  const t = (key: string) => key;
  return {
    ...(await original<typeof import('react-i18next')>()),
    useTranslation: () => ({ t }),
  };
});
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
// The card is for those who do not see every instance.
vi.mock('@/hooks/usePermission', () => ({ usePermission: () => ({ isSuperAdmin: false }) }));

const overview: OverviewData = {
  total_instances: 1,
  active_instances: 1,
  global_stats: { routes: 0, services: 0, upstreams: 0 },
  all_instances: [],
};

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

const readCluster = vi.spyOn(clusterApi, 'get');

beforeEach(() => {
  getDefaultStore().set(currentUserAtom, { id: 'u1', username: 'dev' } as User);
  getDefaultStore().set(currentInstanceIdAtom, 'prod');
  vi.spyOn(overviewApi, 'get').mockResolvedValue(overview);
});
afterEach(() => {
  cleanup();
  getDefaultStore().set(currentUserAtom, null);
  getDefaultStore().set(currentInstanceIdAtom, '');
  readCluster.mockReset();
});

describe('the Cluster card', () => {
  it('is there while its cluster is read', async () => {
    readCluster.mockReturnValue(new Promise(() => {}));
    show();
    const card = await screen.findByTestId('overview-cluster-card');
    expect(card.querySelector('.mantine-Loader-root')).not.toBeNull();
  });

  it('says that its cluster could not be read', async () => {
    readCluster.mockRejectedValue(new Error('down'));
    show();
    const card = await screen.findByTestId('overview-cluster-card');
    expect(await within(card).findByText('nodes.cluster.loadFailed')).toBeInTheDocument();
  });

  it('is not there for an instance with no node', async () => {
    let answer: (cluster: InstanceCluster) => void = () => {};
    readCluster.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    show();
    await screen.findByTestId('overview-cluster-card');
    answer({ instance_id: 'prod', cluster_health: 'absent', nodes: [] } as unknown as InstanceCluster);
    await waitFor(() => expect(screen.queryByTestId('overview-cluster-card')).toBeNull());
  });
});

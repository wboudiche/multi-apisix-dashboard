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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { createStore, Provider } from 'jotai';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { User } from '@/apis/auth';
import { clusterApi, type InstanceCluster } from '@/apis/cluster';
import { currentUserAtom } from '@/stores/auth';

import { useClusterQuery } from './useClusterQuery';

vi.mock('@/apis/cluster', async (original) => ({
  ...(await original<typeof import('@/apis/cluster')>()),
  clusterApi: { get: vi.fn() },
}));

const admin: User = { id: 'u-1', username: 'admin', email: '', role: 'super_admin', created_at: null };

const render = (who: User | null, instanceId: string) => {
  const store = createStore();
  store.set(currentUserAtom, who);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <Provider store={store}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </Provider>
  );
  const mount = () => renderHook(() => useClusterQuery(instanceId), { wrapper });
  return { store, mount, ...mount() };
};

// Long enough for a query that was going to start to have started.
const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

afterEach(() => {
  cleanup();
  vi.mocked(clusterApi.get).mockReset();
  localStorage.clear();
});

describe('useClusterQuery', () => {
  it('reads the cluster for the account signed in', async () => {
    vi.mocked(clusterApi.get).mockResolvedValue({ instance_id: 'prod' } as InstanceCluster);
    const { result } = render(admin, 'prod');
    await waitFor(() => expect(result.current.data?.instance_id).toBe('prod'));
  });

  it('asks for nothing with no account or no instance', async () => {
    vi.mocked(clusterApi.get).mockResolvedValue({ instance_id: 'prod' } as InstanceCluster);
    render(null, 'prod');
    render(admin, '');
    await settle();
    expect(clusterApi.get).not.toHaveBeenCalled();
  });

  it('asks for nothing once the account has signed out', async () => {
    // Its key does not change at sign-out, but the page rendered once more
    // mounts it again, and a mount reads it again: that read went out with no
    // token, and its 401 reloaded the tab.
    vi.mocked(clusterApi.get).mockResolvedValue({ instance_id: 'prod' } as InstanceCluster);
    const { store, mount } = render(admin, 'prod');
    await waitFor(() => expect(clusterApi.get).toHaveBeenCalledTimes(1));

    act(() => store.set(currentUserAtom, null));
    mount();
    await settle();
    expect(clusterApi.get).toHaveBeenCalledTimes(1);
  });
});

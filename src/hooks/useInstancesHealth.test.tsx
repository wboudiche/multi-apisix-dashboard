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
import { type Instance, instanceApi, type InstanceHealth } from '@/apis/instances';
import { currentUserAtom } from '@/stores/auth';
import { instancesAtom } from '@/stores/instance';

import { useInstancesHealth } from './useInstancesHealth';

vi.mock('@/apis/instances', async (original) => ({
  ...(await original<typeof import('@/apis/instances')>()),
  instanceApi: { listHealth: vi.fn() },
}));

const user = (id: string): User => ({ id, username: id, email: '', role: 'super_admin', created_at: null });
const instance = (id: string) => ({ id, name: id }) as Instance;
const health = (id: string): InstanceHealth => ({
  instance_id: id,
  name: id,
  status: 'Connected',
  last_check: '2026-12-01T00:00:00Z',
});

const render = (who: User | null, instances: Instance[]) => {
  const store = createStore();
  store.set(currentUserAtom, who);
  store.set(instancesAtom, instances);
  const client = new QueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <Provider store={store}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </Provider>
  );
  return { store, ...renderHook(() => useInstancesHealth(), { wrapper }) };
};

// Long enough for a query that was going to start to have started.
const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

afterEach(() => {
  cleanup();
  vi.mocked(instanceApi.listHealth).mockReset();
  localStorage.clear();
});

describe('useInstancesHealth', () => {
  it('asks for nothing with no account signed in', async () => {
    vi.mocked(instanceApi.listHealth).mockResolvedValue([]);
    render(null, [instance('a')]);
    await settle();
    expect(instanceApi.listHealth).not.toHaveBeenCalled();
  });

  it('asks for nothing once the account has signed out', async () => {
    // Signing out renders the page once more, with a new key: a read made
    // then went out with no token, and its 401 reloaded the tab.
    vi.mocked(instanceApi.listHealth).mockResolvedValue([health('a')]);
    const { store } = render(user('u-1'), [instance('a')]);
    await waitFor(() => expect(instanceApi.listHealth).toHaveBeenCalledTimes(1));

    act(() => store.set(currentUserAtom, null));
    await settle();
    expect(instanceApi.listHealth).toHaveBeenCalledTimes(1);
  });

  it('keeps the last answer when a read fails', async () => {
    // The instances page closed every open cluster on a failed read: it threw
    // the last answer away.
    vi.mocked(instanceApi.listHealth).mockResolvedValueOnce([health('a')]);
    const { result } = render(user('u-1'), [instance('a')]);
    await waitFor(() => expect(result.current.data?.a?.status).toBe('Connected'));

    vi.mocked(instanceApi.listHealth).mockRejectedValueOnce(new Error('timeout'));
    act(() => {
      void result.current.refetch();
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.data?.a?.status).toBe('Connected');
  });

  it('shows the last answer while a new list is read, for the same account only', async () => {
    vi.mocked(instanceApi.listHealth).mockResolvedValueOnce([health('a')]);
    const { result, store } = render(user('u-1'), [instance('a')]);
    await waitFor(() => expect(result.current.data?.a).toBeDefined());

    // An instance added: a new key, whose answer is still to come.
    vi.mocked(instanceApi.listHealth).mockReturnValue(new Promise(() => {}));
    act(() => store.set(instancesAtom, [instance('a'), instance('b')]));
    await waitFor(() => expect(instanceApi.listHealth).toHaveBeenCalledTimes(2));
    expect(result.current.isPending).toBe(false);
    expect(result.current.data?.a).toBeDefined();

    // Another account: nothing of the one before.
    act(() => store.set(currentUserAtom, user('u-2')));
    await waitFor(() => expect(instanceApi.listHealth).toHaveBeenCalledTimes(3));
    expect(result.current.data).toBeUndefined();
  });
});

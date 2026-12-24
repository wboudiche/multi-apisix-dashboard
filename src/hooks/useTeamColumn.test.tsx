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
import { cleanup, renderHook, waitFor } from '@testing-library/react';
import { createStore, Provider } from 'jotai';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { User } from '@/apis/auth';
import { teamApi } from '@/apis/teams';
import { currentUserAtom } from '@/stores/auth';

import { useTeamNames } from './useTeamColumn';

vi.mock('@/apis/teams', async (original) => ({
  ...(await original<typeof import('@/apis/teams')>()),
  teamApi: { list: vi.fn() },
}));

const admin: User = {
  id: 'u-1',
  username: 'admin',
  email: '',
  role: 'super_admin',
  created_at: null,
};

const render = (user: User | null) => {
  const store = createStore();
  store.set(currentUserAtom, user);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <Provider store={store}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </Provider>
  );
  return { store, ...renderHook(() => useTeamNames(), { wrapper }) };
};

afterEach(() => {
  cleanup();
  vi.mocked(teamApi.list).mockReset();
  localStorage.clear();
});

describe('useTeamNames', () => {
  it('reads the team names for the account signed in', async () => {
    vi.mocked(teamApi.list).mockResolvedValue([{ id: 't-1', name: 'Payments', description: '' }]);
    const { result } = render(admin);
    await waitFor(() => expect(result.current.get('t-1')).toBe('Payments'));
  });

  it('asks for nothing once the account has signed out', async () => {
    // The 401 of a list read with no token ends the session, and ending it
    // reloads the tab: signing out from a page with a Team column did that.
    vi.mocked(teamApi.list).mockResolvedValue([]);
    const { store } = render(admin);
    await waitFor(() => expect(teamApi.list).toHaveBeenCalledTimes(1));

    store.set(currentUserAtom, null);
    // Long enough for a query that was going to start to have started.
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(teamApi.list).toHaveBeenCalledTimes(1);
  });
});

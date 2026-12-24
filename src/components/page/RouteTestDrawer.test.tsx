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
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import * as routeTest from '@/apis/route-test';

import { RouteTestDrawer } from './RouteTestDrawer';

vi.mock('react-i18next', async (original) => {
  const t = (key: string) => key;
  return {
    ...(await original<typeof import('react-i18next')>()),
    useTranslation: () => ({ t }),
  };
});
vi.mock('@/hooks/useClusterQuery', () => ({ useClusterQuery: () => ({ data: undefined }) }));
vi.mock('@/components/RouteTestTargetSelector', () => ({ RouteTestTargetSelector: () => null }));

const testRoute = vi.spyOn(routeTest, 'testRoute');

const show = (defaultHost?: string) =>
  render(
    <MantineProvider env="test">
      <RouteTestDrawer
        opened
        onClose={vi.fn()}
        routeId="r1"
        instanceId="i1"
        defaultPath="/api"
        defaultHost={defaultHost}
      />
    </MantineProvider>
  );

const send = () => fireEvent.click(screen.getByRole('button', { name: 'form.routeTest.send' }));
const sentHeaders = () => testRoute.mock.calls[0][0].headers;

beforeEach(() => {
  testRoute.mockReset();
  testRoute.mockResolvedValue({ status: 200, headers: {}, body: '' } as never);
});
afterEach(cleanup);

describe('the Host of a route test', () => {
  it('is the host of the route', async () => {
    show('a.example.com');
    send();
    await waitFor(() => expect(testRoute).toHaveBeenCalledTimes(1));
    expect(sentHeaders()).toMatchObject({ Host: 'a.example.com' });
  });

  // "*.example.com" is a pattern and no host: the backend refused it, and the
  // developer who sent what the drawer had filled in was told that it is not a
  // host of the route.
  it('is asked for when the route answers for a wildcard', async () => {
    show('*.example.com');
    expect(screen.queryByDisplayValue('*.example.com')).toBeNull();

    send();
    expect(await screen.findByText('form.routeTest.hostNeeded')).toBeInTheDocument();
    expect(testRoute).not.toHaveBeenCalled();

    fireEvent.change(screen.getByPlaceholderText('*.example.com'), {
      target: { value: 'eu.example.com' },
    });
    send();
    await waitFor(() => expect(testRoute).toHaveBeenCalledTimes(1));
    expect(sentHeaders()).toMatchObject({ Host: 'eu.example.com' });
  });

  it('is not asked for once its header is removed', async () => {
    show('*.example.com');
    fireEvent.click(screen.getAllByRole('button', { name: 'form.routeTest.removeHeader' })[1]);
    send();
    await waitFor(() => expect(testRoute).toHaveBeenCalledTimes(1));
    expect(sentHeaders()).not.toHaveProperty('Host');
  });
});

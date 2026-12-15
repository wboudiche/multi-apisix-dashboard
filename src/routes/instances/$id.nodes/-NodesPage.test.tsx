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
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { type Instance, instanceApi } from '@/apis/instances';
import { type Node, nodeApi } from '@/apis/nodes';

import { Route } from './index';

vi.mock('react-i18next', async (original) => {
  const t = (key: string) => key;
  return {
    ...(await original<typeof import('react-i18next')>()),
    useTranslation: () => ({ t }),
  };
});
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useParams: () => ({ id: 'c1' }),
}));
vi.mock('@/hooks/usePermission', () => ({ usePermission: () => ({ isSuperAdmin: true }) }));

const listNodes = vi.spyOn(nodeApi, 'list');
const createNode = vi.spyOn(nodeApi, 'create');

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

beforeEach(() => {
  vi.resetAllMocks();
  vi.spyOn(instanceApi, 'get').mockResolvedValue({
    id: 'c1',
    name: 'prod',
    type: 'standard',
    node_source: 'static',
  } as Instance);
});
afterEach(cleanup);

it('does not say there are no nodes when they could not be read', async () => {
  listNodes.mockRejectedValue(new Error('500'));
  show();

  await screen.findByText('nodes.cluster.loadFailed');
  expect(screen.queryByText('nodes.noNodes')).toBeNull();
  cleanup();

  listNodes.mockResolvedValue([]);
  show();
  await screen.findByText('nodes.noNodes');
  expect(screen.queryByText('nodes.cluster.loadFailed')).toBeNull();
});

it('adds a node without the spaces typed around its name and addresses', async () => {
  listNodes.mockResolvedValue([]);
  createNode.mockResolvedValue({ id: 'n1' } as Node);
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'nodes.addNode' }));
  const type = (label: string, value: string) =>
    fireEvent.change(screen.getByRole('textbox', { name: new RegExp(`^${label}\\b`) }), {
      target: { value },
    });
  type('nodes.form.name', '   ');
  type('nodes.form.controlApiUrl', 'http://gw1:9090 ');
  type('nodes.form.adminApiUrl', ' http://gw1:9180');
  type('nodes.form.gatewayUrl', ' ');
  const form = screen.getByRole('textbox', { name: /^nodes\.form\.name\b/ }).closest('form')!;
  fireEvent.submit(form);
  await screen.findByText('form.error.required');
  expect(createNode).not.toHaveBeenCalled();

  type('nodes.form.name', ' gw1 ');
  fireEvent.submit(form);
  await waitFor(() =>
    expect(createNode).toHaveBeenCalledWith(
      'c1',
      expect.objectContaining({
        name: 'gw1',
        control_api_url: 'http://gw1:9090',
        admin_api_url: 'http://gw1:9180',
        gateway_url: '',
      })
    )
  );
});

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
import { getDefaultStore } from 'jotai';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import type { User } from '@/apis/auth';
import { type Instance, instanceApi } from '@/apis/instances';
import { type Node, nodeApi, type NodeWithStatus } from '@/apis/nodes';
import { currentUserAtom } from '@/stores/auth';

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
const updateNode = vi.spyOn(nodeApi, 'update');

// A password has no role to be found by.
const typeKey = (value: string) =>
  fireEvent.change(screen.getByLabelText(/instances\.fieldAdminKey/), { target: { value } });
const submit = () =>
  fireEvent.submit(screen.getByRole('textbox', { name: /^nodes\.form\.name\b/ }).closest('form')!);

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

// Its reads wait for an account, as in the app, where it is shown to one only.
beforeEach(() => {
  getDefaultStore().set(currentUserAtom, { id: 'u1', username: 'admin' } as User);
  vi.resetAllMocks();
  vi.spyOn(instanceApi, 'get').mockResolvedValue({
    id: 'c1',
    name: 'prod',
    type: 'standard',
    node_source: 'static',
  } as Instance);
});
afterEach(() => {
  cleanup();
  getDefaultStore().set(currentUserAtom, null);
});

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
  typeKey('key-1');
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
        admin_key: 'key-1',
        gateway_url: '',
      })
    )
  );
});

it('asks the key of a new node, and keeps the one of a node that has an Admin API', async () => {
  const node = { id: 'n1', name: 'gw1', enabled: true, control_api_url: 'http://gw1:9090' };
  listNodes.mockResolvedValue([{ ...node, admin_api_url: 'http://gw1:9180' } as NodeWithStatus]);
  updateNode.mockResolvedValue(node as Node);
  show();
  await screen.findByText('gw1');

  fireEvent.click(screen.getByRole('button', { name: 'nodes.addNode' }));
  expect(await screen.findByText('nodes.form.adminKeyHint')).toBeInTheDocument();
  expect(screen.getByLabelText(/instances\.fieldAdminKey/)).toBeRequired();
  for (const [label, value] of [
    ['nodes.form.name', 'gw2'],
    ['nodes.form.controlApiUrl', 'http://gw2:9090'],
    ['nodes.form.adminApiUrl', 'http://gw2:9180'],
  ]) {
    fireEvent.change(screen.getByRole('textbox', { name: new RegExp(`^${label}\\b`) }), {
      target: { value },
    });
  }
  submit();
  await screen.findByText('form.error.required');
  expect(createNode).not.toHaveBeenCalled();

  fireEvent.click(screen.getByRole('button', { name: 'nodes.actionEdit', hidden: true }));
  expect(await screen.findByText('instances.fieldAdminKeyHintEdit')).toBeInTheDocument();
  expect(screen.getByLabelText(/instances\.fieldAdminKey/)).not.toBeRequired();
  submit();
  await waitFor(() => expect(updateNode).toHaveBeenCalledWith(
    'c1',
    'n1',
    expect.objectContaining({ admin_api_url: 'http://gw1:9180', admin_key: '' })
  ));

  // The key is that address's: another address needs its own.
  updateNode.mockClear();
  fireEvent.click(await screen.findByRole('button', { name: 'nodes.actionEdit', hidden: true }));
  fireEvent.change(await screen.findByRole('textbox', { name: /^nodes\.form\.adminApiUrl\b/ }), {
    target: { value: 'http://gw9:9180' },
  });
  expect(screen.getByLabelText(/instances\.fieldAdminKey/)).toBeRequired();
  submit();
  await screen.findByText('form.error.required');
  expect(updateNode).not.toHaveBeenCalled();
});

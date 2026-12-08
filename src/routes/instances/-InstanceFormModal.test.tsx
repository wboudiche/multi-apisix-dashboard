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
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { AxiosError, type InternalAxiosRequestConfig } from 'axios';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { type Instance, instanceApi } from '@/apis/instances';
import { type Node, nodeApi } from '@/apis/nodes';

import { InstanceFormModal } from './-InstanceFormModal';

vi.mock('react-i18next', async (original) => {
  const t = (key: string) => key;
  return {
    ...(await original<typeof import('react-i18next')>()),
    useTranslation: () => ({ t }),
  };
});
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));

const cluster = {
  id: 'c1',
  name: 'prod',
  description: '',
  admin_api_url: 'http://gw1:9180',
  gateway_url: '',
  control_api_url: 'http://gw1:9090',
  is_active: true,
  type: 'standard',
  node_source: 'static',
} as Instance;

const conflict = (data: object) => {
  const config = {} as InternalAxiosRequestConfig;
  return new AxiosError('conflict', undefined, config, null, {
    status: 409,
    statusText: '',
    headers: {},
    config,
    data,
  });
};

const onClose = vi.fn();
const onSaved = vi.fn();
const createInstance = vi.spyOn(instanceApi, 'create');
const updateInstance = vi.spyOn(instanceApi, 'update');
const createNode = vi.spyOn(nodeApi, 'create');

const show = (props: Partial<Parameters<typeof InstanceFormModal>[0]> = {}) =>
  render(
    <MantineProvider env="test">
      <InstanceFormModal
        opened
        onClose={onClose}
        onSaved={onSaved}
        clusters={[cluster]}
        {...props}
      />
    </MantineProvider>
  );

const type = (label: string, value: string, within_: HTMLElement = document.body) =>
  fireEvent.change(within(within_).getByRole('textbox', { name: new RegExp(`^${label}`) }), {
    target: { value },
  });

const pick = (label: string, option: string) => {
  fireEvent.click(screen.getByRole('textbox', { name: label }));
  fireEvent.click(screen.getByRole('option', { name: option, hidden: true }));
};

const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

beforeEach(() => {
  vi.resetAllMocks();
  createInstance.mockResolvedValue(cluster);
  updateInstance.mockResolvedValue(cluster);
  createNode.mockResolvedValue({ id: 'n1' } as Node);
});
afterEach(cleanup);

describe('InstanceFormModal', () => {
  it('adds a server to the cluster it is opened for', async () => {
    show({ clusterId: 'c1' });

    // The cluster has its own key and name: they are not asked again.
    expect(screen.queryByLabelText(/instances\.fieldAdminKey/)).toBeNull();
    type('instances.nodeName', ' gw1b ');
    type('nodes.form.controlApiUrl', 'http://gw1b:9090');
    type('nodes.form.adminApiUrl', 'http://gw1b:9180');
    press('nodes.addNode');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(createNode).toHaveBeenCalledWith('c1', {
      name: 'gw1b',
      control_api_url: 'http://gw1b:9090',
      admin_api_url: 'http://gw1b:9180',
      gateway_url: '',
    });
    expect(createInstance).not.toHaveBeenCalled();
    expect(onSaved).toHaveBeenCalledOnce();
  });

  it('asks for what a server needs before sending anything', () => {
    show({ clusterId: 'c1' });

    type('nodes.form.adminApiUrl', 'gw1b:9180');
    press('nodes.addNode');

    expect(screen.getAllByText('form.error.required')).toHaveLength(2);
    expect(screen.getByText('form.error.invalidUrl')).toBeInTheDocument();
    expect(createNode).not.toHaveBeenCalled();
  });

  it('says at its Admin API why a server on another etcd is refused', async () => {
    createNode.mockRejectedValue(conflict({ code: 'different_configuration' }));
    show({ clusterId: 'c1' });

    type('instances.nodeName', 'intruder');
    type('nodes.form.controlApiUrl', 'http://other:9090');
    type('nodes.form.adminApiUrl', 'http://other:9180');
    press('nodes.addNode');

    await screen.findByText('nodes.conflicts.differentConfiguration');
    expect(onClose).not.toHaveBeenCalled();
  });

  const foundCluster = () => {
    show();
    pick('instances.fieldType', 'instances.typeStandardCluster');
    type('instances.fieldName', 'prod');
    type('instances.fieldAdminUrl', 'http://gw1:9180');
    const first = screen.getByRole('group', { name: 'instances.firstNode' });
    type('instances.nodeName', 'gw1', first);
    type('nodes.form.controlApiUrl', 'http://gw1:9090', first);
    press('instances.createInstance');
  };

  it('creates a cluster with its first server', async () => {
    foundCluster();

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(createInstance).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'prod',
        type: 'standard',
        node_source: 'static',
        control_api_url: 'http://gw1:9090',
      }),
      false
    );
    // The cluster's Admin API is that server's.
    expect(createNode).toHaveBeenCalledWith(
      'c1',
      expect.objectContaining({ name: 'gw1', admin_api_url: 'http://gw1:9180' })
    );
  });

  it('does not create the cluster twice when its first server is refused', async () => {
    createNode.mockRejectedValueOnce(
      conflict({ code: 'duplicate_node_url', conflicting_node: 'x' })
    );
    foundCluster();

    await screen.findByText('instances.clusterCreated');
    expect(screen.getByText('nodes.conflicts.duplicateUrl')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    press('nodes.addNode');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(createInstance).toHaveBeenCalledOnce();
    expect(createNode).toHaveBeenCalledTimes(2);
    expect(createNode).toHaveBeenLastCalledWith(
      'c1',
      expect.objectContaining({ admin_api_url: 'http://gw1:9180' })
    );
  });

  it('offers no existing cluster when there is none', () => {
    show({ clusters: [] });
    pick('instances.fieldType', 'instances.typeStandardCluster');

    expect(screen.queryByRole('textbox', { name: 'instances.fieldCluster' })).toBeNull();
    expect(screen.getByRole('group', { name: 'instances.firstNode' })).toBeInTheDocument();
  });

  it('drops the nodes of a cluster only once that is confirmed', async () => {
    updateInstance.mockRejectedValueOnce(conflict({ code: 'instance_has_nodes' }));
    show({ editing: cluster });
    pick('instances.fieldType', 'instances.typeStandard');
    press('form.btn.saveChanges');

    await screen.findByText('instances.dropNodesBody');
    expect(updateInstance.mock.calls[0][1]).not.toHaveProperty('drop_static_nodes');
    press('instances.dropNodesConfirm');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(updateInstance).toHaveBeenLastCalledWith(
      'c1',
      expect.objectContaining({ node_source: 'none', drop_static_nodes: true }),
      // Going on past an address in use was not asked, so not confirmed.
      false
    );
  });

  it('keeps one confirmation when it asks for the other', async () => {
    updateInstance
      .mockRejectedValueOnce(conflict({ code: 'instance_has_nodes' }))
      .mockRejectedValueOnce(
        conflict({ code: 'duplicate_admin_api_url', conflicting_instance: 'other' })
      );
    show({ editing: cluster });
    pick('instances.fieldType', 'instances.typeStandard');
    press('form.btn.saveChanges');
    await screen.findByText('instances.dropNodesBody');
    press('instances.dropNodesConfirm');
    await screen.findByText('instances.duplicateUrlBody');
    press('instances.saveAnyway');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(updateInstance).toHaveBeenLastCalledWith(
      'c1',
      expect.objectContaining({ drop_static_nodes: true }),
      true
    );
  });

  it('refuses an Admin API a server of a cluster already has', async () => {
    createInstance.mockRejectedValue(
      conflict({ code: 'admin_api_in_use', conflicting_instance: 'prod' })
    );
    show();
    type('instances.fieldName', 'copy');
    type('instances.fieldAdminUrl', 'http://gw1:9180');
    press('instances.createInstance');

    await screen.findByText('nodes.conflicts.adminApiInUse');
    expect(onClose).not.toHaveBeenCalled();
  });
});

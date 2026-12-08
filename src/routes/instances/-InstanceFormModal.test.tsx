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
import { type Node, nodeApi, type ResolvedNodes } from '@/apis/nodes';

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
const resolveNodes = vi.spyOn(nodeApi, 'resolve');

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
  fireEvent.change(within(within_).getByRole('textbox', { name: new RegExp(`^${label}\\b`) }), {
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
  it('keeps the password saved for the dashboard out of the admin key', () => {
    show();

    // Read by the browser: with "new-password" it does not fill in the
    // login it saved, here or in the Admin API URL as its user name.
    expect(screen.getByLabelText(/instances\.fieldAdminKey/)).toHaveAttribute(
      'autocomplete',
      'new-password'
    );
  });

  it('adds a server to the cluster it is opened for', async () => {
    show({ clusterId: 'c1' });

    expect(screen.getByRole('heading', { name: /^nodes\.addNodeTo/ })).toBeInTheDocument();
    // It is in that cluster: there is none to choose, nor a type.
    expect(screen.queryByRole('textbox', { name: 'instances.fieldType' })).toBeNull();
    expect(screen.queryByRole('textbox', { name: 'instances.fieldCluster' })).toBeNull();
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

  describe('with nodes found by DNS', () => {
    const name = 'apisix-dp.apisix.svc.cluster.local:9090';

    const byDNS = (deployment: string) => {
      pick('instances.fieldType', deployment);
      pick('instances.fieldNodes', 'instances.nodesByDns');
    };

    it.each([
      ['instances.typeStandardCluster', 'standard'],
      ['instances.typeDecoupled', 'decoupled'],
    ])('creates a cluster of its own: %s', async (deployment, typ) => {
      show();
      byDNS(deployment);
      type('instances.fieldName', 'k8s');
      type('instances.fieldAdminUrl', 'http://admin:9180');
      type('instances.nodeDns', ` ${name} `);
      type('instances.nodeDnsGatewayPort', '9080');
      press('instances.createInstance');

      await waitFor(() => expect(onClose).toHaveBeenCalled());
      expect(createInstance).toHaveBeenCalledWith(
        expect.objectContaining({
          type: typ,
          node_source: 'dns',
          node_dns: name,
          node_dns_scheme: 'http',
          node_dns_gateway_port: 9080,
        }),
        false
      );
      // It has no first server to add.
      expect(createNode).not.toHaveBeenCalled();
    });

    it('asks for a name before it sends anything', () => {
      show();
      byDNS('instances.typeDecoupled');
      press('instances.createInstance');
      expect(screen.getByText('form.error.required')).toBeInTheDocument();

      type('instances.nodeDns', '10.0.0.1:9090');
      press('instances.resolve');
      expect(screen.getByText('instances.nodeDnsInvalid')).toBeInTheDocument();
      expect(createInstance).not.toHaveBeenCalled();
      expect(resolveNodes).not.toHaveBeenCalled();
    });

    it('does not ask a gateway on its own, nor a server for an existing cluster', () => {
      show();
      expect(screen.queryByRole('textbox', { name: 'instances.fieldNodes' })).toBeNull();
      pick('instances.fieldType', 'instances.typeStandardCluster');
      expect(screen.getByRole('textbox', { name: 'instances.fieldNodes' })).toBeInTheDocument();
      pick('instances.fieldCluster', 'prod');
      expect(screen.queryByRole('textbox', { name: 'instances.fieldNodes' })).toBeNull();
    });

    it('sends nothing of DNS for a cluster that is not', async () => {
      show({ editing: { ...cluster, node_source: 'dns', node_dns: name } });
      pick('instances.fieldNodes', 'instances.nodesByHand');
      press('form.btn.saveChanges');

      await waitFor(() => expect(onClose).toHaveBeenCalled());
      expect(updateInstance.mock.calls[0][1]).toMatchObject({ node_source: 'static' });
      expect(updateInstance.mock.calls[0][1]).not.toHaveProperty('node_dns');
    });

    it('keeps what it is when something else is edited', async () => {
      const dns = { node_dns: name, node_dns_scheme: 'https', node_dns_gateway_port: 9080 } as const;
      show({ editing: { ...cluster, node_source: 'dns', ...dns } });
      press('form.btn.saveChanges');

      await waitFor(() => expect(onClose).toHaveBeenCalled());
      expect(updateInstance.mock.calls[0][1]).toMatchObject({ node_source: 'dns', ...dns });
    });

    it.each(['standard', 'decoupled'] as const)(
      'drops the nodes of a %s cluster only once that is confirmed',
      async (typ) => {
        updateInstance.mockRejectedValueOnce(conflict({ code: 'instance_has_nodes' }));
        show({ editing: { ...cluster, type: typ } });
        pick('instances.fieldNodes', 'instances.nodesByDns');
        type('instances.nodeDns', name);
        press('form.btn.saveChanges');

        await screen.findByText('instances.dropNodesDnsBody');
        press('instances.dropNodesConfirm');
        await waitFor(() => expect(onClose).toHaveBeenCalled());
        expect(updateInstance).toHaveBeenLastCalledWith(
          'c1',
          expect.objectContaining({ node_source: 'dns', drop_static_nodes: true }),
          false
        );
      }
    );

    it('does not offer to drop data planes to make their control plane a gateway', async () => {
      updateInstance.mockRejectedValue(conflict({ code: 'instance_has_nodes' }));
      show({ editing: { ...cluster, type: 'decoupled' } });
      pick('instances.fieldType', 'instances.typeStandard');
      press('form.btn.saveChanges');

      await waitFor(() => expect(updateInstance).toHaveBeenCalled());
      expect(screen.queryByText(/dropNodes/)).toBeNull();
    });

    const answer = { nodes: [], left_out: 0, problem: '', detail: '' };
    const up = (address: string) => ({ address, reachable: true });

    const resolve = () => {
      show();
      byDNS('instances.typeDecoupled');
      type('instances.nodeDns', name);
      press('instances.resolve');
    };

    it('shows the addresses of a name and whether each answers', async () => {
      resolveNodes.mockResolvedValue({
        ...answer,
        nodes: [up('10.0.0.1'), { address: '10.0.0.2', reachable: false, error: 'refused' }],
        left_out: 3,
      });
      resolve();

      const found = within(await screen.findByTestId('resolved-nodes'));
      expect(found.getByText('10.0.0.1')).toBeInTheDocument();
      expect(found.getAllByText('instances.resolvedAnswers')).toHaveLength(1);
      expect(found.getAllByText('instances.resolvedSilent')).toHaveLength(1);
      expect(found.getByText('refused')).toBeInTheDocument();
      expect(screen.getByText('nodes.leftOut')).toBeInTheDocument();
      expect(screen.queryByText('instances.resolvedOne')).toBeNull();
      expect(resolveNodes).toHaveBeenCalledWith({
        node_dns: name,
        node_dns_scheme: 'http',
        node_dns_gateway_port: 0,
      });

      // They are those of the name that was tried.
      type('instances.nodeDns', 'other:9090');
      expect(screen.queryByTestId('resolved-nodes')).toBeNull();
    });

    it('warns of a name with one address, which may be a Service that spreads requests', async () => {
      resolveNodes.mockResolvedValue({ ...answer, nodes: [up('10.0.0.1')] });
      resolve();
      await screen.findByText('instances.resolvedOne');
    });

    it('says why a name gives no address', async () => {
      resolveNodes.mockResolvedValue({ ...answer, problem: 'dns_failed', detail: 'no such host' });
      resolve();
      await screen.findByText('nodes.clusterReason.dnsFailed');
      expect(screen.getByText('no such host')).toBeInTheDocument();
    });

    it('drops an answer about a name that was changed meanwhile', async () => {
      let found!: (answer: ResolvedNodes) => void;
      resolveNodes.mockReturnValue(new Promise((resolve) => (found = resolve)));
      resolve();
      type('instances.nodeDns', 'other:9090');
      found({ ...answer, problem: 'dns_failed' });
      await new Promise((r) => setTimeout(r));
      expect(screen.queryByText('nodes.clusterReason.dnsFailed')).toBeNull();
    });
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

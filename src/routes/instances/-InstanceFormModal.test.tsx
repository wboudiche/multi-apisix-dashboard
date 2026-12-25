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

import type { InstanceGrouping } from '@/apis/instance-grouping';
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
// The link to the settings needs a router, which this form does not.
vi.mock('@/components/Btn', () => ({
  RouteAnchor: ({ children, search }: { children: string; search: { tab: string } }) => (
    <a href={`/settings?tab=${search.tab}`}>{children}</a>
  ),
}));

const cluster = {
  id: 'c1',
  name: 'prod',
  description: '',
  admin_api_url: 'http://gw1:9180',
  gateway_url: 'http://lb.example',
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

type Props = Partial<Parameters<typeof InstanceFormModal>[0]>;
const form = (props: Props = {}) => (
  <MantineProvider env="test">
    <InstanceFormModal
      opened
      onClose={onClose}
      onSaved={onSaved}
      {...props}
    />
  </MantineProvider>
);
const show = (props?: Props) => render(form(props));

const type = (label: string, value: string, within_: HTMLElement = document.body) =>
  fireEvent.change(within(within_).getByRole('textbox', { name: new RegExp(`^${label}\\b`) }), {
    target: { value },
  });

// A password has no role to be found by.
const typeKey = (value = 'key') =>
  fireEvent.change(screen.getByLabelText(/instances\.fieldAdminKey/), { target: { value } });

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

  const foundCluster = ({
    name = 'gw1',
    adminApiUrl = 'http://gw1:9180',
    controlApiUrl = 'http://gw1:9090',
    gatewayUrl = 'http://gw1:9080',
  } = {}) => {
    show();
    pick('instances.fieldType', 'instances.typeStandardCluster');
    type('instances.fieldName', 'prod');
    typeKey();
    const first = screen.getByRole('group', { name: 'instances.firstNode' });
    type('instances.nodeName', name, first);
    type('instances.fieldAdminUrl', adminApiUrl, first);
    type('nodes.form.controlApiUrl', controlApiUrl, first);
    type('nodes.form.gatewayUrl', gatewayUrl, first);
    press('instances.createInstance');
  };

  it('says what each address is for in the mode chosen', () => {
    show();
    const hint = (label: string) =>
      screen
        .getByRole('textbox', { name: new RegExp(`^${label}\\b`) })
        .getAttribute('aria-describedby');
    const described = (label: string, text: string) =>
      expect(document.getElementById(hint(label)!.split(' ')[0])).toHaveTextContent(text);

    described('instances.fieldGatewayUrl', 'instances.gatewayUrlHint.standard');
    described('instances.fieldControlUrl', 'instances.controlUrlHint.standard');

    // A control plane serves no traffic: its Control API is not asked.
    pick('instances.fieldType', 'instances.typeDecoupled');
    described('instances.fieldClusterGatewayUrl', 'instances.gatewayUrlHint.decoupled');
    described('instances.fieldAdminUrl', 'instances.fieldAdminUrlHintDecoupled');
    expect(screen.queryByRole('textbox', { name: /^instances\.fieldControlUrl\b/ })).toBeNull();

    // Its Control API is its first server's, asked with that server.
    pick('instances.fieldType', 'instances.typeStandardCluster');
    described('instances.fieldClusterGatewayUrl', 'instances.gatewayUrlHint.standardCluster');
    expect(screen.queryByRole('textbox', { name: 'instances.fieldControlUrl' })).toBeNull();
    const first = screen.getByRole('group', { name: 'instances.firstNode' });
    expect(first).toHaveTextContent('instances.firstNodeControlUrlHint');
    expect(first).toHaveTextContent('instances.firstNodeGatewayUrlHint');

    // Found by DNS, it has no first server: the cluster's own is asked.
    pick('instances.fieldNodes', 'instances.nodesByDns');
    described('instances.fieldControlUrl', 'instances.controlUrlHint.standardCluster');
  });

  it('gives as example the DNS name of the nodes of the mode chosen', () => {
    show();
    const example = () =>
      screen.getByRole('textbox', { name: /^instances\.nodeDns\b/ }).getAttribute('placeholder');

    pick('instances.fieldType', 'instances.typeDecoupled');
    pick('instances.fieldNodes', 'instances.nodesByDns');
    expect(example()).toMatch(/^apisix-dp-nodes\./);

    pick('instances.fieldType', 'instances.typeStandardCluster');
    expect(example()).toMatch(/^apisix-cluster-nodes\./);
  });

  it('requires no address of traffic', () => {
    // The design of #476: without one, a node counts by its Control API.
    show();
    const address = (label: string) =>
      screen.getByRole('textbox', { name: new RegExp(`^${label}\\b`) });
    expect(address('instances.fieldGatewayUrl')).not.toBeRequired();
    pick('instances.fieldType', 'instances.typeStandardCluster');
    expect(address('instances.fieldClusterGatewayUrl')).not.toBeRequired();
    expect(address('nodes.form.gatewayUrl')).not.toBeRequired();
    pick('instances.fieldType', 'instances.typeDecoupled');
    expect(address('instances.fieldClusterGatewayUrl')).not.toBeRequired();
    pick('instances.fieldNodes', 'instances.nodesByDns');
    expect(address('instances.nodeDnsGatewayPort')).not.toBeRequired();
  });

  it('asks the Admin API of a new cluster with its first server, once', () => {
    show();
    const adminUrls = () => screen.getAllByRole('textbox', { name: /fieldAdminUrl\b/ });
    const first = () => screen.queryByRole('group', { name: 'instances.firstNode' });
    type('instances.fieldAdminUrl', 'http://gw1:9180');

    pick('instances.fieldType', 'instances.typeStandardCluster');
    expect(adminUrls()).toHaveLength(1);
    expect(first()).toContainElement(adminUrls()[0]);
    // What was typed before the mode was changed is kept.
    expect(adminUrls()[0]).toHaveValue('http://gw1:9180');

    // Found by DNS, it has no first server to ask it with.
    pick('instances.fieldNodes', 'instances.nodesByDns');
    expect(first()).toBeNull();
    expect(adminUrls()).toHaveLength(1);
  });

  it('asks the admin key of a new cluster with its first server, once', () => {
    show();
    const keys = () => screen.queryAllByLabelText(/instances\.fieldAdminKey/);
    expect(screen.getByText('instances.fieldAdminKeyHintNew')).toBeInTheDocument();

    pick('instances.fieldType', 'instances.typeStandardCluster');
    expect(keys()).toHaveLength(1);
    expect(screen.getByRole('group', { name: 'instances.firstNode' })).toContainElement(keys()[0]);
    expect(screen.getByText('nodes.form.adminKeyHint')).toBeInTheDocument();

    // Found by DNS, they are configured through one address: one key.
    pick('instances.fieldNodes', 'instances.nodesByDns');
    expect(keys()).toHaveLength(1);
    expect(screen.getByText('instances.fieldAdminKeyHintNewDns')).toBeInTheDocument();

    // Data planes have no Admin API.
    pick('instances.fieldType', 'instances.typeDecoupled');
    expect(screen.getByText('instances.fieldAdminKeyHintNew')).toBeInTheDocument();
  });

  it('asks no key of a cluster whose servers each have theirs', async () => {
    updateInstance.mockRejectedValueOnce(conflict({ code: 'admin_api_not_a_node' }));
    show({ editing: cluster });
    expect(screen.queryByLabelText(/instances\.fieldAdminKey/)).toBeNull();
    expect(screen.getByText('instances.fieldAdminUrlHintCluster')).toBeInTheDocument();

    // Typed while the nodes were to be found by DNS, it is not sent unseen.
    pick('instances.fieldNodes', 'instances.nodesByDns');
    typeKey('typed-before');
    pick('instances.fieldNodes', 'instances.nodesByHand');
    type('instances.fieldAdminUrl', 'http://nowhere:9180');
    press('form.btn.saveChanges');

    await screen.findByText('instances.adminApiNotANode');
    expect(updateInstance.mock.calls[0][1].admin_key).toBeUndefined();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('leaves alone the Control API of a control plane, which is not asked one', async () => {
    show({ editing: { ...cluster, type: 'decoupled', control_api_url: 'http://gw1:9090' } });
    expect(screen.queryByRole('textbox', { name: /^instances\.fieldControlUrl\b/ })).toBeNull();
    press('form.btn.saveChanges');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    const sent = updateInstance.mock.calls[0][1];
    expect(sent.type).toBe('decoupled');
    // Absent, the backend keeps the address; empty, it removes it.
    expect(JSON.parse(JSON.stringify(sent))).not.toHaveProperty('control_api_url');
  });

  it.each([
    ['standard', 'none', 'instances.typeStandard'],
    ['standard', 'static', 'instances.typeStandardCluster'],
    ['decoupled', 'static', 'instances.typeDecoupled'],
  ] as const)('does not change what a %s instance (%s) is', async (typ, node_source, label) => {
    show({ editing: { ...cluster, type: typ, node_source } });
    const mode = screen.getByRole('textbox', { name: 'instances.fieldType' });
    expect(mode).toBeDisabled();
    expect(mode).toHaveValue(label);
    expect(screen.getByText('instances.fieldTypeHintEdit')).toBeInTheDocument();
    press('form.btn.saveChanges');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(updateInstance.mock.calls[0][1]).toMatchObject({ type: typ, node_source });
    cleanup();

    show();
    expect(screen.getByRole('textbox', { name: 'instances.fieldType' })).toBeEnabled();
  });

  it('asks for what the first server needs before sending anything', () => {
    foundCluster({ name: '', controlApiUrl: 'gw1:9090' });

    expect(screen.getByText('form.error.required')).toBeInTheDocument();
    expect(screen.getByText('form.error.invalidUrl')).toBeInTheDocument();
    expect(createInstance).not.toHaveBeenCalled();
  });

  it('shows all that is missing at once, and sends nothing', () => {
    show();
    press('instances.createInstance');

    // The name, the Admin API and its key.
    expect(screen.getAllByText('form.error.required')).toHaveLength(3);
    expect(createInstance).not.toHaveBeenCalled();
  });

  it('asks no key on an edit, which keeps the one held, but a name', async () => {
    show({ editing: cluster });
    type('instances.fieldName', ' ');
    press('form.btn.saveChanges');
    expect(screen.getAllByText('form.error.required')).toHaveLength(1);
    expect(updateInstance).not.toHaveBeenCalled();

    type('instances.fieldName', 'prod');
    press('form.btn.saveChanges');
    await waitFor(() => expect(updateInstance).toHaveBeenCalled());
  });

  it('asks for the Admin API of the first server before sending anything', () => {
    foundCluster({ adminApiUrl: '' });

    expect(screen.getByText('form.error.required')).toBeInTheDocument();
    expect(createInstance).not.toHaveBeenCalled();
    type('instances.fieldAdminUrl', 'gw1:9180');
    press('instances.createInstance');
    expect(screen.getByText('form.error.invalidUrl')).toBeInTheDocument();
    expect(createInstance).not.toHaveBeenCalled();
  });

  it('says at its Admin API why a first server on another etcd is refused', async () => {
    createNode.mockRejectedValue(conflict({ code: 'different_configuration' }));
    foundCluster();

    await screen.findByText('nodes.conflicts.differentConfiguration');
    expect(screen.getByRole('textbox', { name: /^nodes\.form\.adminApiUrl\b/ })).toHaveValue(
      'http://gw1:9180'
    );
    expect(onClose).not.toHaveBeenCalled();
  });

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
      expect.objectContaining({
        name: 'gw1',
        admin_api_url: 'http://gw1:9180',
        admin_key: 'key',
        gateway_url: 'http://gw1:9080',
      })
    );
  });

  it('sends the addresses without the spaces pasted around them', async () => {
    foundCluster({
      name: ' gw1 ',
      adminApiUrl: ' http://gw1:9180',
      controlApiUrl: 'http://gw1:9090 ',
      gatewayUrl: ' http://gw1:9080 ',
    });

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    const addresses = {
      admin_api_url: 'http://gw1:9180',
      admin_key: 'key',
      control_api_url: 'http://gw1:9090',
    };
    expect(createInstance).toHaveBeenCalledWith(expect.objectContaining(addresses), false);
    expect(createNode).toHaveBeenCalledWith('c1', {
      ...addresses,
      name: 'gw1',
      gateway_url: 'http://gw1:9080',
    });
  });

  it('offers no way past an Admin API another instance has, to a new cluster', async () => {
    createInstance.mockRejectedValue(
      conflict({ code: 'admin_api_in_use', conflicting_instance: 'other' })
    );
    foundCluster();

    await screen.findByText('nodes.conflicts.adminApiInUse');
    expect(screen.queryByText('instances.saveAnyway')).toBeNull();
    expect(createNode).not.toHaveBeenCalled();
  });

  it('does not create the cluster twice when its first server is refused', async () => {
    createNode.mockRejectedValueOnce(
      conflict({ code: 'duplicate_node_url', conflicting_node: 'x' })
    );
    foundCluster();

    await screen.findByText('instances.clusterCreated');
    expect(screen.getByText('nodes.conflicts.duplicateUrl')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    // Still asked of it, now that it is the server's alone.
    type('nodes.form.adminApiUrl', '');
    press('nodes.addNode');
    expect(screen.getByText('form.error.required')).toBeInTheDocument();
    expect(createNode).toHaveBeenCalledOnce();
    type('nodes.form.adminApiUrl', 'http://gw1:9180');
    typeKey('');
    press('nodes.addNode');
    expect(screen.getByText('form.error.required')).toBeInTheDocument();
    expect(createNode).toHaveBeenCalledOnce();
    typeKey('key-1');
    press('nodes.addNode');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(createInstance).toHaveBeenCalledOnce();
    expect(createNode).toHaveBeenCalledTimes(2);
    expect(createNode).toHaveBeenLastCalledWith(
      'c1',
      expect.objectContaining({ admin_api_url: 'http://gw1:9180', admin_key: 'key-1' })
    );
    // A key alone goes with the server, which hands it over to the cluster.
    expect(updateInstance).not.toHaveBeenCalled();
  });

  it('gives the cluster the addresses its first server is corrected to', async () => {
    createNode.mockRejectedValueOnce(
      conflict({ code: 'duplicate_node_url', conflicting_node: 'x' })
    );
    updateInstance.mockResolvedValue({
      ...cluster,
      admin_api_url: 'http://gw2:9180',
      control_api_url: 'http://gw2:9090',
    });
    foundCluster();
    await screen.findByText('instances.clusterCreated');

    type('nodes.form.adminApiUrl', 'http://gw2:9180');
    typeKey('key-2');
    type('nodes.form.controlApiUrl', 'http://gw2:9090');
    press('nodes.addNode');

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    // The cluster's addresses are its first server's: it was left with those
    // refused, the retry adding the server alone.
    expect(updateInstance).toHaveBeenCalledWith('c1', {
      control_api_url: 'http://gw2:9090',
      admin_api_url: 'http://gw2:9180',
      admin_key: 'key-2',
    });
    // The cluster first, as when it was created.
    expect(updateInstance.mock.invocationCallOrder[0]).toBeLessThan(
      createNode.mock.invocationCallOrder[1]
    );
    expect(createNode).toHaveBeenLastCalledWith(
      'c1',
      expect.objectContaining({
        admin_api_url: 'http://gw2:9180',
        admin_key: 'key-2',
        control_api_url: 'http://gw2:9090',
      })
    );
  });

  it('adds no server to a cluster that refuses the Admin API it is corrected to', async () => {
    createNode.mockRejectedValueOnce(
      conflict({ code: 'duplicate_node_url', conflicting_node: 'x' })
    );
    updateInstance.mockRejectedValue(
      conflict({ code: 'admin_api_in_use', conflicting_instance: 'other' })
    );
    foundCluster();
    await screen.findByText('instances.clusterCreated');

    type('nodes.form.adminApiUrl', 'http://gw2:9180');
    press('nodes.addNode');

    await screen.findByText('nodes.conflicts.adminApiInUse');
    expect(createNode).toHaveBeenCalledOnce();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('makes a new cluster: the servers of one that exists are added on its nodes page', () => {
    show();
    pick('instances.fieldType', 'instances.typeStandardCluster');

    expect(screen.getByRole('group', { name: 'instances.firstNode' })).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: /^instances\.fieldName\b/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'instances.createInstance' })).toBeInTheDocument();
  });

  it('keeps one confirmation when it asks for the other', async () => {
    updateInstance
      .mockRejectedValueOnce(conflict({ code: 'instance_has_nodes' }))
      .mockRejectedValueOnce(
        conflict({ code: 'duplicate_admin_api_url', conflicting_instance: 'other' })
      );
    show({ editing: cluster });
    pick('instances.fieldNodes', 'instances.nodesByDns');
    type('instances.nodeDns', 'gw.test:9090');
    press('form.btn.saveChanges');
    await screen.findByText('instances.dropNodesDnsBody');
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
      typeKey();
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
      type('instances.fieldName', 'k8s');
      typeKey();
      type('instances.fieldAdminUrl', 'http://admin:9180');
      press('instances.createInstance');
      expect(screen.getByText('form.error.required')).toBeInTheDocument();

      type('instances.nodeDns', '10.0.0.1:9090');
      press('instances.resolve');
      expect(screen.getByText('instances.nodeDnsInvalid')).toBeInTheDocument();
      expect(createInstance).not.toHaveBeenCalled();
      expect(resolveNodes).not.toHaveBeenCalled();
    });

    it('does not ask a gateway on its own', () => {
      show();
      expect(screen.queryByRole('textbox', { name: 'instances.fieldNodes' })).toBeNull();
      pick('instances.fieldType', 'instances.typeStandardCluster');
      expect(screen.getByRole('textbox', { name: 'instances.fieldNodes' })).toBeInTheDocument();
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
        expect(updateInstance.mock.calls[0][1]).not.toHaveProperty('drop_static_nodes');
        press('instances.dropNodesConfirm');
        await waitFor(() => expect(onClose).toHaveBeenCalled());
        expect(updateInstance).toHaveBeenLastCalledWith(
          'c1',
          expect.objectContaining({ node_source: 'dns', drop_static_nodes: true }),
          false
        );
      }
    );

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
    typeKey();
    type('instances.fieldAdminUrl', 'http://gw1:9180');
    type('instances.fieldGatewayUrl', 'http://gw1:9080');
    press('instances.createInstance');

    await screen.findByText('nodes.conflicts.adminApiInUse');
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe('the group of an instance', () => {
  const byDepartment: InstanceGrouping = {
    mode: 'department',
    departments: [
      { id: 'd1', name: 'Payments' },
      { id: 'd2', name: 'Retail', default: true },
    ],
    regions: [{ id: 'r1', name: 'Europe', default: true }],
    revision: 1,
  };
  const byRegion: InstanceGrouping = { ...byDepartment, mode: 'region' };
  const field = (name: string) => screen.queryByRole<HTMLInputElement>('textbox', { name });
  const add = () => {
    type('instances.fieldName', 'gw');
    type('instances.fieldAdminUrl', 'http://gw:9180');
    typeKey();
    press('instances.createInstance');
  };
  const created = async () => {
    await waitFor(() => expect(createInstance).toHaveBeenCalled());
    return createInstance.mock.calls[0][0];
  };
  const updated = async () => {
    await waitFor(() => expect(updateInstance).toHaveBeenCalled());
    return updateInstance.mock.calls[0][1];
  };

  const departmentGone = () => {
    const config = {} as InternalAxiosRequestConfig;
    return new AxiosError('refused', undefined, config, null, {
      status: 400,
      statusText: '',
      headers: {},
      config,
      data: { code: 'unknown_group', mode: 'department' },
    });
  };

  it('is the default one when it is added, with no city by department', async () => {
    show({ grouping: byDepartment });
    expect(field('instances.fieldDepartment')).toHaveValue('Retail');
    expect(field('instances.fieldRegion')).toBeNull();
    expect(field('instances.fieldCity')).toBeNull();

    add();
    const sent = await created();
    expect(sent).toMatchObject({ department_id: 'd2' });
    // The other mode's fields are not asked, so not sent.
    expect(sent).not.toHaveProperty('region_id');
    expect(sent).not.toHaveProperty('city');
  });

  it('is proposed even when the groups are read after the form opens', () => {
    const { rerender } = show();
    expect(field('instances.fieldDepartment')).toBeNull();
    rerender(form({ grouping: byDepartment }));
    expect(field('instances.fieldDepartment')).toHaveValue('Retail');
  });

  it('can be another, or none', async () => {
    show({ grouping: byDepartment });
    pick('instances.fieldDepartment', 'Payments');
    expect(field('instances.fieldDepartment')).toHaveValue('Payments');
    // Picked again, it is taken back.
    pick('instances.fieldDepartment', 'Payments');
    expect(field('instances.fieldDepartment')).toHaveValue('');

    add();
    expect(await created()).toMatchObject({ department_id: '' });
  });

  it('is a region with a city by region', async () => {
    show({ grouping: byRegion });
    expect(field('instances.fieldRegion')).toHaveValue('Europe');
    expect(field('instances.fieldDepartment')).toBeNull();
    type('instances.fieldCity', ' Paris ');

    add();
    const sent = await created();
    expect(sent).toMatchObject({ region_id: 'r1', city: 'Paris' });
    expect(sent).not.toHaveProperty('department_id');
  });

  it('is the one held on an edit, and is not given without a word', async () => {
    show({ grouping: byDepartment, editing: { ...cluster, department_id: 'd1' } });
    expect(field('instances.fieldDepartment')).toHaveValue('Payments');
    cleanup();

    // None held, and one that is no more: neither takes the default.
    show({ grouping: byDepartment, editing: { ...cluster, department_id: 'deleted' } });
    expect(field('instances.fieldDepartment')).toHaveValue('');
    cleanup();
    show({ grouping: byDepartment, editing: cluster });
    expect(field('instances.fieldDepartment')).toHaveValue('');

    press('form.btn.saveChanges');
    expect(await updated()).not.toHaveProperty('department_id');
  });

  it('is sent on an edit once it is changed, or emptied', async () => {
    const editing = { ...cluster, department_id: 'd1' };
    show({ grouping: byDepartment, editing });
    pick('instances.fieldDepartment', 'Retail');
    press('form.btn.saveChanges');
    expect(await updated()).toMatchObject({ department_id: 'd2' });
    cleanup();

    updateInstance.mockClear();
    show({ grouping: byDepartment, editing });
    // Picked again, it is taken back.
    pick('instances.fieldDepartment', 'Payments');
    press('form.btn.saveChanges');
    expect(await updated()).toMatchObject({ department_id: '' });
  });

  it('is kept by an edit of something else, even one the form has not read yet', async () => {
    // Added by someone else since the groups were read, and given to it.
    show({ grouping: byDepartment, editing: { ...cluster, department_id: 'd3' } });
    type('instances.fieldDescription', 'new text');
    press('form.btn.saveChanges');

    const sent = await updated();
    expect(sent).toMatchObject({ description: 'new text' });
    expect(sent).not.toHaveProperty('department_id');
  });

  it('is not taken for one of the other mode when the mode changes meanwhile', async () => {
    const editing = { ...cluster, department_id: 'd1', region_id: 'r1', city: 'Paris' };
    const { rerender } = show({ grouping: byDepartment, editing });
    pick('instances.fieldDepartment', 'Retail');
    rerender(form({ grouping: byRegion, editing }));
    expect(field('instances.fieldRegion')).toHaveValue('Europe');
    expect(field('instances.fieldCity')).toHaveValue('Paris');

    press('form.btn.saveChanges');
    const sent = await updated();
    for (const unchanged of ['department_id', 'region_id', 'city'])
      expect(sent).not.toHaveProperty(unchanged);
  });

  it('is sent as it was picked when it was deleted meanwhile, for the backend to say so', async () => {
    const editing = { ...cluster, department_id: 'd1' };
    const { rerender } = show({ grouping: byDepartment, editing });
    pick('instances.fieldDepartment', 'Retail');
    const [payments] = byDepartment.departments;
    rerender(form({ grouping: { ...byDepartment, departments: [payments] }, editing }));

    press('form.btn.saveChanges');
    expect(await updated()).toMatchObject({ department_id: 'd2' });
  });

  it('is not sent when it is changed back to what it was, nor is the city', async () => {
    const regions = [...byRegion.regions, { id: 'r2', name: 'Asia' }];
    const editing = { ...cluster, region_id: 'r1', city: 'Paris' };
    show({ grouping: { ...byRegion, regions }, editing });
    pick('instances.fieldRegion', 'Asia');
    pick('instances.fieldRegion', 'Europe');
    type('instances.fieldCity', 'Lyon');
    type('instances.fieldCity', 'Paris');
    press('form.btn.saveChanges');

    const sent = await updated();
    expect(sent).not.toHaveProperty('region_id');
    expect(sent).not.toHaveProperty('city');
  });

  it('has a city that can be emptied', async () => {
    show({ grouping: byRegion, editing: { ...cluster, region_id: 'r1', city: 'Paris' } });
    type('instances.fieldCity', '');
    press('form.btn.saveChanges');
    expect(await updated()).toMatchObject({ city: '' });
  });

  it('is set in the settings first while there is none, and does not hold the form', async () => {
    show({ grouping: { ...byDepartment, departments: [] } });
    expect(field('instances.fieldDepartment')).toBeNull();
    expect(screen.getByRole('link', { name: 'instances.addDepartments' })).toHaveAttribute(
      'href',
      '/settings?tab=clusters-grouping'
    );

    add();
    expect(await created()).not.toHaveProperty('department_id');
  });

  it('is left as it is when the groups could not be read', async () => {
    show({ groupingFailed: true, editing: { ...cluster, department_id: 'd1' } });
    expect(screen.getByText('instances.groupingUnread')).toBeInTheDocument();

    press('form.btn.saveChanges');
    expect(await updated()).not.toHaveProperty('department_id');
  });

  it('is asked again when it was deleted in the meantime', async () => {
    const onGroupGone = vi.fn();
    createInstance.mockRejectedValue(departmentGone());
    show({ grouping: byDepartment, onGroupGone });
    add();

    expect(await screen.findByText('instances.departmentGone')).toBeInTheDocument();
    expect(onGroupGone).toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('is none once it was refused as deleted, as the field then shows', async () => {
    const editing = { ...cluster, department_id: 'd1' };
    const { rerender } = show({ grouping: byDepartment, editing });
    pick('instances.fieldDepartment', 'Retail');
    updateInstance.mockRejectedValueOnce(departmentGone());
    press('form.btn.saveChanges');
    expect(await screen.findByText('instances.departmentGone')).toBeInTheDocument();
    const [payments] = byDepartment.departments;
    rerender(form({ grouping: { ...byDepartment, departments: [payments] }, editing }));
    expect(field('instances.fieldDepartment')).toHaveValue('');

    press('form.btn.saveChanges');
    await waitFor(() => expect(updateInstance).toHaveBeenCalledTimes(2));
    expect(updateInstance.mock.calls[1][1]).toMatchObject({ department_id: '' });
  });

  it('is the cluster\'s: its first node is sent none', async () => {
    show({ grouping: byDepartment });
    pick('instances.fieldType', 'instances.typeStandardCluster');
    expect(field('instances.fieldDepartment')).toHaveValue('Retail');
    type('instances.fieldName', 'prod');
    type('instances.nodeName', 'gw1');
    type('instances.fieldAdminUrl', 'http://gw1:9180');
    type('nodes.form.controlApiUrl', 'http://gw1:9090');
    typeKey();
    press('instances.createInstance');

    await waitFor(() => expect(createNode).toHaveBeenCalled());
    expect(createInstance.mock.calls[0][0]).toMatchObject({ department_id: 'd2' });
    expect(createNode.mock.calls[0][1]).not.toHaveProperty('department_id');
  });
});

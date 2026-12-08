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
import { Table, Text } from '@mantine/core';
import dayjs from 'dayjs';
import { useTranslation } from 'react-i18next';

import type { InstanceNodeHealth } from '@/apis/instances';
import type { NodeState } from '@/apis/nodes';
import { NodeStatusBadge } from '@/components/NodeStatusBadge';

// State labels with every key written out, so the bundles are checked against
// them. A state a newer backend sends that this build does not know reads as
// a dash.
const useStateLabels = () => {
  const { t } = useTranslation();
  return {
    gateway: (state?: string): string => {
      switch (state) {
        case 'up': return t('nodes.status.up');
        case 'down': return t('nodes.status.down');
        case 'tls_error': return t('nodes.status.tls_error');
        case 'not_configured': return t('nodes.status.not_configured');
        default: return '—';
      }
    },
    config: (state?: string): string => {
      switch (state) {
        case 'in_sync': return t('nodes.configSync.in_sync');
        case 'drift_pending': return t('nodes.configSync.drift_pending');
        case 'drift': return t('nodes.configSync.drift');
        case 'too_large': return t('nodes.configSync.too_large');
        case 'na': return t('nodes.configSync.na');
        case 'unknown': return t('nodes.configSync.unknown');
        default: return '—';
      }
    },
    plugins: (state?: string): string => {
      switch (state) {
        case 'same': return t('nodes.plugins.same');
        case 'different': return t('nodes.plugins.different');
        case 'na': return t('nodes.plugins.na');
        case 'unknown': return t('nodes.plugins.unknown');
        default: return '—';
      }
    },
  };
};

/**
 * The states of an instance's nodes, with no address and no action: what the
 * overview's expandable row, the Nodes page and the Cluster card show every
 * role on the instance (spec v3.1 §6). A disabled node is greyed, with its
 * date and the reminder past the threshold.
 */
export const ClusterNodesTable = ({ nodes }: { nodes: InstanceNodeHealth[] }) => {
  const { t } = useTranslation();
  const label = useStateLabels();
  return (
    // Scrolled rather than clipped by the card, as on the routes list.
    <Table.ScrollContainer minWidth={0} type="native">
    <Table verticalSpacing={4} horizontalSpacing="sm" fz="xs">
      <Table.Thead>
        <Table.Tr>
          <Table.Th>{t('nodes.columnName')}</Table.Th>
          <Table.Th>{t('nodes.columnState')}</Table.Th>
          <Table.Th>{t('nodes.columnGateway')}</Table.Th>
          <Table.Th>{t('nodes.columnConfig')}</Table.Th>
          <Table.Th>{t('nodes.columnPlugins')}</Table.Th>
        </Table.Tr>
      </Table.Thead>
      <Table.Tbody>
        {nodes.map((node) => (
          <Table.Tr key={node.id} style={node.enabled ? undefined : { opacity: 0.55 }}>
            <Table.Td>
              <Text size="sm" fw={500} c={node.enabled ? undefined : 'dimmed'}>
                {node.name}
              </Text>
              {!node.enabled && node.disabled_at && (
                <Text size="xs" c="dimmed">
                  {t('nodes.disabledSince', { date: new Date(node.disabled_at).toLocaleDateString() })}
                </Text>
              )}
              {node.disabled_reminder && (
                <Text size="xs" c="orange">
                  ⚠ {t('nodes.drawer.disabledReminder', {
                    days: node.disabled_at ? dayjs().diff(dayjs(node.disabled_at), 'day') : 0,
                  })}
                </Text>
              )}
            </Table.Td>
            <Table.Td>
              <NodeStatusBadge state={node.state as NodeState} reason={node.degraded_reason} />
            </Table.Td>
            <Table.Td>
              <Text size="sm" c={node.enabled ? undefined : 'dimmed'}>
                {node.enabled ? label.gateway(node.gateway_state) : '—'}
              </Text>
            </Table.Td>
            <Table.Td>
              <Text size="sm">{node.enabled ? label.config(node.config_state) : '—'}</Text>
            </Table.Td>
            <Table.Td>
              <Text size="sm">{node.enabled ? label.plugins(node.plugins_state) : '—'}</Text>
            </Table.Td>
          </Table.Tr>
        ))}
      </Table.Tbody>
    </Table>
    </Table.ScrollContainer>
  );
};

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

import { Button, Stack, Table, Text } from '@mantine/core';
import { useTranslation } from 'react-i18next';

import type { InstanceNodeHealth } from '@/apis/instances';
import type { ConfigSyncState, NodeState } from '@/apis/nodes';
import { AdminApiBadge } from '@/components/AdminApiBadge';
import { ConfigSyncBadge } from '@/components/ConfigSyncBadge';
import { NodeStatusBadge } from '@/components/NodeStatusBadge';
import IconPlus from '~icons/material-symbols/add';

type Props = {
  /** The name of the cluster they are the servers of. */
  cluster: string;
  /** As the health of the cluster gives them: the last added first, or by name. */
  nodes: InstanceNodeHealth[];
  /** None when the servers are found by DNS: no one adds one. */
  onAddNode?: () => void;
};

/**
 * The servers of a standard cluster, under its row in the instance list and in
 * one frame with it (clusters spec §3.1), in the order they were added. The
 * frame is drawn by the rows' classes, in global.css: the cluster's own row
 * opens it, the last one here closes it - and its own does when there is none.
 */
export const ClusterServerRows = ({ cluster, nodes, onAddNode }: Props) => {
  const { t } = useTranslation();
  // No one added the ones found by DNS: they are in the order of their names.
  const servers = onAddNode ? [...nodes].reverse() : nodes;
  return (
    <>
      {servers.map((node, i) => (
        <Table.Tr
          key={node.id}
          className={
            !onAddNode && i === nodes.length - 1 ? 'cluster-frame cluster-frame-end' : 'cluster-frame'
          }
          data-testid="cluster-server"
          style={{ opacity: node.enabled ? undefined : 0.6 }}
        >
          <Table.Td colSpan={2}>
            <Text size="sm" fw={500} pl={50}>
              {node.name}
            </Text>
          </Table.Td>
          {/* One under the other, so that all of it shows on a narrow screen,
              where the last column covers the ones before it. */}
          <Table.Td>
            <Stack gap={4} align="flex-start">
              {node.admin_api_url && (
                <Text size="sm" ff="monospace" c="dimmed">
                  {node.admin_api_url}
                </Text>
              )}
              <AdminApiBadge state={node.admin_api_state} />
            </Stack>
          </Table.Td>
          <Table.Td colSpan={3}>
            <Stack gap={4} align="flex-start">
              <NodeStatusBadge state={node.state as NodeState} reason={node.degraded_reason} />
              {node.config_state && (
                <ConfigSyncBadge state={node.config_state as ConfigSyncState} />
              )}
            </Stack>
          </Table.Td>
          <Table.Td className="sticky-actions" />
        </Table.Tr>
      ))}
      {onAddNode && (
        <Table.Tr className="cluster-frame cluster-frame-end">
          <Table.Td colSpan={6}>
            <Button
              variant="subtle"
              size="compact-sm"
              ml={38}
              leftSection={<IconPlus width="16" height="16" />}
              onClick={onAddNode}
              // One per cluster: named for the one it adds to.
              aria-label={`${t('nodes.addNode')}: ${cluster}`}
            >
              {t('nodes.addNode')}
            </Button>
          </Table.Td>
          <Table.Td className="sticky-actions" />
        </Table.Tr>
      )}
    </>
  );
};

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
import { Badge, Group, Radio, Select, Stack, Text, Tooltip } from '@mantine/core';
import { useQuery } from '@tanstack/react-query';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import { clusterApi } from '@/apis/cluster';
import type { RouteTestTarget } from '@/apis/route-test';
import { usePermission } from '@/hooks/usePermission';

type RouteTestTargetSelectorProps = {
  instanceId: string;
  method: string;
  value: RouteTestTarget | null;
  onChange: (target: RouteTestTarget | null) => void;
};

const SAFE_METHODS = ['GET', 'HEAD', 'OPTIONS'];

export const RouteTestTargetSelector = ({
  instanceId,
  method,
  value,
  onChange,
}: RouteTestTargetSelectorProps) => {
  const { t } = useTranslation();
  const { isSuperAdmin } = usePermission();

  // The nodes come from the cluster view, which every role on the instance
  // reads: the node endpoints are the super admin's, and reading them left
  // this selector empty for the developers the node target is open to.
  const { data: cluster } = useQuery({
    queryKey: ['cluster', instanceId],
    queryFn: () => clusterApi.get(instanceId),
  });

  // Testable: enabled, with a traffic address (which the view flags without
  // giving it).
  const testableNodes = useMemo(
    () => (cluster?.nodes ?? []).filter((node) => node.enabled && node.has_gateway),
    [cluster]
  );

  const isSafeMethod = SAFE_METHODS.includes(method.toUpperCase());

  // Controlled by value alone. Picking "one node" selects the first testable
  // node at once, so the target is never a node type without a node: the
  // state this used to keep for that case was reset by an effect whenever
  // value became null, and the node list never opened coming from all nodes.
  const targetType = value?.type ?? 'instance';
  const selectedNodeId = value?.type === 'node' ? (value.node_id ?? null) : null;

  const handleTargetTypeChange = (newType: string) => {
    if (newType === 'node') {
      const nodeId = selectedNodeId ?? testableNodes[0]?.id;
      onChange(nodeId ? { type: 'node', node_id: nodeId } : null);
    } else if (newType === 'all_nodes') {
      onChange({ type: 'all_nodes' });
    } else {
      onChange(null);
    }
  };

  const handleNodeSelect = (nodeId: string | null) => {
    if (nodeId) {
      onChange({ type: 'node', node_id: nodeId });
    }
  };

  // Don't render if no testable nodes
  if (testableNodes.length === 0) {
    return null;
  }

  const nodeOptions = testableNodes.map((node) => ({
    value: node.id,
    label: node.name,
  }));

  return (
    <Stack gap="xs">
      <Text size="sm" fw={500}>
        {t('form.routeTest.targetSelector.label')}
      </Text>
      <Radio.Group value={targetType} onChange={handleTargetTypeChange}>
        <Stack gap="xs">
          <Radio value="instance" label={t('form.routeTest.targetSelector.instanceGateway')} />
          <Radio value="node" label={t('form.routeTest.targetSelector.specificNode')} />
          {/* Fanning a test out to every node is the super admin's: the
              backend refuses it to other roles. */}
          {isSuperAdmin && (
            <Tooltip
              label={t('form.routeTest.targetSelector.unsafeMethod')}
              disabled={isSafeMethod}
              withArrow
            >
              <div>
                <Radio
                  value="all_nodes"
                  disabled={!isSafeMethod}
                  label={
                    <Group gap="xs">
                      <Text size="sm">
                        {t('form.routeTest.targetSelector.allNodes', { count: testableNodes.length })}
                      </Text>
                      {!isSafeMethod && (
                        <Badge size="xs" color="gray">
                          {t('form.routeTest.targetSelector.allNodesDisabled')}
                        </Badge>
                      )}
                    </Group>
                  }
                />
              </div>
            </Tooltip>
          )}
        </Stack>
      </Radio.Group>

      {targetType === 'node' && (
        <Select
          data={nodeOptions}
          value={selectedNodeId}
          onChange={handleNodeSelect}
          placeholder={t('form.routeTest.targetSelector.selectNode')}
          searchable
          size="sm"
          mt="xs"
        />
      )}

      {targetType === 'all_nodes' && isSafeMethod && (
        <Text size="xs" c="dimmed" mt="xs">
          {t('form.routeTest.targetSelector.allNodesTooltip')}
        </Text>
      )}
    </Stack>
  );
};

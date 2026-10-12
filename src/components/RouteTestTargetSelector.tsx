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
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { RouteTestTarget } from '@/apis/route-test';
import { nodeApi } from '@/apis/nodes';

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
  const [targetType, setTargetType] = useState<'instance' | 'node' | 'all_nodes'>('instance');
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);

  const { data: nodes = [] } = useQuery({
    queryKey: ['nodes', instanceId],
    queryFn: () => nodeApi.list(instanceId),
  });

  // Filter nodes that are testable (enabled and have gateway_url)
  const testableNodes = useMemo(
    () => nodes.filter((node) => node.enabled && node.gateway_url),
    [nodes]
  );

  const isSafeMethod = SAFE_METHODS.includes(method.toUpperCase());

  // Sync internal state with prop value
  useEffect(() => {
    if (value === null) {
      setTargetType('instance');
      setSelectedNodeId(null);
    } else {
      setTargetType(value.type);
      setSelectedNodeId(value.node_id ?? null);
    }
  }, [value]);

  // Update parent when internal state changes
  const handleTargetTypeChange = (newType: string) => {
    const type = newType as 'instance' | 'node' | 'all_nodes';
    setTargetType(type);

    if (type === 'instance') {
      onChange(null);
    } else if (type === 'node') {
      // Keep current selection or reset
      onChange(selectedNodeId ? { type: 'node', node_id: selectedNodeId } : null);
    } else if (type === 'all_nodes') {
      onChange({ type: 'all_nodes' });
    }
  };

  const handleNodeSelect = (nodeId: string | null) => {
    setSelectedNodeId(nodeId);
    if (nodeId) {
      onChange({ type: 'node', node_id: nodeId });
    } else {
      onChange(null);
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
        </Stack>
      </Radio.Group>

      {targetType === 'node' && (
        <Select
          data={nodeOptions}
          value={selectedNodeId}
          onChange={handleNodeSelect}
          placeholder={t('form.routeTest.targetSelector.selectNode')}
          searchable
          clearable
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

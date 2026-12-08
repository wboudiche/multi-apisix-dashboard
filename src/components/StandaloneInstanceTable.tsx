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
import { useTranslation } from 'react-i18next';

import type { Instance } from '@/apis/instances';
import { ConnectivityBadge } from '@/components/ConnectivityBadge';
import { useInstancesHealth } from '@/hooks/useInstancesHealth';

/**
 * A gateway on its own, where a cluster shows its nodes: it is the only server
 * there is, and whether it answers is all that is known of it. The rest of what
 * a node shows is read from the nodes of a cluster.
 */
export const StandaloneInstanceTable = ({ instance }: { instance: Pick<Instance, 'id' | 'name'> }) => {
  const { t } = useTranslation();
  const { data, isPending, isError } = useInstancesHealth();
  const health = data?.[instance.id];
  return (
    <Table verticalSpacing={4} horizontalSpacing="sm" fz="xs" data-testid="standalone-instance">
      <Table.Thead>
        <Table.Tr>
          <Table.Th>{t('nodes.columnName')}</Table.Th>
          <Table.Th>{t('nodes.columnState')}</Table.Th>
        </Table.Tr>
      </Table.Thead>
      <Table.Tbody>
        <Table.Tr>
          <Table.Td>
            <Text size="sm" fw={500}>
              {instance.name}
            </Text>
          </Table.Td>
          <Table.Td>
            <ConnectivityBadge
              // Without the probe's own error, which quotes the address: this
              // page shows none.
              health={health && { ...health, error: undefined }}
              loaded={!isPending}
              failed={isError}
            />
          </Table.Td>
        </Table.Tr>
      </Table.Tbody>
    </Table>
  );
};

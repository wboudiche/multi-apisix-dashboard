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
import { Container, Group, Paper, Stack, Text, Title } from '@mantine/core';
import { createFileRoute } from '@tanstack/react-router';
import { useAtomValue } from 'jotai';
import { useTranslation } from 'react-i18next';

import { ClusterPanel } from '@/components/ClusterPanel';
import { ManageNodesLink } from '@/components/ManageNodesLink';
import { currentInstanceIdAtom } from '@/stores/instance';

/**
 * The nodes of the current instance, for every role on it (spec v3.1 §6):
 * states only, from /cluster. Where nodes are declared, with their addresses,
 * stays the super admin's Nodes tab under Instances, which this links to.
 */
const NodesPage = () => {
  const { t } = useTranslation();
  const instanceId = useAtomValue(currentInstanceIdAtom);
  return (
    <Container size="xl" py="md">
      <Stack gap="md">
        <Group justify="space-between" align="flex-end">
          <div>
            <Title order={2}>{t('nodes.title')}</Title>
            <Text size="sm" c="dimmed">
              {t('nodes.cluster.subtitle')}
            </Text>
          </div>
          <ManageNodesLink instanceId={instanceId} />
        </Group>
        <Paper className="Card-root" p="lg">
          <ClusterPanel instanceId={instanceId} />
        </Paper>
      </Stack>
    </Container>
  );
};

export const Route = createFileRoute('/nodes/')({
  component: NodesPage,
});

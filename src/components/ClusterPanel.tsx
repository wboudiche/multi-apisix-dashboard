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
import { Alert, Group, Loader, Stack, Text } from '@mantine/core';
import { Link } from '@tanstack/react-router';
import { useAtomValue } from 'jotai';
import { useTranslation } from 'react-i18next';

import { hasCluster, type InstanceCluster } from '@/apis/cluster';
import { deploymentOf } from '@/apis/instances';
import { ClusterHealthBadge } from '@/components/ClusterHealthBadge';
import { ClusterNodesTable } from '@/components/ClusterNodesTable';
import { clusterReasonLabel } from '@/config/cluster-reason';
import { useClusterQuery } from '@/hooks/useClusterQuery';
import { usePermission } from '@/hooks/usePermission';
import { instancesAtom } from '@/stores/instance';

/**
 * The cluster line of one instance: its state, the healthy nodes out of the
 * active ones, those disabled and, when it is not healthy, why.
 */
export const ClusterSummaryLine = ({ cluster }: { cluster: InstanceCluster }) => {
  const { t } = useTranslation();
  const reason = clusterReasonLabel(t, cluster.cluster_reason);
  const active = cluster.nodes_healthy;
  const total = cluster.nodes_active_count;
  return (
    <Group gap="xs" data-testid="cluster-summary">
      <ClusterHealthBadge health={cluster.cluster_health} />
      <Text size="sm">
        {cluster.node_disabled_count > 0
          ? t('nodes.instance.clusterSummary', { active, total, disabled: cluster.node_disabled_count })
          : t('nodes.instance.clusterSummaryNoDisabled', { active, total })}
      </Text>
      {reason && (
        <Text size="sm" c="dimmed">
          {reason}
        </Text>
      )}
      {!!cluster.nodes_left_out && (
        <Text size="sm" c="orange">
          {t('nodes.leftOut', { left: cluster.nodes_left_out })}
        </Text>
      )}
    </Group>
  );
};

/**
 * What every role on an instance may read of its cluster, from
 * GET /instances/:id/cluster (spec v3.1 §6): the cluster line and a table of
 * node states with no address. For an instance with no node it says so, and
 * points the super admin to where those of a cluster are declared; for one
 * whose nodes DNS should have given, it says why it has none.
 */
export const ClusterPanel = ({
  instanceId,
  hideWhenEmpty = false,
}: {
  instanceId: string;
  /** Show nothing for an instance with no node (the overview's card). */
  hideWhenEmpty?: boolean;
}) => {
  const { t } = useTranslation();
  const { isSuperAdmin } = usePermission();
  const { data: cluster, isPending, isError } = useClusterQuery(instanceId);
  const instance = useAtomValue(instancesAtom).find((i) => i.id === instanceId);
  // A gateway on its own has none to declare (clusters spec §3.3).
  const takesNodes = instance !== undefined && deploymentOf(instance) !== 'standard';

  if (!instanceId) return null;
  if (isPending) return hideWhenEmpty ? null : <Loader size="sm" />;
  if (isError || !cluster) {
    return hideWhenEmpty ? null : (
      <Alert color="red" variant="light">
        {t('nodes.cluster.loadFailed')}
      </Alert>
    );
  }
  if (!hasCluster(cluster)) {
    if (hideWhenEmpty) return null;
    return (
      <Stack gap="xs" data-testid="cluster-empty">
        <Text fw={600}>{t('nodes.cluster.noNodes')}</Text>
        <Text size="sm" c="dimmed">
          {t('nodes.cluster.noNodesBody')}
        </Text>
        {isSuperAdmin && takesNodes && (
          <Text size="sm">
            <Link to="/instances">{t('nodes.cluster.manage')}</Link>
          </Text>
        )}
      </Stack>
    );
  }
  return (
    <Stack gap="sm">
      <ClusterSummaryLine cluster={cluster} />
      {cluster.nodes.length > 0 && <ClusterNodesTable nodes={cluster.nodes} />}
    </Stack>
  );
};

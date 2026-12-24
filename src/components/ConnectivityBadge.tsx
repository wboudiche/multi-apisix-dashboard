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
import { Badge, Group, Text, Tooltip } from '@mantine/core';
import { useTranslation } from 'react-i18next';

import type { InstanceHealth } from '@/apis/instances';
import { DisabledReminderIcon } from '@/components/DisabledReminderIcon';
import { clusterReasonLabel } from '@/config/cluster-reason';
import { healthReason } from '@/config/health-reason';

/**
 * Reports whether the gateway actually answered. Deliberately independent of
 * `is_active`, which only records whether an admin enabled the instance.
 */
export const ConnectivityBadge = ({
  health,
  loaded,
  failed,
}: {
  health?: InstanceHealth;
  loaded: boolean;
  failed: boolean;
}) => {
  const { t } = useTranslation();

  if (!loaded) {
    return (
      <Badge color="gray" variant="outline">
        {t('instances.checking')}
      </Badge>
    );
  }

  // Loaded but nothing to show: the probe itself failed, or reported nothing for
  // this instance. Either way the state is unknown, and saying so is the point —
  // an indefinite "Checking…" reads as healthy.
  if (failed || !health) {
    return (
      <Tooltip label={t('instances.connectivityUnknownHint')}>
        <Badge color="orange" variant="light">
          {t('instances.connectivityUnknown')}
        </Badge>
      </Tooltip>
    );
  }

  const connected = health.status === 'Connected';
  const reason = healthReason(t, health);

  // A cluster, of either type: its nodes say how the traffic goes, its Admin
  // API whether it can be configured. Both are shown, as on the overview: a
  // cluster whose nodes serve but whose Admin API does not answer is not one
  // to read as all green.
  if (health.cluster_health && health.cluster_health !== 'absent') {
    const { cluster_health, nodes_active_count, nodes_healthy, node_disabled_count } = health;
    const activeCount = nodes_active_count ?? 0;
    const healthyCount = nodes_healthy ?? 0;

    const why = clusterReasonLabel(t, health.cluster_reason);

    const clusterColor =
      cluster_health === 'critical' ? 'red' :
      cluster_health === 'degraded' ? 'orange' :
      cluster_health === 'healthy' ? 'green' : 'gray';

    const clusterLabel =
      cluster_health === 'critical' ? t('nodes.clusterHealth.critical') :
      cluster_health === 'degraded' ? t('nodes.clusterHealth.degraded') :
      cluster_health === 'healthy' ? t('nodes.clusterHealth.healthy') :
      t('nodes.clusterHealth.unknown');

    // Healthy among the enabled, in every state: an unknown cluster has none
    // known healthy, and read "2/2" where the overview said 0/2.
    const nodeCountText = t('nodes.instance.clusterSummaryNoDisabled', {
      active: healthyCount,
      total: activeCount,
    });

    const disabledText = node_disabled_count && node_disabled_count > 0
      ? ` · ${node_disabled_count} ${t('instances.disabled').toLowerCase()}`
      : '';
    return (
      <Group gap={6} wrap="nowrap">
        {/* Disconnected only: Unknown is a gateway the refresh did not get to. */}
        {health.status === 'Disconnected' && (
          <Tooltip label={reason} disabled={!reason} multiline maw={320}>
            <Badge color="red" variant="light" data-testid="admin-api-unreachable">
              {t('instances.adminApiUnreachable')}
            </Badge>
          </Tooltip>
        )}
        <Tooltip label={why} disabled={!why} multiline maw={320}>
          <Badge color={clusterColor} variant="light">
            <Group gap="xs" wrap="nowrap">
              <Text size="xs" fw={500} span>{clusterLabel}</Text>
              <Text size="xs" c="dimmed" span>·</Text>
              <Text size="xs" span>{nodeCountText}{disabledText}</Text>
            </Group>
          </Badge>
        </Tooltip>
        <DisabledReminderIcon nodes={health.nodes} />
      </Group>
    );
  }

  // Unknown is a gateway the refresh did not get to: red would say it was
  // reached and did not answer.
  const adminApiBadge = health.status === 'Unknown' ? (
    <Tooltip label={reason ?? t('instances.connectivityUnknownHint')}>
      <Badge color="gray" variant="light">
        {t('instances.connectivityUnknown')}
      </Badge>
    </Tooltip>
  ) : (
    <Tooltip label={reason} disabled={!reason}>
      <Badge color={connected ? 'green' : 'red'} variant="light">
        {connected ? t('instances.connected') : t('instances.unreachable')}
      </Badge>
    </Tooltip>
  );

  // A cluster whose nodes are all disabled has no state of its own (absent),
  // but it still has its nodes: their count and their reminder stay, as the
  // backend sends them.
  const disabledCount = health.node_disabled_count ?? 0;
  if (health.cluster_health !== 'absent' || disabledCount === 0) return adminApiBadge;
  return (
    <Group gap={6} wrap="nowrap">
      {adminApiBadge}
      <Badge color="gray" variant="light">
        {t('nodes.instance.clusterSummaryAllDisabled', { disabled: disabledCount })}
      </Badge>
      <DisabledReminderIcon nodes={health.nodes} />
    </Group>
  );
};

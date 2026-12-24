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
import { ThemeIcon, Tooltip } from '@mantine/core';
import { useTranslation } from 'react-i18next';

import type { InstanceHealth } from '@/apis/instances';
import { clusterReasonLabel } from '@/config/cluster-reason';
import IconCheck from '~icons/material-symbols/check-circle-outline';
import IconError from '~icons/material-symbols/error-outline';
import IconWarning from '~icons/material-symbols/warning-outline';

/**
 * The data planes of a decoupled instance, beside its Admin API dot (spec v3.0
 * §6.3). Shown for healthy, degraded and critical only: absent means no
 * nodes, and unknown has nothing to say yet. The icon differs by state, so
 * the colour never carries the state alone, and the tooltip says it in words.
 */
export const ClusterHealthDot = ({ health }: { health?: InstanceHealth }) => {
  const { t } = useTranslation();
  const state = health?.cluster_health;
  if (state !== 'healthy' && state !== 'degraded' && state !== 'critical') {
    return null;
  }
  const { color, Icon, label } = {
    healthy: { color: 'green', Icon: IconCheck, label: t('nodes.clusterHealth.healthy') },
    degraded: { color: 'orange', Icon: IconWarning, label: t('nodes.clusterHealth.degraded') },
    critical: { color: 'red', Icon: IconError, label: t('nodes.clusterHealth.critical') },
  }[state];
  const reason = clusterReasonLabel(t, health?.cluster_reason);
  const healthy = health?.nodes_healthy ?? 0;
  const total = health?.nodes_active_count ?? 0;
  const text = reason
    ? t('header.clusterHealthWhy', { state: label, healthy, total, reason })
    : t('header.clusterHealth', { state: label, healthy, total });

  return (
    <Tooltip label={text} withArrow>
      <ThemeIcon
        data-testid="header-cluster-health"
        data-state={state}
        role="img"
        aria-label={text}
        size="sm"
        radius="xl"
        variant="light"
        color={color}
      >
        <Icon />
      </ThemeIcon>
    </Tooltip>
  );
};

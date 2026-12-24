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

import { Badge, Group, ThemeIcon } from '@mantine/core';
import { useTranslation } from 'react-i18next';

import type { ClusterHealth } from '@/apis/nodes';
import IconCheck from '~icons/material-symbols/check-circle-outline';
import IconError from '~icons/material-symbols/error-outline';
import IconUnknown from '~icons/material-symbols/help-outline';
import IconWarning from '~icons/material-symbols/warning-outline';

type Props = {
  health: ClusterHealth;
};

export const ClusterHealthBadge = ({ health }: Props) => {
  const { t } = useTranslation();

  // absent: no badge shown
  if (health === 'absent') {
    return null;
  }

  const unknown = {
    color: 'gray',
    Icon: IconUnknown,
    label: t('nodes.clusterHealth.unknown'),
  };
  const known: Partial<Record<string, typeof unknown>> = {
    critical: {
      color: 'red',
      Icon: IconError,
      label: t('nodes.clusterHealth.critical'),
    },
    degraded: {
      color: 'orange',
      Icon: IconWarning,
      label: t('nodes.clusterHealth.degraded'),
    },
    healthy: {
      color: 'green',
      Icon: IconCheck,
      label: t('nodes.clusterHealth.healthy'),
    },
  };
  // A state this screen does not know, from a newer backend, reads as
  // unknown: looked up as it was, it threw, and took the whole page down.
  const config = known[health] ?? unknown;

  return (
    <Badge color={config.color} variant="light" aria-label={config.label}>
      {/* Wrapped, neither line shows: a badge is one line high. */}
      <Group gap="xs" wrap="nowrap">
        <ThemeIcon size="xs" color={config.color} variant="transparent">
          <config.Icon />
        </ThemeIcon>
        <span>{config.label}</span>
      </Group>
    </Badge>
  );
};

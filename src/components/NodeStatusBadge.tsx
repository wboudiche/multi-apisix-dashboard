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

import { Badge, Group, ThemeIcon, Tooltip } from '@mantine/core';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import type { NodeState } from '@/apis/nodes';
import IconCheck from '~icons/material-symbols/check-circle-outline';
import IconError from '~icons/material-symbols/error-outline';
import IconUnknown from '~icons/material-symbols/help-outline';
import IconDisabled from '~icons/material-symbols/pause-circle-outline';
import IconWarning from '~icons/material-symbols/warning-outline';

/**
 * Why a node is degraded, in words (spec v3.0 §3.2). A code this build does
 * not know is shown as sent rather than dropped: it is data, and still says
 * which channel fails.
 */
const degradedReasonLabel = (t: TFunction, reason: string): string => {
  switch (reason) {
    case 'control_api_down':
      return t('nodes.degradedReason.controlApiDown');
    case 'gateway_down':
      return t('nodes.degradedReason.gatewayDown');
    case 'gateway_tls_error':
      return t('nodes.degradedReason.gatewayTlsError');
    default:
      return reason;
  }
};

type Props = {
  state: NodeState;
  reason?: string;
};

export const NodeStatusBadge = ({ state, reason }: Props) => {
  const { t } = useTranslation();

  // An unknown or empty state (e.g. a stale cache entry) falls back to the
  // gray "unknown" badge instead of crashing on a missing lookup.
  const config = ({
    unknown: {
      color: 'gray',
      Icon: IconUnknown,
      label: t('nodes.status.unknown'),
    },
    healthy: {
      color: 'green',
      Icon: IconCheck,
      label: t('nodes.status.healthy'),
    },
    degraded: {
      color: 'orange',
      Icon: IconWarning,
      label: t('nodes.status.degraded'),
    },
    unreachable: {
      color: 'red',
      Icon: IconError,
      label: t('nodes.status.unreachable'),
    },
    disabled: {
      color: 'gray',
      Icon: IconDisabled,
      label: t('nodes.status.disabled'),
    },
  } as const)[state] ?? {
    color: 'gray',
    Icon: IconUnknown,
    label: t('nodes.status.unknown'),
  };

  const badge = (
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

  // If degraded with a reason, show tooltip
  if (state === 'degraded' && reason) {
    return (
      <Tooltip label={degradedReasonLabel(t, reason)} multiline w={300}>
        {badge}
      </Tooltip>
    );
  }

  return badge;
};

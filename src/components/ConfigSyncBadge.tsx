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

import type { ConfigSyncState } from '@/apis/nodes';
import IconCheck from '~icons/material-symbols/check-circle-outline';
import IconUnknown from '~icons/material-symbols/help-outline';
import IconHourglass from '~icons/material-symbols/hourglass-empty';
import IconDash from '~icons/material-symbols/remove';
import IconWarning from '~icons/material-symbols/warning-outline';

type Props = {
  state: ConfigSyncState;
};

export const ConfigSyncBadge = ({ state }: Props) => {
  const { t } = useTranslation();

  // An unknown or empty state (a disabled node carries no config state until
  // its first cycle) falls back to the gray unknown badge.
  const config = ({
    in_sync: {
      color: 'green',
      Icon: IconCheck,
      label: t('nodes.configSync.in_sync'),
    },
    drift_pending: {
      color: 'orange',
      Icon: IconHourglass,
      label: t('nodes.configSync.drift_pending'),
    },
    drift: {
      color: 'red',
      Icon: IconWarning,
      label: t('nodes.configSync.drift'),
    },
    too_large: {
      color: 'gray',
      Icon: IconWarning,
      label: t('nodes.configSync.too_large'),
    },
    na: {
      color: 'gray',
      Icon: IconDash,
      label: t('nodes.configSync.na'),
    },
    unknown: {
      color: 'gray',
      Icon: IconUnknown,
      label: t('nodes.configSync.unknown'),
    },
  } as const)[state] ?? {
    color: 'gray',
    Icon: IconUnknown,
    label: t('nodes.configSync.unknown'),
  };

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

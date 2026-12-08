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

import { Badge, Text, Tooltip } from '@mantine/core';
import { useTranslation } from 'react-i18next';

import type { AdminApiState } from '@/apis/nodes';

type Props = {
  /** Absent before the first check. */
  state?: AdminApiState;
};

/** How the Admin API of a server of a standard cluster is, and what that means. */
export const AdminApiBadge = ({ state }: Props) => {
  const { t } = useTranslation();

  if (state === 'not_configured') {
    return (
      <Text size="sm" c="dimmed">
        —
      </Text>
    );
  }

  // Before the first check, or a state a newer backend names.
  const unknown = { color: 'gray', label: t('nodes.status.unknown'), hint: '' };
  const config = state ? ({
    up: { color: 'green', label: t('nodes.adminApi.up'), hint: t('nodes.adminApi.upHint') },
    down: { color: 'red', label: t('nodes.adminApi.down'), hint: t('nodes.adminApi.downHint') },
    key_refused: {
      color: 'red',
      label: t('nodes.adminApi.keyRefused'),
      hint: t('nodes.adminApi.keyRefusedHint'),
    },
    not_verified: {
      color: 'orange',
      label: t('nodes.adminApi.notVerified'),
      hint: t('nodes.adminApi.notVerifiedHint'),
    },
    different: {
      color: 'red',
      label: t('nodes.adminApi.different'),
      hint: t('nodes.adminApi.differentHint'),
    },
  }[state] ?? unknown) : unknown;

  return (
    <Tooltip label={config.hint} disabled={!config.hint} multiline w={300}>
      <Badge color={config.color} variant="light">
        {config.label}
      </Badge>
    </Tooltip>
  );
};

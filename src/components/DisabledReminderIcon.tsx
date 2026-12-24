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

import type { InstanceNodeHealth } from '@/apis/instances';
import IconWarning from '~icons/material-symbols/warning-outline';

/**
 * A warning when at least one node has been disabled past
 * NODE_DISABLED_REMINDER_DAYS, as the server computes it (spec v3.0 §3.1,
 * §6.2), so a node forgotten in maintenance stands out. An icon and a
 * sentence, never the colour alone.
 */
export const DisabledReminderIcon = ({ nodes }: { nodes?: InstanceNodeHealth[] }) => {
  const { t } = useTranslation();
  if (!nodes?.some((node) => node.disabled_reminder)) {
    return null;
  }
  return (
    <Tooltip label={t('nodes.instance.disabledReminder')} multiline w={280} withArrow>
      <ThemeIcon
        data-testid="instance-disabled-reminder"
        role="img"
        aria-label={t('nodes.instance.disabledReminder')}
        size="sm"
        variant="light"
        color="orange"
      >
        <IconWarning />
      </ThemeIcon>
    </Tooltip>
  );
};

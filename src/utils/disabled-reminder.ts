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
import dayjs from 'dayjs';
import type { TFunction } from 'i18next';

/**
 * "Disabled for 8 days", counted from the date a node was disabled (spec v3.1
 * §6: in i18n plurals). en holds `disabledReminder_one` and `_other`, which
 * i18next picks from `count`; `locale-keys.test.ts` holds every language to
 * the forms its grammar has.
 */
export const disabledForText = (t: TFunction, disabledAt?: string | null): string => {
  const count = disabledAt ? dayjs().diff(dayjs(disabledAt), 'day') : 0;
  // eslint-disable-next-line i18n/no-unknown-key -- a plural family: the rule reads plurals as nested keys, i18next as `_one` / `_other` suffixes
  return t('nodes.drawer.disabledReminder', { count });
};

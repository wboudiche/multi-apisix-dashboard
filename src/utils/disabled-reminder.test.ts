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
import i18n from 'i18next';
import { beforeAll, describe, expect, it } from 'vitest';

import en from '@/locales/en/common.json';

import { disabledForText } from './disabled-reminder';

describe('disabledForText', () => {
  beforeAll(async () => {
    await i18n.init({ lng: 'en', resources: { en: { common: en } }, defaultNS: 'common' });
  });

  const daysAgo = (days: number) => dayjs().subtract(days, 'day').toISOString();

  it('says one day in the singular', () => {
    expect(disabledForText(i18n.t, daysAgo(1))).toBe('Disabled for 1 day');
  });

  it('says several days in the plural', () => {
    expect(disabledForText(i18n.t, daysAgo(8))).toBe('Disabled for 8 days');
  });

  it('counts no day without a date', () => {
    expect(disabledForText(i18n.t, null)).toBe('Disabled for 0 days');
  });
});

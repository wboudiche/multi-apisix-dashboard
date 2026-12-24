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

import type { TFunction } from 'i18next';

/**
 * What is wrong with an address given to a node, null when nothing is. An
 * empty one is for the caller to judge.
 */
export const nodeUrlError = (t: TFunction, value: string | undefined): string | null => {
  if (!value?.trim()) return null;
  try {
    const url = new URL(value);
    if (!['http:', 'https:'].includes(url.protocol)) return t('form.error.invalidUrl');
    if (url.username || url.password) return t('nodes.form.noCredentialsInUrl');
  } catch {
    return t('form.error.invalidUrl');
  }
  return null;
};

/** Whether two addresses are spelled alike, a trailing slash or case aside. */
export const sameAddress = (a: string | undefined, b: string | undefined): boolean => {
  const normal = (url: string | undefined) => (url ?? '').trim().replace(/\/+$/, '').toLowerCase();
  return normal(a) !== '' && normal(a) === normal(b);
};

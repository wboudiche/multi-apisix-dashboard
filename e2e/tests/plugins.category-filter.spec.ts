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
import { consumersPom } from '@e2e/pom/consumers';
import { randomId } from '@e2e/utils/common';
import { e2eReq } from '@e2e/utils/req';
import { test } from '@e2e/utils/test';
import { expect } from '@playwright/test';

import { API_CONSUMERS } from '@/config/constant';

/**
 * #480: the plugins of one category at a time, in the plugin picker and in
 * the list of plugins a resource has.
 */

const username = randomId('e2e_plugin_cat').replace(/-/g, '_');

test.beforeAll(async () => {
  await e2eReq.put(API_CONSUMERS, {
    username,
    plugins: {
      'limit-count': { count: 10, time_window: 60, rejected_code: 429 },
      'key-auth': { key: `${username}-key` },
      'jwt-auth': { key: `${username}-jwt`, secret: 'a-secret-of-32-characters-at-least' },
    },
  });
});

test.afterAll(async () => {
  await e2eReq.delete(`${API_CONSUMERS}/${username}`).catch(() => null);
});

test('shows the plugins of one category in the list a consumer has', async ({ page }) => {
  await consumersPom.toIndex(page);
  await page.getByRole('row', { name: username }).getByRole('button', { name: 'Configure' }).click();

  const filter = page.getByRole('radiogroup', { name: 'Filter by category' });
  await expect(filter.getByText('All (3)')).toBeVisible();
  await expect(page.getByTestId('plugin-limit-count')).toBeVisible();

  await filter.getByText('Authentication (2)').click();
  await expect(page.getByTestId('plugin-key-auth')).toBeVisible();
  await expect(page.getByTestId('plugin-jwt-auth')).toBeVisible();
  await expect(page.getByTestId('plugin-limit-count')).toBeHidden();

  await filter.getByText('All (3)').click();
  await expect(page.getByTestId('plugin-limit-count')).toBeVisible();
});

test('shows the plugins of one category in the picker', async ({ page }) => {
  await consumersPom.toIndex(page);
  await page.getByRole('row', { name: username }).getByRole('button', { name: 'Configure' }).click();
  await page.getByRole('button', { name: 'Edit' }).click();
  await page.getByRole('button', { name: 'Select Plugins' }).click();

  const drawer = page.getByRole('dialog', { name: 'Select Plugins' });
  const filter = drawer.getByRole('radiogroup', { name: 'Filter by category' });
  await filter.getByText(/^Security \(\d+\)$/).click();
  await expect(drawer.getByTestId('plugin-cors')).toBeVisible();
  await expect(drawer.getByTestId('plugin-basic-auth')).toBeHidden();

  // The categories offered follow the search.
  await drawer.getByPlaceholder('Search').fill('auth');
  await expect(filter.getByText(/^Security/)).toBeHidden();
  await expect(drawer.getByTestId('plugin-basic-auth')).toBeVisible();
});

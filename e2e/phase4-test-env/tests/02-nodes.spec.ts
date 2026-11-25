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
import { expect, type Page, test } from '@playwright/test';

/**
 * Test Suite 2: Add Data Plane Node to Decoupled Instance
 *
 * Creates 1 data plane node and attaches it to the decoupled instance created
 * by suite 1.
 * Architecture: 1 standard instance + 1 decoupled CP + 1 data plane node.
 */

const instanceRow = (page: Page, name: string) =>
  page.locator('tbody tr').filter({ hasText: name });

// The nodes page is reached the way an operator reaches it: through the
// "Manage nodes" action on the decoupled instance's row.
const openNodesPage = async (page: Page) => {
  await page.goto('/ui/instances');
  await instanceRow(page, 'decoupled-cp').getByRole('button', { name: 'Manage nodes' }).click();
  await expect(page).toHaveURL(/\/instances\/[^/]+\/nodes/);
  await expect(page.getByRole('heading', { name: 'Data Plane Nodes' })).toBeVisible({ timeout: 5000 });
};

test.describe.serial('Phase 4 - Test 2: Add Nodes', () => {
  test('should navigate to decoupled instance nodes page', async ({ page }) => {
    await openNodesPage(page);
    await expect(page.getByRole('button', { name: 'Add Node' })).toBeVisible();
  });

  test('should create data plane node', async ({ page }) => {
    await openNodesPage(page);

    await page.getByRole('button', { name: 'Add Node' }).click();

    await page.getByPlaceholder('e.g., DP Node 1').fill('node-1');
    await page.getByPlaceholder('Optional description').fill('Data plane node #1 for E2E tests');
    // Where the node's Control API answers (published by phase4-apisix-node-1).
    await page.locator('input[placeholder*="9090"]').fill('http://localhost:9091');

    await page.getByRole('button', { name: 'Create', exact: true }).click();

    await expect(page.getByText('node-1', { exact: true })).toBeVisible({ timeout: 10000 });
  });

  test('should display the node with correct Control API URL', async ({ page }) => {
    await openNodesPage(page);

    await expect(page.getByText('node-1', { exact: true })).toBeVisible();
    await expect(page.getByText('http://localhost:9091')).toBeVisible();
  });

  test('should show node count on instance row', async ({ page }) => {
    await page.goto('/ui/instances');

    // The cluster summary reads "<healthy>/<active> nodes".
    await expect(instanceRow(page, 'decoupled-cp').getByText(/\d+\/1 nodes/)).toBeVisible({
      timeout: 10000,
    });
  });
});

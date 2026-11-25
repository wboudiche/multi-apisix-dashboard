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
 * Test Suite 1: Add APISIX Instances to Dashboard
 *
 * Creates the standard instance and the decoupled instance (the control plane
 * the data plane node is attached to in suite 2).
 * Architecture: 1 etcd + 1 standard APISIX + 1 decoupled data plane node.
 *
 * Authentication is handled by global-setup.ts and storageState.
 */

// The APISIX default admin key, which the test gateways are configured with.
const ADMIN_KEY = 'edd1c9f034335f136f87ad84b625c8f1';

const instanceRow = (page: Page, name: string) =>
  page.locator('tbody tr').filter({ hasText: name });

const openAddInstance = async (page: Page) => {
  await page.goto('/ui/instances');
  await page.getByRole('button', { name: 'Add instance' }).click();
  await expect(page.getByText('Add New Instance')).toBeVisible();
};

const fillInstanceForm = async (page: Page, name: string, description: string) => {
  await page.locator('input[placeholder*="Production Cluster"]').fill(name);
  await page.locator('textarea[placeholder*="Main production"]').fill(description);
  await page.locator('input[placeholder*="localhost:9180"]').fill('http://localhost:9180');
  await page.locator('input[placeholder="Enter admin key"]').fill(ADMIN_KEY);
  await page.locator('input[placeholder*="localhost:9080"]').fill('http://localhost:9080');
};

test.describe.serial('Phase 4 - Test 1: Add Instances', () => {
  test('should create standard instance #1', async ({ page }) => {
    await openAddInstance(page);
    await fillInstanceForm(page, 'standard-1', 'Standard APISIX instance #1 for E2E tests');

    // The deployment type defaults to Standard.
    await expect(page.getByText('Standard').first()).toBeVisible();

    await page.getByRole('button', { name: 'Create Instance' }).last().click();

    // The modal closes on success, and the instance is listed.
    await expect(page.getByText('Add New Instance')).toBeHidden({ timeout: 15000 });
    const row = instanceRow(page, 'standard-1');
    await expect(row).toBeVisible({ timeout: 15000 });
    await expect(row.locator('td').filter({ hasText: 'standard' }).first()).toBeVisible();
  });

  test('should create decoupled instance (for node management)', async ({ page }) => {
    await openAddInstance(page);

    // Decoupled: this instance stands for the control plane that manages the
    // data plane node (phase4-apisix-node-1).
    await page
      .locator('text=Deployment Type')
      .locator('..')
      .locator('input, button')
      .first()
      .click();
    await page.getByRole('option', { name: 'Decoupled' }).click();

    await fillInstanceForm(page, 'decoupled-cp', 'Decoupled control plane to manage data plane nodes');
    await page.getByRole('button', { name: 'Create Instance' }).last().click();

    // standard-1 already points at the same Admin API URL, so the form asks
    // for confirmation of the duplicate.
    await page.getByRole('button', { name: 'Save anyway' }).click();

    await expect(instanceRow(page, 'decoupled-cp')).toBeVisible({ timeout: 15000 });
  });

  test('should show both instances in the list', async ({ page }) => {
    await page.goto('/ui/instances');

    const rows = page.locator('tbody tr');
    await expect(rows).toHaveCount(2, { timeout: 5000 });
    await expect(instanceRow(page, 'standard-1')).toBeVisible();
    await expect(instanceRow(page, 'decoupled-cp')).toBeVisible();
  });
});

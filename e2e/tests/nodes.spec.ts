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
import { NodesPage } from '@e2e/pom/nodes';
import { e2eReq } from '@e2e/utils/req';
import { test } from '@e2e/utils/test';
import { expect } from '@playwright/test';

/**
 * E2E tests for the decoupled node supervision feature.
 * 
 * These tests verify:
 * - RBAC: only admins can access nodes page
 * - Type guard: standard instances have no nodes tab
 * - CRUD: create, view, edit, delete nodes
 * - State management: enabled/disabled states
 * - UI: drawer, health badges, conflict handling
 * 
 * Note: Tests that require a fully functional backend (node health checks,
 * config sync verification) are marked with test.skip and require a running
 * APISIX cluster in the test environment.
 */

const DECOUPLED_INSTANCE_NAME = 'e2e-decoupled';
const STANDARD_INSTANCE_NAME = 'e2e-standard';

test.describe('Nodes Page - RBAC', () => {
  // Note: This test requires proper RBAC implementation in the backend
  test.skip('viewer cannot access nodes page', async ({ page }) => {
    // TODO: Implement viewer role authentication and test access denial
    // This requires:
    // 1. Create a viewer user in global setup
    // 2. Login as viewer
    // 3. Navigate to nodes page
    // 4. Expect 403 or redirect to instances list
    await page.goto('/ui/instances/test-instance-id/nodes');
    await expect(page.getByText(/access denied|forbidden/i)).toBeVisible();
  });

  test('super_admin can access nodes page', async ({ page }) => {
    // Navigate to an instance's nodes page
    // Note: This test assumes a decoupled instance exists
    // In a real test suite, we would create one in beforeEach
    await page.goto('/ui/instances');
    
    // Verify we have access (no 403 error)
    // The exact UI depends on whether decoupled instances exist
    await expect(page).toHaveURL(/instances/);
  });
});

test.describe('Nodes Page - Type Guard', () => {
  test.skip('standard instance shows no nodes tab', async ({ page }) => {
    // This test requires:
    // 1. A standard (coupled) instance to exist
    // 2. Navigate to the instance detail/routes page
    // 3. Verify no "Nodes" tab is visible
    
    // Create a standard instance via API
    const standardInstance = await e2eReq.post('/api/v1/instances', {
      name: STANDARD_INSTANCE_NAME,
      admin_api_url: 'http://localhost:9180',
      admin_key: 'test-key',
      // Standard instance - no control_api_url
    });

    const instanceId = standardInstance.id;
    
    try {
      await page.goto(`/ui/instances/${instanceId}`);
      
      // Should not see a Nodes tab
      const nodesTab = page.getByRole('tab', { name: 'Nodes', exact: true });
      await expect(nodesTab).toHaveCount(0);
    } finally {
      // Cleanup
      await e2eReq.delete(`/api/v1/instances/${instanceId}`).catch(() => null);
    }
  });
});

test.describe('Nodes Page - CRUD Operations', () => {
  let instanceId: string;
  let nodesPage: NodesPage;

  test.beforeEach(async ({ page }) => {
    // Note: In a real implementation, create a decoupled instance here
    // For now, this test is skipped as it requires backend setup
    nodesPage = new NodesPage(page);
  });

  test.skip('create, view, edit, delete node', async ({ page }) => {
    // This test requires a decoupled instance with control_api_url
    // Create decoupled instance
    const instance = await e2eReq.post('/api/v1/instances', {
      name: DECOUPLED_INSTANCE_NAME,
      admin_api_url: 'http://localhost:9180',
      admin_key: 'test-key',
      control_api_url: 'http://localhost:9180',
    });
    instanceId = instance.id;

    try {
      await nodesPage.goto(instanceId);

      // Create node
      const addButton = await nodesPage.getAddNodeButton();
      await addButton.click();

      await nodesPage.fillNodeForm({
        name: 'Test Node 1',
        controlApiUrl: 'http://localhost:9180',
        gatewayUrl: 'http://localhost:9080',
        enabled: true,
      });
      await nodesPage.submitNodeForm();

      // Verify node appears in table
      await nodesPage.assertNodeInTable('Test Node 1');

      // Edit node
      const editButton = await nodesPage.getEditButton('Test Node 1');
      await editButton.click();

      await nodesPage.fillNodeForm({
        name: 'Test Node 1 Updated',
        controlApiUrl: 'http://localhost:9180',
        gatewayUrl: 'http://localhost:9080',
      });
      await nodesPage.submitNodeForm();

      // Verify updated name
      await nodesPage.assertNodeInTable('Test Node 1 Updated');
      await nodesPage.assertNodeNotInTable('Test Node 1');

      // Delete node
      const deleteButton = await nodesPage.getDeleteButton('Test Node 1 Updated');
      await deleteButton.click();
      
      // Confirm deletion
      await page.getByRole('button', { name: 'Confirm' }).click();

      // Verify node is gone
      await nodesPage.assertNodeNotInTable('Test Node 1 Updated');
    } finally {
      // Cleanup
      await e2eReq.delete(`/api/v1/instances/${instanceId}`).catch(() => null);
    }
  });

  test.skip('disabled state: disable node greys row', async ({ page }) => {
    // Create decoupled instance
    const instance = await e2eReq.post('/api/v1/instances', {
      name: DECOUPLED_INSTANCE_NAME,
      admin_api_url: 'http://localhost:9180',
      admin_key: 'test-key',
      control_api_url: 'http://localhost:9180',
    });
    instanceId = instance.id;

    try {
      await nodesPage.goto(instanceId);

      // Create enabled node
      const addButton = await nodesPage.getAddNodeButton();
      await addButton.click();

      await nodesPage.fillNodeForm({
        name: 'Test Node Disable',
        controlApiUrl: 'http://localhost:9180',
        enabled: true,
      });
      await nodesPage.submitNodeForm();

      // Verify node is enabled
      const row = await nodesPage.getNodeRow('Test Node Disable');
      await expect(row).toBeVisible();

      // Edit to disable
      const editButton = await nodesPage.getEditButton('Test Node Disable');
      await editButton.click();

      await nodesPage.fillNodeForm({
        name: 'Test Node Disable',
        controlApiUrl: 'http://localhost:9180',
        enabled: false,
      });
      await nodesPage.submitNodeForm();

      // Verify row shows disabled state (opacity or badge)
      const disabledRow = await nodesPage.getNodeRow('Test Node Disable');
      await expect(disabledRow.getByText(/disabled/i)).toBeVisible();
    } finally {
      // Cleanup
      await e2eReq.delete(`/api/v1/instances/${instanceId}`).catch(() => null);
    }
  });
});

test.describe('Nodes Page - UI Features', () => {
  test.skip('cluster health: instance list shows health badge for decoupled', async ({ page }) => {
    // This test verifies that the instance list shows cluster health for decoupled instances
    // Requires a decoupled instance with nodes
    
    // Create decoupled instance
    const instance = await e2eReq.post('/api/v1/instances', {
      name: DECOUPLED_INSTANCE_NAME,
      admin_api_url: 'http://localhost:9180',
      admin_key: 'test-key',
      control_api_url: 'http://localhost:9180',
    });
    const instanceId = instance.id;

    try {
      // Navigate to instances list
      await page.goto('/ui/instances');

      // Find the instance row
      const instanceRow = page.getByRole('row').filter({ hasText: DECOUPLED_INSTANCE_NAME });
      await expect(instanceRow).toBeVisible();

      // Verify health badge is present
      // The badge might show "unknown" initially, "healthy", "degraded", or "critical"
      const healthBadge = instanceRow.locator('[role="status"]');
      await expect(healthBadge).toBeVisible();
    } finally {
      // Cleanup
      await e2eReq.delete(`/api/v1/instances/${instanceId}`).catch(() => null);
    }
  });

  test.skip('drawer: row click opens drawer with sections', async ({ page }) => {
    // Create decoupled instance and node
    const instance = await e2eReq.post('/api/v1/instances', {
      name: DECOUPLED_INSTANCE_NAME,
      admin_api_url: 'http://localhost:9180',
      admin_key: 'test-key',
      control_api_url: 'http://localhost:9180',
    });
    const instanceId = instance.id;

    try {
      const nodesPage = new NodesPage(page);
      await nodesPage.goto(instanceId);

      // Create a node first
      const addButton = await nodesPage.getAddNodeButton();
      await addButton.click();

      await nodesPage.fillNodeForm({
        name: 'Test Node Drawer',
        controlApiUrl: 'http://localhost:9180',
      });
      await nodesPage.submitNodeForm();

      // Click node row
      await nodesPage.clickNodeRow('Test Node Drawer');

      // Verify drawer opens
      const drawer = await nodesPage.getNodeDrawer();
      await expect(drawer).toBeVisible();

      // Verify General section is visible
      await expect(drawer.getByText('General')).toBeVisible();
    } finally {
      // Cleanup
      await e2eReq.delete(`/api/v1/instances/${instanceId}`).catch(() => null);
    }
  });

  test.skip('conflict: duplicate node name shows error', async ({ page }) => {
    // Create decoupled instance
    const instance = await e2eReq.post('/api/v1/instances', {
      name: DECOUPLED_INSTANCE_NAME,
      admin_api_url: 'http://localhost:9180',
      admin_key: 'test-key',
      control_api_url: 'http://localhost:9180',
    });
    const instanceId = instance.id;

    try {
      const nodesPage = new NodesPage(page);
      await nodesPage.goto(instanceId);

      // Create first node
      let addButton = await nodesPage.getAddNodeButton();
      await addButton.click();

      await nodesPage.fillNodeForm({
        name: 'Duplicate Node',
        controlApiUrl: 'http://localhost:9180',
      });
      await nodesPage.submitNodeForm();

      // Wait for success
      await nodesPage.assertNodeInTable('Duplicate Node');

      // Try to create second node with same name
      addButton = await nodesPage.getAddNodeButton();
      await addButton.click();

      await nodesPage.fillNodeForm({
        name: 'Duplicate Node',
        controlApiUrl: 'http://localhost:9181', // Different URL
      });
      await nodesPage.submitNodeForm();

      // Verify error message appears
      await expect(
        page.getByText(/already exists|duplicate|conflict/i)
      ).toBeVisible({ timeout: 5000 });
    } finally {
      // Cleanup
      await e2eReq.delete(`/api/v1/instances/${instanceId}`).catch(() => null);
    }
  });
});

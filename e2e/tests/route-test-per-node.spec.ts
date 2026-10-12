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
import { randomId } from '@e2e/utils/common';
import { getFixtures } from '@e2e/utils/fixtures';
import { e2eReq } from '@e2e/utils/req';
import { test } from '@e2e/utils/test';
import { uiGoto } from '@e2e/utils/ui';
import { expect, type Page } from '@playwright/test';

import { API_ROUTES } from '@/config/constant';

import type { NodeWithStatus } from '@/apis/nodes';
import type { RouteTestMultiResponse } from '@/apis/route-test';

const ROUTE_ID = randomId('e2e-route-test-per-node');
const ROUTE_PATH = `/${ROUTE_ID}`;

const toEtcdVersion = {
  plugins: { 'proxy-rewrite': { uri: '/version' } },
  upstream: { type: 'roundrobin', nodes: { 'etcd:2379': 1 } },
};

test.beforeAll(async () => {
  await e2eReq.put(`${API_ROUTES}/${ROUTE_ID}`, {
    name: ROUTE_ID,
    uri: ROUTE_PATH,
    methods: ['GET', 'POST'],
    ...toEtcdVersion,
  });
});

test.afterAll(async () => {
  await e2eReq.delete(`${API_ROUTES}/${ROUTE_ID}`).catch(() => null);
});

const openDrawer = async (page: Page, routeId = ROUTE_ID) => {
  await uiGoto(page, '/routes/detail/$id', { id: routeId });
  await page.getByRole('button', { name: 'Test Route' }).click();
  const drawer = page.getByRole('dialog');
  await expect(drawer.getByRole('button', { name: 'Send', exact: true })).toBeVisible();
  return drawer;
};

const mockNodes = (page: Page, nodes: Partial<NodeWithStatus>[]) => {
  const fx = getFixtures();
  page.route('**/api/v1/nodes**', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        nodes: nodes.map((n) => ({
          id: n.id ?? 'n1',
          instance_id: n.instance_id ?? fx.localInstanceId,
          name: n.name ?? 'node-1',
          description: n.description ?? '',
          control_api_url: n.control_api_url ?? 'http://node1:9180',
          gateway_url: n.gateway_url ?? '',
          enabled: n.enabled ?? true,
          disabled_at: n.disabled_at ?? null,
          created_at: n.created_at ?? new Date().toISOString(),
          updated_at: n.updated_at ?? new Date().toISOString(),
          status: n.status ?? {},
        })),
      }),
    });
  });
};

const mockTestRoute = (page: Page, response: RouteTestMultiResponse) => {
  page.route('**/api/v1/test-route', async (route) => {
    if (route.request().method() === 'POST') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(response),
      });
    } else {
      await route.continue();
    }
  });
};

test.describe('Route Test per Node', () => {
  test('shows target selector when instance has testable nodes', async ({ page }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: 'http://node1:9080', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: 'http://node2:9080', enabled: true },
    ]);

    const drawer = await openDrawer(page);

    // Assert the target selector is visible
    await expect(drawer.getByText('form.routeTest.targetSelector.label')).toBeVisible();

    // Assert 3 radio options are visible
    await expect(
      drawer.getByRole('radio', { name: /Instance Gateway|form\.routeTest\.targetSelector\.instanceGateway/i })
    ).toBeVisible();
    await expect(
      drawer.getByRole('radio', { name: /Specific Node|form\.routeTest\.targetSelector\.specificNode/i })
    ).toBeVisible();
    await expect(
      drawer.getByRole('radio', { name: /All Nodes|form\.routeTest\.targetSelector\.allNodes/i })
    ).toBeVisible();
  });

  test('does not show target selector when no nodes have gateway_url', async ({ page }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: '', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: '', enabled: true },
    ]);

    const drawer = await openDrawer(page);

    // Assert target selector is NOT visible
    await expect(drawer.getByText('form.routeTest.targetSelector.label')).toHaveCount(0);
  });

  test('selecting Specific Node shows node dropdown', async ({ page }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: 'http://node1:9080', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: 'http://node2:9080', enabled: true },
    ]);

    const drawer = await openDrawer(page);

    // Click 'Specific Node' radio
    const specificNodeRadio = drawer.getByRole('radio', {
      name: /Specific Node|form\.routeTest\.targetSelector\.specificNode/i,
    });
    await specificNodeRadio.click();

    // Assert the node dropdown/select is visible
    await expect(
      drawer.getByPlaceholder(/Select|form\.routeTest\.targetSelector\.selectNode/i)
    ).toBeVisible();
  });

  test('All Nodes option is disabled for POST method', async ({ page }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: 'http://node1:9080', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: 'http://node2:9080', enabled: true },
    ]);

    const drawer = await openDrawer(page);

    // Set method to POST
    const methodInput = drawer.getByRole('textbox', { name: 'HTTP Methods' });
    await methodInput.click();
    await page.getByRole('option', { name: 'POST' }).click();

    // Assert 'All Nodes' radio is disabled
    const allNodesRadio = drawer.getByRole('radio', {
      name: /All Nodes|form\.routeTest\.targetSelector\.allNodes/i,
    });
    await expect(allNodesRadio).toBeDisabled();
  });

  test('tests route on specific node and shows results table', async ({ page }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: 'http://node1:9080', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: 'http://node2:9080', enabled: true },
    ]);

    mockTestRoute(page, {
      results: [
        {
          target: 'node',
          node_id: 'n1',
          node_name: 'node-1',
          status: 200,
          status_text: 'OK',
          headers: {},
          body: 'OK',
          duration_ms: 42,
        },
      ],
    });

    const drawer = await openDrawer(page);

    // Select 'Specific Node'
    await drawer
      .getByRole('radio', { name: /Specific Node|form\.routeTest\.targetSelector\.specificNode/i })
      .click();

    // Pick 'node-1'
    const nodeSelect = drawer.getByPlaceholder(/Select|form\.routeTest\.targetSelector\.selectNode/i);
    await nodeSelect.click();
    await page.getByRole('option', { name: 'node-1' }).click();

    // Click Send
    await drawer.getByRole('button', { name: 'Send', exact: true }).click();

    // Assert results table is visible with 1 row
    await expect(drawer.getByRole('table')).toBeVisible({ timeout: 10000 });
    const tableRows = drawer.getByRole('row');
    // Including header row, should have 2 rows total
    await expect(tableRows).toHaveCount(2);

    // Assert status 200 badge visible
    await expect(drawer.getByRole('cell').filter({ hasText: '200' })).toBeVisible();

    // Assert no divergence banner (only 1 result)
    await expect(drawer.getByText(/divergence|Divergence/i)).toHaveCount(0);
  });

  test('tests route on all nodes and shows divergence banner when statuses differ', async ({
    page,
  }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: 'http://node1:9080', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: 'http://node2:9080', enabled: true },
    ]);

    mockTestRoute(page, {
      results: [
        {
          target: 'node',
          node_id: 'n1',
          node_name: 'node-1',
          status: 200,
          status_text: 'OK',
          headers: {},
          body: 'OK',
          duration_ms: 42,
        },
        {
          target: 'node',
          node_id: 'n2',
          node_name: 'node-2',
          status: 503,
          status_text: 'Service Unavailable',
          headers: {},
          body: '',
          duration_ms: 15,
        },
      ],
    });

    const drawer = await openDrawer(page);

    // Select 'All Nodes' (GET method by default)
    await drawer
      .getByRole('radio', { name: /All Nodes|form\.routeTest\.targetSelector\.allNodes/i })
      .click();

    // Click Send
    await drawer.getByRole('button', { name: 'Send', exact: true }).click();

    // Assert results table has 2 rows (plus header)
    await expect(drawer.getByRole('table')).toBeVisible({ timeout: 10000 });
    const tableRows = drawer.getByRole('row');
    await expect(tableRows).toHaveCount(3);

    // Assert divergence banner is visible
    await expect(
      drawer.getByText(/divergence|Divergence|form\.routeTest\.results\.divergence/i)
    ).toBeVisible();
  });

  test('divergence banner absent when all nodes return same status', async ({ page }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: 'http://node1:9080', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: 'http://node2:9080', enabled: true },
    ]);

    mockTestRoute(page, {
      results: [
        {
          target: 'node',
          node_id: 'n1',
          node_name: 'node-1',
          status: 200,
          status_text: 'OK',
          headers: {},
          body: 'OK1',
          duration_ms: 42,
        },
        {
          target: 'node',
          node_id: 'n2',
          node_name: 'node-2',
          status: 200,
          status_text: 'OK',
          headers: {},
          body: 'OK2',
          duration_ms: 38,
        },
      ],
    });

    const drawer = await openDrawer(page);

    // Select 'All Nodes'
    await drawer
      .getByRole('radio', { name: /All Nodes|form\.routeTest\.targetSelector\.allNodes/i })
      .click();

    // Click Send
    await drawer.getByRole('button', { name: 'Send', exact: true }).click();

    // Wait for results
    await expect(drawer.getByRole('table')).toBeVisible({ timeout: 10000 });

    // Assert divergence banner is NOT visible
    await expect(
      drawer.getByText(/divergence|Divergence|form\.routeTest\.results\.divergence/i)
    ).toHaveCount(0);
  });

  test('shows error badge for skipped node', async ({ page }) => {
    mockNodes(page, [
      { id: 'n1', name: 'node-1', gateway_url: 'http://node1:9080', enabled: true },
      { id: 'n2', name: 'node-2', gateway_url: 'http://node2:9080', enabled: false },
    ]);

    mockTestRoute(page, {
      results: [
        {
          target: 'node',
          node_id: 'n1',
          node_name: 'node-1',
          status: 200,
          status_text: 'OK',
          headers: {},
          body: 'OK',
          duration_ms: 42,
        },
        {
          target: 'node',
          node_id: 'n2',
          node_name: 'node-2',
          status: 0,
          status_text: '',
          headers: {},
          body: '',
          duration_ms: 0,
          skipped_reason: 'node_disabled',
        },
      ],
    });

    const drawer = await openDrawer(page);

    // Select 'All Nodes'
    await drawer
      .getByRole('radio', { name: /All Nodes|form\.routeTest\.targetSelector\.allNodes/i })
      .click();

    // Click Send
    await drawer.getByRole('button', { name: 'Send', exact: true }).click();

    // Wait for results
    await expect(drawer.getByRole('table')).toBeVisible({ timeout: 10000 });

    // Assert a 'Skipped' badge is visible in the results table
    await expect(
      drawer.getByRole('cell').filter({ hasText: /Skipped|form\.routeTest\.results\.skipped/i })
    ).toBeVisible();
  });
});

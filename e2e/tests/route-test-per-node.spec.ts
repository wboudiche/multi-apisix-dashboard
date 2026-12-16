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
import { permission } from '@e2e/pom/permission';
import { randomId } from '@e2e/utils/common';
import { getFixtures } from '@e2e/utils/fixtures';
import { e2eReq } from '@e2e/utils/req';
import { test } from '@e2e/utils/test';
import { uiCell, uiGoto } from '@e2e/utils/ui';
import { i18n } from '@e2e/utils/ui/i18n';
import { expect, type Locator, type Page } from '@playwright/test';

import type { ClusterNode, InstanceCluster } from '@/apis/cluster';
import type { RouteTestRequest, RouteTestResultItem } from '@/apis/route-test';
import { API_ROUTES } from '@/config/constant';

/**
 * The Test Route drawer, aimed at one node of the instance or at all of them.
 *
 * The nodes and the answers are written here rather than real: what one node
 * answers and another does not is the whole subject, and the e2e stack has one
 * gateway per instance. What the backend does with each target is held by its
 * own tests (route_test_handler_test.go).
 */
const ROUTE_ID = randomId('e2e-route-test-per-node');
// Owned by dev_user's team: a developer opens no other.
const DEV_ROUTE_ID = randomId('e2e-route-test-per-node-dev');

const target = (key: 'label' | 'instanceGateway' | 'specificNode' | 'selectNode') =>
  i18n.t(`form.routeTest.targetSelector.${key}`);
const allNodes = (count: number) => i18n.t('form.routeTest.targetSelector.allNodes', { count });

test.beforeAll(async () => {
  const route = (id: string) => ({
    name: id,
    uri: `/${id}`,
    methods: ['GET', 'POST'],
    upstream: { type: 'roundrobin', nodes: { 'etcd:2379': 1 } },
  });
  await e2eReq.put(`${API_ROUTES}/${ROUTE_ID}`, route(ROUTE_ID));
  await e2eReq.put(`${API_ROUTES}/${DEV_ROUTE_ID}`, route(DEV_ROUTE_ID), {
    headers: { 'X-Team-ID': getFixtures().backendTeamId },
  });
});

test.afterAll(async () => {
  for (const id of [ROUTE_ID, DEV_ROUTE_ID]) {
    await e2eReq.delete(`${API_ROUTES}/${id}`).catch(() => null);
  }
});

const node = (id: string, over: Partial<ClusterNode> = {}): ClusterNode => ({
  id,
  name: `node-${id}`,
  enabled: true,
  state: 'healthy',
  gateway_state: 'up',
  control_reachable: true,
  config_state: 'in_sync',
  plugins_state: 'same',
  disabled_at: null,
  disabled_reminder: false,
  has_gateway: true,
  ...over,
});

/** The instance has these nodes, whatever it really has. */
const withNodes = (page: Page, nodes: ClusterNode[], over: Partial<InstanceCluster> = {}) =>
  page.route('**/api/v1/instances/*/cluster', (route) =>
    route.fulfill({
      json: {
        instance_id: getFixtures().localInstanceId,
        type: 'standard',
        has_gateway: true,
        cluster_health: 'healthy',
        nodes_active_count: nodes.length,
        node_disabled_count: 0,
        nodes_healthy: nodes.length,
        nodes_degraded: 0,
        nodes_unreachable: 0,
        nodes_unknown: 0,
        nodes,
        ...over,
      } satisfies InstanceCluster,
    })
  );

const result = (id: string, over: Partial<RouteTestResultItem> = {}): RouteTestResultItem => ({
  target: 'node',
  node_id: id,
  node_name: `node-${id}`,
  status: 200,
  status_text: 'OK',
  headers: {},
  body: `answered by ${id}`,
  duration_ms: 12,
  ...over,
});

/** The route test answers with these results. Gives back what it was asked. */
const answering = async (page: Page, results: RouteTestResultItem[]) => {
  const asked: RouteTestRequest[] = [];
  await page.route('**/api/v1/test-route', (route) => {
    asked.push(route.request().postDataJSON() as RouteTestRequest);
    return route.fulfill({ json: { results } });
  });
  return asked;
};

const openDrawer = async (page: Page, routeId = ROUTE_ID) => {
  await uiGoto(page, '/routes/detail/$id', { id: routeId });
  await page.getByRole('button', { name: i18n.t('form.routeTest.title') }).click();
  const drawer = page.getByRole('dialog');
  await expect(sendBtn(drawer)).toBeVisible();
  return drawer;
};

const sendBtn = (drawer: Locator) =>
  drawer.getByRole('button', { name: i18n.t('form.routeTest.send'), exact: true });

const radio = (drawer: Locator, name: string) => drawer.getByRole('radio', { name });

/** The rows of the results, without the one that names the columns. */
const resultRow = (drawer: Locator, nodeName: string) =>
  drawer.getByRole('row').filter({ has: uiCell(drawer.page(), nodeName) });

const divergence = (drawer: Locator) =>
  drawer.getByText(i18n.t('form.routeTest.results.divergence'), { exact: true });

test('offers the gateway of the instance, one node or all of them', async ({ page }) => {
  await withNodes(page, [node('a'), node('b')]);

  const drawer = await openDrawer(page);

  // The instance's own gateway unless asked otherwise, as before nodes existed.
  await expect(radio(drawer, target('instanceGateway'))).toBeChecked();
  await expect(radio(drawer, target('specificNode'))).not.toBeChecked();
  await expect(radio(drawer, allNodes(2))).not.toBeChecked();
});

test('offers no choice when no node can be tested', async ({ page }) => {
  await withNodes(page, [node('a', { has_gateway: false }), node('b', { enabled: false })]);
  const read = page.waitForResponse('**/api/v1/instances/*/cluster');

  const drawer = await openDrawer(page);
  // Not before the nodes are read: until then there is no choice either way.
  await read;

  await expect(drawer.getByText(target('label'), { exact: true })).toHaveCount(0);
});

test('tests a cluster with no load balancer through its first node', async ({ page }) => {
  await withNodes(page, [node('off', { enabled: false }), node('a'), node('b')], {
    has_gateway: false,
  });
  const asked = await answering(page, [result('a')]);
  const drawer = await openDrawer(page);

  await expect(radio(drawer, target('specificNode'))).toBeChecked();
  await expect(radio(drawer, target('instanceGateway'))).toHaveCount(0);

  await sendBtn(drawer).click();
  await expect(resultRow(drawer, 'node-a')).toBeVisible();
  expect(asked[0].target).toEqual({ type: 'node', node_id: 'a' });
});

test('sends the test to the node that is picked', async ({ page }) => {
  await withNodes(page, [
    node('off', { enabled: false }),
    node('a'),
    node('no-gateway', { has_gateway: false }),
    node('b'),
  ]);
  const asked = await answering(page, [result('b')]);
  const drawer = await openDrawer(page);

  // The first one that can be tested is picked at once: "one node" with no
  // node would be a target the backend refuses.
  await radio(drawer, target('specificNode')).check();
  const nodeSelect = drawer.getByPlaceholder(target('selectNode'));
  await expect(nodeSelect).toHaveValue('node-a');

  await nodeSelect.click();
  // The two that can be tested, and neither of the two that cannot.
  await expect(page.getByRole('option')).toHaveText(['node-a', 'node-b']);
  await page.getByRole('option', { name: 'node-b' }).click();
  await sendBtn(drawer).click();

  await expect(resultRow(drawer, 'node-b')).toContainText('200');
  await expect(resultRow(drawer, 'node-b')).toContainText('answered by b');
  expect(asked.map((request) => request.target)).toEqual([{ type: 'node', node_id: 'b' }]);
});

test('warns when the nodes do not answer alike', async ({ page }) => {
  await withNodes(page, [node('a'), node('b')]);
  const asked = await answering(page, [
    result('a'),
    result('b', { status: 503, status_text: 'Service Unavailable', body: '' }),
  ]);
  const drawer = await openDrawer(page);

  await radio(drawer, allNodes(2)).check();
  await sendBtn(drawer).click();

  await expect(resultRow(drawer, 'node-a')).toContainText('200');
  await expect(resultRow(drawer, 'node-b')).toContainText('503');
  await expect(divergence(drawer)).toBeVisible();
  expect(asked.map((request) => request.target)).toEqual([{ type: 'all_nodes' }]);
});

test('gives no warning when every node answers alike', async ({ page }) => {
  await withNodes(page, [node('a'), node('b')]);
  // Not the same body: the status alone is compared.
  await answering(page, [result('a'), result('b')]);
  const drawer = await openDrawer(page);

  await radio(drawer, allNodes(2)).check();
  await sendBtn(drawer).click();

  await expect(resultRow(drawer, 'node-b')).toContainText('200');
  await expect(divergence(drawer)).toHaveCount(0);
});

test('says which node was skipped', async ({ page }) => {
  await withNodes(page, [node('a'), node('b', { enabled: false })]);
  await answering(page, [
    result('a'),
    result('b', { status: 0, status_text: '', body: '', skipped_reason: 'node_disabled' }),
  ]);
  const drawer = await openDrawer(page);

  // One node that can be tested, so "all of them" is one.
  await radio(drawer, allNodes(1)).check();
  await sendBtn(drawer).click();

  await expect(resultRow(drawer, 'node-a')).toContainText('200');
  await expect(resultRow(drawer, 'node-b')).toContainText(
    i18n.t('form.routeTest.results.skipped')
  );
});

test('does not offer all nodes for a method that changes something', async ({ page }) => {
  await withNodes(page, [node('a'), node('b')]);
  const drawer = await openDrawer(page);
  await expect(radio(drawer, allNodes(2))).toBeEnabled();

  // It would run once per node.
  await drawer.getByRole('textbox', { name: i18n.t('form.routes.methods') }).click();
  await page.getByRole('option', { name: 'POST' }).click();

  await expect(radio(drawer, allNodes(2))).toBeDisabled();
  // One node is one request, whatever the method.
  await expect(radio(drawer, target('specificNode'))).toBeEnabled();
});

test('offers a developer one node, and not all of them', async ({ browser }) => {
  // loginAs and switchInstance reload the page more than once.
  test.setTimeout(90_000);
  const { dev } = getFixtures().users;

  const context = await browser.newContext({ storageState: undefined });
  try {
    const page = await context.newPage();
    await withNodes(page, [node('a'), node('b')]);
    await permission.loginAs(page, dev.username, dev.password);
    await permission.switchInstance(page, 'Local APISIX');

    const drawer = await openDrawer(page, DEV_ROUTE_ID);

    await expect(radio(drawer, target('specificNode'))).toBeVisible();
    await expect(radio(drawer, allNodes(2))).toHaveCount(0);
  } finally {
    await context.close();
  }
});

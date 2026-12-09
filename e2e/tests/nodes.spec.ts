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
import { adminPom } from '@e2e/pom/admin';
import { nodesPom } from '@e2e/pom/nodes';
import { permission } from '@e2e/pom/permission';
import { adminToken, deleteInstancesByPrefix, deleteUsersByPrefix } from '@e2e/utils/admin-api';
import { randomId } from '@e2e/utils/common';
import { getFixtures } from '@e2e/utils/fixtures';
import {
  apiFetch,
  ensureInstance,
  ensureUser,
  ensureUserInstanceRole,
  HttpError,
  loginAdmin,
} from '@e2e/utils/seed-client';
import { test } from '@e2e/utils/test';
import { uiCell, uiGoto, uiHasToastMsg } from '@e2e/utils/ui';
import { i18n } from '@e2e/utils/ui/i18n';
import { expect } from '@playwright/test';

/**
 * Where the super admin declares the servers behind an instance, and what the
 * other roles read of them.
 *
 * Each test has an instance of its own. A node on one of the two the suite
 * shares would put that instance's cluster state in the header, on the
 * overview and in the instance list while other specs read them there.
 */
const PREFIX = randomId('e2e-nodes');

/**
 * A name that never resolves (RFC 6761), so the node is unreachable wherever
 * the suite runs, with no connection to wait for. The answer can still take a
 * while: a resolver that does not refuse .invalid itself asks upstream, and the
 * backend waits up to 5 s for it. Not the gateways of the e2e stack: they are
 * on loopback, which the backend refuses for a node unless it was started with
 * NODE_ALLOW_LOOPBACK.
 */
const NOWHERE = 'e2e.invalid';
const nodeUrl = (host: string) => `http://${host}.${NOWHERE}:9090`;

// Nothing listens on them. One each, so that no instance trips the warning
// about an Admin API already registered.
let nextDeadPort = 20;
const createInstance = async (name: string, type: 'standard' | 'decoupled') =>
  ensureInstance(await adminToken(), {
    name: `${PREFIX}-${name}`,
    admin_api_url: `http://127.0.0.1:${nextDeadPort++}`,
    admin_key: 'unused-by-this-spec',
    type,
  });

const declareNode = async (instanceId: string, name: string) =>
  apiFetch(`/api/v1/instances/${instanceId}/nodes`, await adminToken(), {
    method: 'POST',
    json: { name, control_api_url: nodeUrl(name) },
  });

test.afterAll(async () => {
  await deleteUsersByPrefix(PREFIX);
  await deleteInstancesByPrefix(PREFIX);
});

test('adds a node, renames it, disables it and deletes it', async ({ page }) => {
  const instance = await createInstance('crud', 'decoupled');
  await nodesPom.toNodes(page, instance.id);
  await nodesPom.isNodesPage(page);
  await expect(page.getByText(i18n.t('nodes.noNodes'))).toBeVisible();

  const controlApiUrl = nodeUrl('crud');
  const gatewayUrl = `http://crud.${NOWHERE}:9080`;
  await nodesPom.addNode(page, { name: 'before', controlApiUrl, gatewayUrl });
  // Saved, with a word on it: nothing answers at that address.
  await uiHasToastMsg(page, { hasText: i18n.t('instances.saveWarningTitle') });
  // The super admin reads both addresses on the row.
  await expect(uiCell(nodesPom.getNodeRow(page, 'before'), controlApiUrl)).toBeVisible();
  await expect(uiCell(nodesPom.getNodeRow(page, 'before'), gatewayUrl)).toBeVisible();

  await nodesPom.editNode(page, 'before', { name: 'after' });
  // The address has not changed, so it is not tested again.
  await uiHasToastMsg(page, { hasText: i18n.t('nodes.updateSuccess') });
  await expect(nodesPom.getNodeRow(page, 'after')).toBeVisible();
  await expect(nodesPom.getNodeRow(page, 'before')).toHaveCount(0);

  await nodesPom.editNode(page, 'after', { enabled: false });
  await uiHasToastMsg(page, { hasText: i18n.t('nodes.updateSuccess') });
  // The state, and the line that dates it: both say "Disabled".
  await expect(
    nodesPom.getNodeRow(page, 'after').getByText(i18n.t('nodes.status.disabled'), { exact: true })
  ).toBeVisible();
  await expect(nodesPom.getNodeRow(page, 'after')).toContainText(
    i18n.t('nodes.disabledSince', { date: '' }).trim()
  );

  await nodesPom.deleteNode(page, 'after');
  await uiHasToastMsg(page, { hasText: i18n.t('nodes.deleteSuccess') });
  await expect(page.getByText(i18n.t('nodes.noNodes'))).toBeVisible();
});

test('refuses a name another node has, whatever its case, and names that node', async ({
  page,
}) => {
  const instance = await createInstance('duplicate', 'decoupled');
  await declareNode(instance.id, 'taken');
  await nodesPom.toNodes(page, instance.id);
  await expect(nodesPom.getNodeRow(page, 'taken')).toBeVisible();

  await nodesPom.addNode(page, { name: 'TAKEN', controlApiUrl: nodeUrl('other') });

  await uiHasToastMsg(page, {
    hasText: i18n.t('nodes.conflicts.duplicateName', { name: 'taken' }),
  });
  // The form stays open on what was typed, for the operator to correct.
  await expect(nodesPom.getDialog(page)).toBeVisible();
});

test('opens the detail of a node from its row', async ({ page }) => {
  const instance = await createInstance('detail', 'decoupled');
  await declareNode(instance.id, 'detailed');
  await nodesPom.toNodes(page, instance.id);

  await nodesPom.getNodeRow(page, 'detailed').click();

  const detail = nodesPom.getDialog(page);
  await expect(detail.getByText(i18n.t('nodes.drawer.general'), { exact: true })).toBeVisible();
  await expect(detail.getByText(nodeUrl('detailed'), { exact: true })).toBeVisible();
});

test('says that a node cannot be reached', async ({ page }) => {
  const instance = await createInstance('unreachable', 'decoupled');
  await declareNode(instance.id, 'lost');
  await nodesPom.toNodes(page, instance.id);

  // The button's own test, answered at once.
  await nodesPom.getTestBtn(page, 'lost').click();
  await uiHasToastMsg(page, { hasText: i18n.t('nodes.testFailed') });

  // And supervision, which the row shows once it has read it.
  await expect(async () => {
    await page.reload();
    await expect(
      nodesPom
        .getNodeRow(page, 'lost')
        .getByText(i18n.t('nodes.status.unreachable'), { exact: true })
    ).toBeVisible({ timeout: 3000 });
  }).toPass({ timeout: 20000 });
});

test('a standard instance reads as a cluster from its first node on', async ({ page }) => {
  const instance = await createInstance('standard', 'standard');
  const row = adminPom.rowByText(page, instance.name);

  // On its own it has no nodes to manage.
  const manageNodes = row.getByRole('button', { name: i18n.t('nodes.instance.manageNodes') });
  await adminPom.toInstances(page);
  await expect(row.getByRole('button', { name: i18n.t('instances.actionEdit') })).toBeVisible();
  await expect(manageNodes).toHaveCount(0);

  await nodesPom.toNodes(page, instance.id);
  await expect(page.getByText(i18n.t('nodes.standaloneHelp'))).toBeVisible();

  await declareNode(instance.id, 'one');
  await page.reload();
  await expect(page.getByText(i18n.t('nodes.standardHelp'))).toBeVisible();

  await adminPom.toInstances(page);
  await expect(row.getByText(i18n.t('overview.typeStandardCluster'), { exact: true })).toBeVisible();
  // From the row, the way back to its nodes.
  await manageNodes.click();
  await expect(nodesPom.getNodeRow(page, 'one')).toBeVisible();
});

test('registers a cluster with its first server, and adds another from its frame', async ({
  page,
}) => {
  const name = `${PREFIX}-cluster`;
  // The cluster's Admin API is also its first server's, and a server's is
  // refused on loopback: not one of the dead ports.
  const adminApiUrl = `http://founder.${NOWHERE}:9180`;
  const first = randomId('founder');
  const second = randomId('joiner');

  await adminPom.toInstances(page);
  await page.getByRole('button', { name: i18n.t('instances.addInstance') }).first().click();
  const form = nodesPom.getDialog(page);
  const field = (label: string) => form.getByRole('textbox', { name: label, exact: true });
  await field(i18n.t('instances.fieldType')).click();
  await page.getByRole('option', { name: i18n.t('instances.typeStandardCluster') }).click();
  await field(i18n.t('instances.fieldName')).fill(name);
  await field(i18n.t('instances.fieldAdminUrl')).fill(adminApiUrl);
  await form.getByLabel(i18n.t('instances.fieldAdminKey')).fill('unused-by-this-spec');
  const founder = form.getByRole('group', { name: i18n.t('instances.firstNode') });
  await founder.getByRole('textbox', { name: i18n.t('instances.nodeName') }).fill(first);
  await founder
    .getByRole('textbox', { name: i18n.t('nodes.form.controlApiUrl') })
    .fill(nodeUrl(first));
  await form.getByRole('button', { name: i18n.t('instances.createInstance') }).click();
  await expect(form).toBeHidden();

  const row = adminPom.rowByText(page, name);
  await expect(row.getByText(i18n.t('overview.typeStandardCluster'), { exact: true })).toBeVisible();
  const server = (named: string) => page.getByTestId('cluster-server').filter({ hasText: named });
  await expect(server(first)).toContainText(adminApiUrl);

  // From the frame, the cluster is known: the form asks for the server alone.
  await page.getByRole('button', { name: `${i18n.t('nodes.addNode')}: ${name}` }).click();
  await expect(
    form.getByRole('heading', { name: i18n.t('nodes.addNodeTo', { name }) })
  ).toBeVisible();
  await expect(field(i18n.t('instances.fieldType'))).toHaveCount(0);
  await expect(field(i18n.t('instances.fieldCluster'))).toHaveCount(0);
  await field(i18n.t('instances.nodeName')).fill(second);
  await field(i18n.t('nodes.form.controlApiUrl')).fill(nodeUrl(second));
  await form.getByRole('button', { name: i18n.t('nodes.addNode'), exact: true }).click();
  await expect(form).toBeHidden();
  await expect(server(second)).toBeVisible();
  await expect(server(first)).toBeVisible();
});

test('refuses a server the Admin API of another instance', async ({ page }) => {
  const cluster = await createInstance('in-use', 'standard');
  await declareNode(cluster.id, 'member');
  // Not on loopback, where a server's Admin API is refused before this is
  // looked at.
  const other = { name: `${PREFIX}-elsewhere`, admin_api_url: `http://elsewhere.${NOWHERE}:9180` };
  await apiFetch('/api/v1/instances', await adminToken(), {
    method: 'POST',
    json: { ...other, admin_key: 'unused-by-this-spec' },
  });

  await adminPom.toInstances(page);
  await page.getByRole('button', { name: i18n.t('instances.addInstance') }).first().click();
  const form = nodesPom.getDialog(page);
  const field = (label: string) => form.getByRole('textbox', { name: label, exact: true });
  // The other way in: the add form, and the cluster picked in it.
  await field(i18n.t('instances.fieldType')).click();
  await page.getByRole('option', { name: i18n.t('instances.typeStandardCluster') }).click();
  await field(i18n.t('instances.fieldCluster')).click();
  await page.getByRole('option', { name: cluster.name, exact: true }).click();
  await field(i18n.t('instances.nodeName')).fill('intruder');
  await field(i18n.t('nodes.form.controlApiUrl')).fill(nodeUrl('intruder'));
  await field(i18n.t('nodes.form.adminApiUrl')).fill(other.admin_api_url);
  await form.getByRole('button', { name: i18n.t('nodes.addNode'), exact: true }).click();

  await expect(
    form.getByText(i18n.t('nodes.conflicts.adminApiInUse', { name: other.name }))
  ).toBeVisible();
});

test('finds the nodes of a cluster by DNS, and leaves them alone', async ({ page }) => {
  const name = `${PREFIX}-dns`;
  // The one name that has an address wherever the suite runs. Nothing is asked
  // of that address to show it.
  const nodeDns = 'localhost:9';

  await adminPom.toInstances(page);
  await page.getByRole('button', { name: i18n.t('instances.addInstance') }).first().click();
  const form = nodesPom.getDialog(page);
  const field = (label: string) => form.getByRole('textbox', { name: label, exact: true });
  await field(i18n.t('instances.fieldType')).click();
  await page.getByRole('option', { name: i18n.t('instances.typeStandardCluster') }).click();
  await field(i18n.t('instances.fieldNodes')).click();
  await page.getByRole('option', { name: i18n.t('instances.nodesByDns') }).click();
  await field(i18n.t('instances.fieldName')).fill(name);
  await field(i18n.t('instances.fieldAdminUrl')).fill(`http://dns.${NOWHERE}:9180`);
  await form.getByLabel(i18n.t('instances.fieldAdminKey')).fill('unused-by-this-spec');
  await field(i18n.t('instances.nodeDns')).fill(nodeDns);
  await form.getByRole('button', { name: i18n.t('instances.resolve'), exact: true }).click();
  await expect(form.getByTestId('resolved-nodes')).toContainText('127.0.0.1');
  await form.getByRole('button', { name: i18n.t('instances.createInstance') }).click();
  await expect(form).toBeHidden();

  const row = adminPom.rowByText(page, name);
  await expect(row.getByText(i18n.t('overview.typeStandardCluster'), { exact: true })).toBeVisible();
  await expect(
    page.getByRole('button', { name: `${i18n.t('nodes.addNode')}: ${name}` })
  ).toHaveCount(0);

  await row.getByRole('button', { name: i18n.t('nodes.instance.manageNodes') }).click();
  await expect(page.getByText(i18n.t('nodes.dnsHelp', { name: nodeDns }))).toBeVisible();
  // There may be two: some machines have an IPv6 one.
  const found = nodesPom.getNodeRow(page, 'node-').first();
  await expect(found).toContainText(/node-[0-9a-f]{6}/);
  await expect(found.getByRole('button', { name: i18n.t('nodes.actionTest') })).toBeVisible();
  await expect(page.getByRole('button', { name: i18n.t('nodes.actionEdit') })).toHaveCount(0);
  await expect(page.getByRole('button', { name: i18n.t('nodes.actionDelete') })).toHaveCount(0);
  await expect(nodesPom.getAddNodeBtn(page)).toHaveCount(0);
});

test('asks before it drops the nodes of a cluster for DNS, and says when DNS has none', async ({
  page,
}) => {
  const instance = await createInstance('to-dns', 'decoupled');
  await declareNode(instance.id, 'by-hand');

  await adminPom.toInstances(page);
  await adminPom
    .rowByText(page, instance.name)
    .getByRole('button', { name: i18n.t('instances.actionEdit') })
    .click();
  const form = page.getByRole('dialog', { name: i18n.t('instances.editTitle') });
  await form.getByRole('textbox', { name: i18n.t('instances.fieldNodes'), exact: true }).click();
  await page.getByRole('option', { name: i18n.t('instances.nodesByDns') }).click();
  await form
    .getByRole('textbox', { name: i18n.t('instances.nodeDns'), exact: true })
    .fill(`dp.${NOWHERE}:9090`);
  await form.getByRole('button', { name: i18n.t('form.btn.saveChanges') }).click();
  await expect(page.getByText(i18n.t('instances.dropNodesDnsBody'))).toBeVisible();
  await page.getByRole('button', { name: i18n.t('instances.dropNodesConfirm') }).click();
  await expect(form).toBeHidden();

  await nodesPom.toNodes(page, instance.id);
  // The page asks for the name before the poller has, so the cluster comes
  // when DNS answers, or after the backend's 5 s bound on a lookup.
  await expect(page.getByTestId('cluster-summary')).toContainText(
    i18n.t('nodes.clusterReason.dnsFailed'),
    { timeout: 15_000 }
  );
  await expect(page.getByTestId('cluster-summary')).toContainText(
    i18n.t('nodes.clusterHealth.critical')
  );
  await expect(nodesPom.getNodeRow(page, 'by-hand')).toHaveCount(0);
});

test('a viewer reads the state of the nodes and no address', async ({ browser }) => {
  // Two accounts of set-up, a login and two pages.
  test.setTimeout(90_000);
  const password = 'E2e-Nodes!Viewer#1';
  const username = `${PREFIX}-viewer`;
  const instance = await createInstance('viewer', 'decoupled');
  await declareNode(instance.id, 'watched');
  const token = await adminToken();
  const viewer = await ensureUser(token, { username, password });
  await ensureUserInstanceRole(token, viewer.id, instance.id, {
    role: 'viewer',
    team_id: getFixtures().viewersTeamId,
  });

  const context = await browser.newContext({ storageState: undefined });
  try {
    const page = await context.newPage();
    await permission.loginAs(page, username, password);
    await permission.switchInstance(page, instance.name);

    await uiGoto(page, '/nodes');
    await expect(nodesPom.getNodeRow(page, 'watched')).toBeVisible();
    await expect(page.locator('main')).not.toContainText(NOWHERE);
    await expect(
      page.locator('main').getByRole('link', { name: i18n.t('nodes.instance.manageNodes') })
    ).toHaveCount(0);

    // Where nodes are declared, with their addresses, is the super admin's.
    await nodesPom.toNodes(page, instance.id);
    await expect(page.getByText(i18n.t('instances.accessDeniedTitle'))).toBeVisible();
    await expect(page.locator('main')).not.toContainText(NOWHERE);
  } finally {
    await context.close();
  }

  // And by the API, which the page is only one caller of.
  const refused = await apiFetch(
    `/api/v1/instances/${instance.id}/nodes`,
    await loginAdmin(username, password),
    { headers: { 'X-Instance-ID': instance.id } }
  ).catch((err: unknown) => err);
  expect(refused).toBeInstanceOf(HttpError);
  expect((refused as HttpError).status).toBe(403);
});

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
import { routesPom } from '@e2e/pom/routes';
import { upstreamsPom } from '@e2e/pom/upstreams';
import { deleteRoutesByNamePrefix, deleteUpstreamsByNamePrefix } from '@e2e/utils/cleanup';
import { randomId } from '@e2e/utils/common';
import { e2eReq, listEvery } from '@e2e/utils/req';
import { test } from '@e2e/utils/test';
import { uiCell, uiHasToastMsg } from '@e2e/utils/ui';
import {
  uiAddRouteNode,
  uiRouteWizardNext,
  uiRouteWizardSubmit,
} from '@e2e/utils/ui/routes';
import { expect, type Page } from '@playwright/test';

import { API_ROUTES, API_UPSTREAMS } from '@/config/constant';

/**
 * #478: an upstream defined in a route's form is written into the route, as
 * APISIX keeps it, and is never listed under Upstreams. "Also save as a
 * reusable upstream" creates it there and has the route refer to it.
 */

const prefix = randomId('e2e-reusable-up');

type Route = { id: string; name: string; upstream_id?: string; upstream?: unknown };
type Upstream = { id: string; name?: string; nodes?: unknown };

const routeNamed = async (name: string) =>
  (await listEvery<Route>(API_ROUTES)).map((r) => r.value).find((r) => r.name === name);

const upstreamsNamed = async (name: string) =>
  (await listEvery<Upstream>(API_UPSTREAMS)).map((r) => r.value).filter((u) => u.name === name);

const askReusable = async (page: Page, name: string) => {
  await page.getByRole('switch', { name: 'Also save as a reusable upstream' }).check();
  await page.getByRole('textbox', { name: 'Upstream name' }).fill(name);
};

const fillNewRoute = async (page: Page, name: string) => {
  await routesPom.toIndex(page);
  await page.evaluate(() => localStorage.removeItem('apisix-route-draft'));
  await routesPom.openAddWizard(page);
  await routesPom.isAddPage(page);
  await page.getByRole('textbox', { name: 'Name', exact: true }).first().fill(name);
  await page.getByLabel('URI', { exact: true }).fill(`/${name}`);
  await uiRouteWizardNext(page);
  await uiAddRouteNode(page, '10.0.0.78', 8080);
};

test.afterAll(async () => {
  await deleteRoutesByNamePrefix(prefix);
  await deleteUpstreamsByNamePrefix(prefix);
});

test('says that an upstream of the route is not listed under Upstreams', async ({ page }) => {
  await fillNewRoute(page, `${prefix}-wording`);
  await expect(page.getByRole('button', { name: 'Upstream of this route' })).toBeVisible();
  await expect(
    page.getByText('Defined inside this route, not listed under Upstreams unless saved as reusable')
  ).toBeVisible();
});

test('creates the upstream under Upstreams and the route that refers to it', async ({ page }) => {
  const name = `${prefix}-create`;
  const upstreamName = `${prefix}-create-up`;
  await fillNewRoute(page, name);
  await askReusable(page, upstreamName);
  await uiRouteWizardNext(page);
  await uiRouteWizardNext(page);
  await uiRouteWizardSubmit(page);
  await uiHasToastMsg(page, { hasText: 'Add Route Successfully' });

  const [upstream] = await upstreamsNamed(upstreamName);
  expect(upstream, 'the upstream is a resource of its own').toBeDefined();
  const route = await routeNamed(name);
  expect(route?.upstream_id).toBe(upstream.id);
  expect(route?.upstream, 'the route no longer carries its own copy').toBeUndefined();

  await upstreamsPom.toIndex(page);
  await upstreamsPom.isIndexPage(page);
  await expect(uiCell(page, upstreamName)).toBeVisible();
});

test("moves an existing route's upstream out to a reusable one", async ({ page }) => {
  const name = `${prefix}-edit`;
  const upstreamName = `${prefix}-edit-up`;
  const id = `${prefix}-edit`;
  await e2eReq.put(`${API_ROUTES}/${id}`, {
    name,
    uri: `/${id}`,
    upstream: { nodes: { '10.0.0.79:8080': 1 }, type: 'roundrobin' },
  });

  await routesPom.toIndex(page);
  await page.getByRole('row', { name }).getByRole('button', { name: 'Configure' }).click();
  await routesPom.isDetailPage(page);
  await page.getByRole('button', { name: 'Edit' }).click();
  await uiRouteWizardNext(page);
  await askReusable(page, upstreamName);
  await uiRouteWizardNext(page);
  await uiRouteWizardNext(page);
  await uiRouteWizardSubmit(page);
  await uiHasToastMsg(page, { hasText: 'success' });

  const [upstream] = await upstreamsNamed(upstreamName);
  expect(upstream?.nodes).toEqual([{ host: '10.0.0.79', port: 8080, weight: 1 }]);
  const res = await e2eReq.get<unknown, { data: { value: Route } }>(`${API_ROUTES}/${id}`);
  expect(res.data.value.upstream_id).toBe(upstream.id);
  expect(res.data.value.upstream).toBeUndefined();
});

test('leaves no upstream behind when the route is refused', async ({ page }) => {
  const name = `${prefix}-refused`;
  const upstreamName = `${prefix}-refused-up`;
  await fillNewRoute(page, name);
  await askReusable(page, upstreamName);
  await uiRouteWizardNext(page);
  await uiRouteWizardNext(page);

  // The gateway refusing the route, after the upstream was created.
  await page.route('**/apisix/admin/routes', (r) =>
    r.request().method() === 'POST'
      ? r.fulfill({ status: 400, contentType: 'application/json', body: '{"error_msg":"refused"}' })
      : r.fallback()
  );
  const deleted = page.waitForResponse(
    (r) => r.request().method() === 'DELETE' && r.url().includes('/apisix/admin/upstreams/')
  );
  await uiRouteWizardSubmit(page);
  expect((await deleted).ok()).toBe(true);

  expect(await upstreamsNamed(upstreamName)).toEqual([]);
  expect(await routeNamed(name)).toBeUndefined();
});

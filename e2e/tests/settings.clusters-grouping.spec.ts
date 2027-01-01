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
import { settingsPom } from '@e2e/pom/settings';
import {
  deleteInstancesByPrefix,
  getInstanceGrouping,
  listInstances,
  putInstanceGrouping,
} from '@e2e/utils/admin-api';
import { randomId } from '@e2e/utils/common';
import { test } from '@e2e/utils/test';
import { uiHasToastMsg } from '@e2e/utils/ui';
import { i18n } from '@e2e/utils/ui/i18n';
import { expect, type Page } from '@playwright/test';

import type { InstanceGrouping } from '@/apis/instance-grouping';

const PREFIX = randomId('grouping');
const PAYMENTS = `${PREFIX} Payments`;
const RETAIL = `${PREFIX} Retail`;
const SHOPS = `${PREFIX} Shops`;
const EUROPE = `${PREFIX} Europe`;
const INSTANCE = `${PREFIX}-gw`;
// A port nothing listens on: the instance is saved all the same.
const DEAD_URL = 'http://127.0.0.1:4';

let before: InstanceGrouping;

test.beforeAll(async () => {
  before = await getInstanceGrouping();
});

// One grouping for the whole dashboard: what this spec added goes, and the mode
// is what it was. The instance first, as a group in use is not deleted.
test.afterAll(async () => {
  await deleteInstancesByPrefix(PREFIX);
  const { revision } = await getInstanceGrouping();
  await putInstanceGrouping({ ...before, revision });
});

const saveGrouping = async (page: Page) => {
  await page.getByRole('button', { name: i18n.t('form.btn.save'), exact: true }).click();
  await uiHasToastMsg(page, { hasText: i18n.t('settings.grouping.saved') });
};

const addGroup = async (page: Page, mode: 'department' | 'region', name: string) => {
  const add =
    mode === 'region'
      ? i18n.t('settings.grouping.region.add')
      : i18n.t('settings.grouping.department.add');
  await page.getByRole('button', { name: add }).click();
  // The field of the group just added has the focus.
  await page.keyboard.type(name);
  await expect(settingsPom.groupNames(page, mode).last()).toHaveValue(name);
};

const field = (
  page: Page,
  key: 'instances.fieldDepartment' | 'instances.fieldRegion' | 'instances.fieldCity'
) => page.getByRole('dialog').getByRole('textbox', { name: i18n.t(key), exact: true });

const openInstance = async (page: Page) => {
  await adminPom.toInstances(page);
  await adminPom
    .rowByText(page, INSTANCE)
    .getByRole('button', { name: i18n.t('instances.actionEdit') })
    .click();
  await expect(page.getByRole('dialog')).toBeVisible();
};

const saveInstance = async (page: Page) => {
  await page.getByRole('button', { name: i18n.t('form.btn.saveChanges') }).click();
  await expect(page.getByRole('dialog')).toBeHidden();
};

test('puts an instance in a department, then in a region, and loses neither', async ({ page }) => {
  await test.step('adds two departments, the first of them the default', async () => {
    await settingsPom.toClustersGrouping(page);
    await settingsPom.groupBy(page, 'department');
    await addGroup(page, 'department', PAYMENTS);
    await addGroup(page, 'department', RETAIL);
    await page
      .getByRole('button', { name: i18n.t('settings.grouping.makeDefault', { name: PAYMENTS }) })
      .click();
    await saveGrouping(page);
  });

  await test.step('proposes the default one when an instance is added', async () => {
    await adminPom.toInstances(page);
    await page.getByRole('button', { name: i18n.t('instances.addInstance') }).first().click();
    await expect(field(page, 'instances.fieldDepartment')).toHaveValue(PAYMENTS);
    // The city goes with the regions only.
    await expect(field(page, 'instances.fieldCity')).toBeHidden();
    await page.getByRole('textbox', { name: 'Name', exact: true }).fill(INSTANCE);
    await page.getByLabel('Admin API URL').fill(DEAD_URL);
    await page.getByLabel('Admin Key').fill('irrelevant');
    await page.getByRole('button', { name: i18n.t('instances.createInstance') }).click();
    await expect(page.getByRole('dialog')).toBeHidden({ timeout: 15000 });
  });

  await test.step('moves it to the other', async () => {
    await openInstance(page);
    await expect(field(page, 'instances.fieldDepartment')).toHaveValue(PAYMENTS);
    await field(page, 'instances.fieldDepartment').click();
    await page.getByRole('option', { name: RETAIL }).click();
    await saveInstance(page);
  });

  await test.step('does not delete a department in use, but renames it', async () => {
    await settingsPom.toClustersGrouping(page);
    // The instances are counted once they are read; the backend refuses too.
    await expect(
      settingsPom.groupRows(page, 'department').last().getByText(/^1 /)
    ).toBeVisible();
    const names = settingsPom.groupNames(page, 'department');
    const count = await names.count();
    await page
      .getByRole('button', { name: i18n.t('settings.grouping.remove', { name: RETAIL }) })
      .click();
    await expect(
      page.getByText(
        i18n.t('settings.grouping.department.inUse', { name: RETAIL, instances: INSTANCE })
      )
    ).toBeVisible();
    await expect(names).toHaveCount(count);

    await names.last().fill(SHOPS);
    await saveGrouping(page);
    await openInstance(page);
    await expect(field(page, 'instances.fieldDepartment')).toHaveValue(SHOPS);
  });

  await test.step('groups by region, with a city', async () => {
    await settingsPom.toClustersGrouping(page);
    await settingsPom.groupBy(page, 'region');
    await addGroup(page, 'region', EUROPE);
    await saveGrouping(page);

    await openInstance(page);
    await expect(field(page, 'instances.fieldDepartment')).toBeHidden();
    // Not given one without a word.
    await expect(field(page, 'instances.fieldRegion')).toHaveValue('');
    await field(page, 'instances.fieldRegion').click();
    await page.getByRole('option', { name: EUROPE }).click();
    await field(page, 'instances.fieldCity').fill('Paris');
    await saveInstance(page);
  });

  await test.step('goes back to the departments, and finds them as they were', async () => {
    await settingsPom.toClustersGrouping(page);
    await settingsPom.groupBy(page, 'department');
    await saveGrouping(page);
    await openInstance(page);
    await expect(field(page, 'instances.fieldDepartment')).toHaveValue(SHOPS);
    await expect(field(page, 'instances.fieldCity')).toBeHidden();
    await saveInstance(page);

    // Its region and its city are kept, though this mode does not show them.
    const saved = (await listInstances()).find((i) => i.name === INSTANCE);
    const { regions } = await getInstanceGrouping();
    expect(saved).toMatchObject({
      region_id: regions.find((r) => r.name === EUROPE)?.id,
      city: 'Paris',
    });
  });
});

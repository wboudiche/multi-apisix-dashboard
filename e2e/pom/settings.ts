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
import { uiGoto } from '@e2e/utils/ui';
import { i18n } from '@e2e/utils/ui/i18n';
import { expect, type Page } from '@playwright/test';

import type { GroupingMode } from '@/apis/instance-grouping';

/**
 * The settings page: the password policy, the Keycloak connections
 * ("Identity providers"), the OIDC clients the dashboard created and what the
 * clusters are grouped by. Which tabs a caller gets depends on their role
 * (src/components/page-slice/settings/tabs.ts).
 */
const groupName = (mode: GroupingMode) =>
  mode === 'region'
    ? i18n.t('settings.grouping.region.name')
    : i18n.t('settings.grouping.department.name');

const locator = {
  tab: (
    page: Page,
    key:
      | 'settings.passwordPolicy'
      | 'settings.idp.title'
      | 'settings.oidcClients.title'
      | 'settings.grouping.title'
  ) => page.getByRole('tab', { name: i18n.t(key), exact: true }),
  /** The table row that shows `text`: a connection by its name, a client by its id. */
  rowShowing: (page: Page, text: string) => page.getByRole('row').filter({ hasText: text }),
  idpDialog: (page: Page) => page.getByRole('dialog'),
  /** The name of each department, or region, in their order. */
  groupNames: (page: Page, mode: GroupingMode) =>
    page.getByRole('textbox', { name: groupName(mode), exact: true }),
  /** Their lines: the name, whether it is the default, how many instances. */
  groupRows: (page: Page, mode: GroupingMode) =>
    page
      .getByRole('listitem')
      .filter({ has: page.getByRole('textbox', { name: groupName(mode), exact: true }) }),
};

const assert = {
  isSettingsPage: async (page: Page) => {
    await expect(page.getByRole('heading', { name: i18n.t('sources.settings') })).toBeVisible();
  },
};

const goto = {
  toSettings: async (page: Page) => {
    await uiGoto(page, '/settings');
    await assert.isSettingsPage(page);
  },
  toIdentityProviders: async (page: Page) => {
    await goto.toSettings(page);
    await locator.tab(page, 'settings.idp.title').click();
  },
  toOidcClients: async (page: Page) => {
    await goto.toSettings(page);
    await locator.tab(page, 'settings.oidcClients.title').click();
  },
  toClustersGrouping: async (page: Page) => {
    await goto.toSettings(page);
    await locator.tab(page, 'settings.grouping.title').click();
  },
  /** Shows the departments or the regions: not saved yet. */
  groupBy: async (page: Page, mode: GroupingMode) => {
    const label =
      mode === 'region'
        ? i18n.t('settings.grouping.byRegion')
        : i18n.t('settings.grouping.byDepartment');
    // Its radio is hidden under its label, which is what is clicked.
    await page.getByRole('radiogroup').getByText(label, { exact: true }).click();
    await expect(page.getByRole('radio', { name: label })).toBeChecked();
  },
};

export const settingsPom = {
  ...locator,
  ...assert,
  ...goto,
};

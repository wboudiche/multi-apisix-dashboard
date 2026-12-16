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

/** What to type in the node form. A field left out is left as it is. */
type NodeForm = {
  name?: string;
  controlApiUrl?: string;
  /** Asked for the servers of a standard cluster only. */
  adminApiUrl?: string;
  /** The key of that Admin API. */
  adminKey?: string;
  gatewayUrl?: string;
  enabled?: boolean;
};

const locator = {
  getAddNodeBtn: (page: Page) =>
    page.getByRole('button', { name: i18n.t('nodes.addNode'), exact: true }),
  /** The form, the delete confirmation or a node's detail: one is open at a time. */
  getDialog: (page: Page) => page.getByRole('dialog'),
  getNodeRow: (page: Page, name: string) => page.getByRole('row').filter({ hasText: name }),
  getEditBtn: (page: Page, name: string) =>
    locator.getNodeRow(page, name).getByRole('button', { name: i18n.t('nodes.actionEdit') }),
  getDeleteBtn: (page: Page, name: string) =>
    locator.getNodeRow(page, name).getByRole('button', { name: i18n.t('nodes.actionDelete') }),
  getTestBtn: (page: Page, name: string) =>
    locator.getNodeRow(page, name).getByRole('button', { name: i18n.t('nodes.actionTest') }),
};

const assert = {
  /** The page is on screen, with the nodes it read. */
  isNodesPage: async (page: Page) => {
    await expect(locator.getAddNodeBtn(page)).toBeVisible();
  },
};

const goto = {
  toNodes: (page: Page, instanceId: string) =>
    uiGoto(page, '/instances/$id/nodes', { id: instanceId }),
};

const action = {
  fillForm: async (page: Page, node: NodeForm) => {
    const form = locator.getDialog(page);
    const field = (label: string) => form.getByRole('textbox', { name: label, exact: true });
    if (node.name !== undefined) {
      await field(i18n.t('nodes.form.name')).fill(node.name);
    }
    if (node.controlApiUrl !== undefined) {
      await field(i18n.t('nodes.form.controlApiUrl')).fill(node.controlApiUrl);
    }
    if (node.adminApiUrl !== undefined) {
      await field(i18n.t('nodes.form.adminApiUrl')).fill(node.adminApiUrl);
    }
    if (node.adminKey !== undefined) {
      await form.getByLabel(i18n.t('instances.fieldAdminKey')).fill(node.adminKey);
    }
    if (node.gatewayUrl !== undefined) {
      await field(i18n.t('nodes.form.gatewayUrl')).fill(node.gatewayUrl);
    }
    if (node.enabled !== undefined) {
      await form
        .getByRole('switch', { name: i18n.t('nodes.form.enabled') })
        .setChecked(node.enabled);
    }
  },
  /** Opens the form, fills it and sends it. What comes back is the caller's to check. */
  addNode: async (page: Page, node: NodeForm & { name: string; controlApiUrl: string }) => {
    await locator.getAddNodeBtn(page).click();
    await action.fillForm(page, node);
    await locator
      .getDialog(page)
      .getByRole('button', { name: i18n.t('form.btn.create'), exact: true })
      .click();
  },
  editNode: async (page: Page, name: string, changes: NodeForm) => {
    await locator.getEditBtn(page, name).click();
    await action.fillForm(page, changes);
    await locator
      .getDialog(page)
      .getByRole('button', { name: i18n.t('form.btn.save'), exact: true })
      .click();
  },
  deleteNode: async (page: Page, name: string) => {
    await locator.getDeleteBtn(page, name).click();
    const confirm = locator.getDialog(page);
    await expect(confirm).toContainText(i18n.t('nodes.deleteTitle', { name }));
    await confirm
      .getByRole('button', { name: i18n.t('nodes.actionDelete'), exact: true })
      .click();
  },
};

export const nodesPom = {
  ...locator,
  ...assert,
  ...goto,
  ...action,
};

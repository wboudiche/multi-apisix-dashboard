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
import { expect, type Locator, type Page } from '@playwright/test';

export class NodesPage {
  constructor(private page: Page) {}

  async goto(instanceId: string): Promise<void> {
    await this.page.goto(`/ui/instances/${instanceId}/nodes`);
  }

  async getNodesTab(): Promise<Locator> {
    return this.page.getByRole('tab', { name: 'Nodes', exact: true });
  }

  async getAddNodeButton(): Promise<Locator> {
    return this.page.getByRole('button', { name: 'Add Node', exact: true });
  }

  async getNodeRow(name: string): Promise<Locator> {
    return this.page.getByRole('row').filter({ hasText: name });
  }

  async clickNodeRow(name: string): Promise<void> {
    const row = await this.getNodeRow(name);
    await row.click();
  }

  async getNodeDrawer(): Promise<Locator> {
    return this.page.getByRole('dialog').or(this.page.locator('[role="complementary"]'));
  }

  async getEditButton(name: string): Promise<Locator> {
    const row = await this.getNodeRow(name);
    return row.getByRole('button', { name: /edit/i });
  }

  async getDeleteButton(name: string): Promise<Locator> {
    const row = await this.getNodeRow(name);
    return row.getByRole('button', { name: /delete/i });
  }

  async fillNodeForm(data: {
    name: string;
    controlApiUrl: string;
    gatewayUrl?: string;
    enabled?: boolean;
  }): Promise<void> {
    await this.page.getByLabel('Name').fill(data.name);
    await this.page.getByLabel('Control API URL').fill(data.controlApiUrl);
    
    if (data.gatewayUrl) {
      await this.page.getByLabel('Gateway URL').fill(data.gatewayUrl);
    }
    
    if (data.enabled !== undefined) {
      const checkbox = this.page.getByLabel('Enabled');
      const isChecked = await checkbox.isChecked();
      if (data.enabled !== isChecked) {
        await checkbox.click();
      }
    }
  }

  async submitNodeForm(): Promise<void> {
    await this.page.getByRole('button', { name: 'Submit', exact: true }).click();
  }

  async assertNodeInTable(name: string): Promise<void> {
    const row = await this.getNodeRow(name);
    await expect(row).toBeVisible({ timeout: 10000 });
  }

  async assertNodeNotInTable(name: string): Promise<void> {
    const row = await this.getNodeRow(name);
    await expect(row).toHaveCount(0, { timeout: 5000 });
  }

  async openNodeDrawer(name: string): Promise<void> {
    await this.clickNodeRow(name);
    await expect(this.getNodeDrawer()).toBeVisible({ timeout: 10000 });
  }

  async getTestPropagationHint(): Promise<Locator> {
    const drawer = await this.getNodeDrawer();
    return drawer.getByText(/test propagation/i);
  }

  async closeDrawer(): Promise<void> {
    const drawer = await this.getNodeDrawer();
    const closeButton = drawer.getByRole('button', { name: /close/i }).first();
    await closeButton.click();
    await expect(drawer).toBeHidden({ timeout: 5000 });
  }
}

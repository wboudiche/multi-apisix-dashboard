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
import { describe, expect, it } from 'vitest';

import { openingTab, settingsTabsFor } from './tabs';

describe('the tabs of the settings page', () => {
  it('are the super admin\'s: policy, identity providers, OIDC clients and grouping', () => {
    expect(settingsTabsFor('super_admin')).toEqual([
      'password-policy',
      'identity-providers',
      'oidc-clients',
      'clusters-grouping',
    ]);
  });

  it('show an instance admin the OIDC clients only', () => {
    expect(settingsTabsFor('instance_admin')).toEqual(['oidc-clients']);
  });

  it('show nobody else anything, and fail closed on an unknown role', () => {
    expect(settingsTabsFor('developer')).toEqual([]);
    expect(settingsTabsFor('viewer')).toEqual([]);
    expect(settingsTabsFor(undefined)).toEqual([]);
  });

  it('open on the one a link asks for, when the role has it', () => {
    const tabs = settingsTabsFor('super_admin');
    expect(openingTab(tabs, 'clusters-grouping')).toBe('clusters-grouping');
    expect(openingTab(tabs)).toBe('password-policy');
    expect(openingTab(tabs, 'nothing-like-it')).toBe('password-policy');
    expect(openingTab(settingsTabsFor('instance_admin'), 'clusters-grouping')).toBe('oidc-clients');
  });
});

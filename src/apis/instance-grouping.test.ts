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
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import type { InstanceGrouping } from './instance-grouping';

type ClientModule = typeof import('./client');
type GroupingModule = typeof import('./instance-grouping');

// The stores touch localStorage as their modules load: the same stand-in
// client.test.ts installs.
vi.stubGlobal('localStorage', {
  getItem: () => null,
  setItem: () => {},
  removeItem: () => {},
  clear: () => {},
});

let apiClient: ClientModule['apiClient'];
let grouping: GroupingModule;
let seen: { method?: string; url?: string; data?: unknown };
let body: unknown;

beforeAll(async () => {
  ({ apiClient } = await import('./client'));
  grouping = await import('./instance-grouping');
  apiClient.defaults.adapter = async (config) => {
    seen = {
      method: config.method,
      url: config.url,
      data: typeof config.data === 'string' ? JSON.parse(config.data) : config.data,
    };
    return { data: body, status: 200, statusText: 'OK', headers: {}, config };
  };
});

const saved: InstanceGrouping = {
  mode: 'region',
  departments: [{ id: 'd1', name: 'Payments', default: true }],
  regions: [{ id: 'r1', name: 'Europe', default: true }],
  revision: 3,
};

beforeEach(() => {
  seen = {};
  body = saved;
});

describe('the grouping of the instances', () => {
  it('is read and replaced at its own address', async () => {
    await expect(grouping.instanceGroupingApi.get()).resolves.toEqual(saved);
    expect(seen).toMatchObject({ method: 'get', url: '/api/v1/settings/instance-grouping' });

    await expect(grouping.instanceGroupingApi.update(saved)).resolves.toEqual(saved);
    expect(seen).toMatchObject({
      method: 'put',
      url: '/api/v1/settings/instance-grouping',
      data: saved,
    });
  });

  it.each([
    ['a list', []],
    ['a mode of its own', { ...saved, mode: 'country' }],
    ['no list of regions', { ...saved, regions: null }],
    ['a group with no name', { ...saved, departments: [{ id: 'd1' }] }],
    ['no revision', { ...saved, revision: undefined }],
  ])('is not taken from an answer with %s', async (_, answer) => {
    body = answer;
    await expect(grouping.instanceGroupingApi.get()).rejects.toThrow(/instance-grouping/);
  });
});

describe('the group of an instance', () => {
  it('is the one of the mode', () => {
    const instance = { department_id: 'd1', region_id: 'r1' };
    expect(grouping.groupIdOf(instance, 'department')).toBe('d1');
    expect(grouping.groupIdOf(instance, 'region')).toBe('r1');
    expect(grouping.groupIdOf({}, 'region')).toBe('');
    expect(grouping.groupsOf(saved, 'department')).toBe(saved.departments);
    expect(grouping.groupsOf(saved, 'region')).toBe(saved.regions);
  });
});

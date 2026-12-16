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
import { AxiosError, type InternalAxiosRequestConfig } from 'axios';
import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';

import { nodeRefusal } from './node-refusal';

const t = ((key: string, opts?: Record<string, unknown>) =>
  opts ? `${key}:${JSON.stringify(opts)}` : key) as unknown as TFunction;

const refused = (status: number, data: unknown) => {
  const config = {} as InternalAxiosRequestConfig;
  return new AxiosError('refused', undefined, config, null, {
    status,
    statusText: '',
    headers: {},
    config,
    data,
  });
};

describe('nodeRefusal', () => {
  it.each([
    [
      { code: 'duplicate_node_name', conflicting_node: 'gw1' },
      'nodes.conflicts.duplicateName:{"name":"gw1"}',
    ],
    [
      { code: 'duplicate_node_url', conflicting_node: 'gw1' },
      'nodes.conflicts.duplicateUrl:{"name":"gw1"}',
    ],
    [
      { code: 'admin_api_in_use', conflicting_instance: 'apisix-2' },
      'nodes.conflicts.adminApiInUse:{"name":"apisix-2"}',
    ],
    [{ code: 'different_configuration' }, 'nodes.conflicts.differentConfiguration'],
    [{ code: 'node_limit_reached' }, 'nodes.conflicts.limitReached'],
    [{ code: 'nodes_from_dns' }, 'nodes.conflicts.fromDns'],
  ])('says %j in words', (data, text) => {
    expect(nodeRefusal(t, refused(409, data), 'fallback')).toBe(text);
  });

  it('gives what the backend says when it names no code', () => {
    expect(nodeRefusal(t, refused(400, { error: 'bad address' }), 'fallback')).toBe('bad address');
  });

  it('falls back when nothing is said', () => {
    expect(nodeRefusal(t, undefined, 'fallback')).toBe('fallback');
  });
});

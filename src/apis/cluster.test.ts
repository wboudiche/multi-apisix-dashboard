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

type ClusterModule = typeof import('./cluster');

// Importing the module reaches apiClient, whose stores read localStorage as
// they load. Same stand-in as nodes.test.ts.
vi.stubGlobal('localStorage', {
  getItem: () => null,
  setItem: () => {},
  removeItem: () => {},
  clear: () => {},
});

let clusterApi: ClusterModule['clusterApi'];
const sent: string[] = [];
let body: unknown;

beforeAll(async () => {
  const { apiClient } = await import('./client');
  ({ clusterApi } = await import('./cluster'));
  apiClient.defaults.adapter = async (config) => {
    sent.push(apiClient.getUri(config));
    return { data: body, status: 200, statusText: 'OK', headers: {}, config };
  };
});

beforeEach(() => {
  sent.length = 0;
});

describe('clusterApi.get', () => {
  it('reads the cluster view of the instance', async () => {
    body = { instance_id: 'inst 1', cluster_health: 'healthy', nodes: [{ id: 'n1', has_gateway: true }] };

    const got = await clusterApi.get('inst 1');

    expect(sent).toEqual(['/api/v1/instances/inst%201/cluster']);
    expect(got.nodes).toHaveLength(1);
  });

  it('gives an empty node list when the answer has none', async () => {
    body = { instance_id: 'inst-1', cluster_health: 'absent', nodes: null };

    const got = await clusterApi.get('inst-1');

    expect(got.nodes).toEqual([]);
  });
});

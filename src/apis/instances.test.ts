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
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { apiClient } from './client';
import { deploymentFields, deploymentOf, instanceApi, nodesFromDNS } from './instances';

describe('deploymentOf', () => {
  it.each([
    [{ type: 'standard', node_source: 'none' }, 'standard'],
    [{ type: 'standard', node_source: 'static' }, 'standardCluster'],
    [{ type: 'decoupled', node_source: 'static' }, 'decoupled'],
    [{ type: 'standard', node_source: 'dns' }, 'standardCluster'],
    [{ type: 'decoupled', node_source: 'dns' }, 'decoupled'],
    // An older backend names no source.
    [{ type: 'standard' }, 'standard'],
    [{ type: 'decoupled' }, 'decoupled'],
    [{}, undefined],
  ] as const)('reads %j as %s', (instance, deployment) => {
    expect(deploymentOf(instance)).toBe(deployment);
  });
});

describe('deploymentFields', () => {
  it.each(['standard', 'standardCluster', 'decoupled'] as const)(
    'are read back as the %s they are sent for',
    (deployment) => {
      expect(deploymentOf(deploymentFields(deployment))).toBe(deployment);
      expect(deploymentOf(deploymentFields(deployment, true))).toBe(deployment);
      // A gateway on its own has no nodes to find.
      expect(nodesFromDNS(deploymentFields(deployment, true))).toBe(deployment !== 'standard');
      expect(nodesFromDNS(deploymentFields(deployment))).toBe(false);
    }
  );
});

// The nodes page hands the router's $id, which comes decoded, to
// instanceApi.get. The id is one segment of the address, as in nodeApi: a
// slash in it would send the user's token to another endpoint of the API.
describe('instanceApi ids', () => {
  const sent: string[] = [];
  const adapter = apiClient.defaults.adapter;
  beforeAll(() => {
    apiClient.defaults.adapter = async (config) => {
      sent.push(apiClient.getUri(config));
      return { data: {}, status: 200, statusText: 'OK', headers: {}, config };
    };
  });
  afterAll(() => {
    apiClient.defaults.adapter = adapter;
  });

  const id = 'x/../../teams';
  const instance = '/api/v1/instances/x%2F..%2F..%2Fteams';
  const calls: [string, () => Promise<unknown>, string][] = [
    ['get', () => instanceApi.get(id), instance],
    ['update', () => instanceApi.update(id, {}), instance],
    ['dependencies', () => instanceApi.dependencies(id), instance + '/dependencies'],
    ['delete', () => instanceApi.delete(id), instance],
    ['testConnection', () => instanceApi.testConnection(id), instance + '/test'],
  ];

  it.each(calls)('%s stays on the instance it names', async (_, call, path) => {
    await call();
    // Where a browser sends it: the dot segments of a path are resolved.
    expect(new URL(sent[sent.length - 1], 'http://dashboard.test').pathname).toBe(path);
  });
});

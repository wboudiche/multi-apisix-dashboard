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
import axios from 'axios';
import { beforeAll, describe, expect, it, vi } from 'vitest';

import type { CreateNodeRequest, Node, NodeWithStatus } from './nodes';

type NodesModule = typeof import('./nodes');

// Importing the module reaches apiClient, whose stores read localStorage as
// they load, and this suite runs in node. Same stand-in as client.test.ts.
vi.stubGlobal('localStorage', {
  getItem: () => null,
  setItem: () => {},
  removeItem: () => {},
  clear: () => {},
});

let nodeApi: NodesModule['nodeApi'];
let getNodeConflict: NodesModule['getNodeConflict'];
let NODE_CONFLICT: NodesModule['NODE_CONFLICT'];
const sent: string[] = [];
let body: unknown;
let statusCode = 200;

beforeAll(async () => {
  const { apiClient } = await import('./client');
  ({ nodeApi, getNodeConflict, NODE_CONFLICT } = await import('./nodes'));
  apiClient.defaults.adapter = async (config) => {
    sent.push(apiClient.getUri(config));
    return {
      data: body,
      status: statusCode,
      statusText: 'OK',
      headers: {},
      config,
    };
  };
});

const mockNode: Node = {
  id: 'node-1',
  instance_id: 'test-id',
  name: 'Test Node',
  description: 'Test node description',
  control_api_url: 'http://localhost:9180',
  gateway_url: 'http://localhost:9080',
  enabled: true,
  disabled_at: null,
  created_at: '2024-01-01T00:00:00Z',
  updated_at: '2024-01-01T00:00:00Z',
};

const mockNodeWithStatus: NodeWithStatus = {
  ...mockNode,
  status: {
    state: 'healthy',
    last_check_at: '2024-01-01T00:00:00Z',
    control_api: {
      reachable: true,
      latency_ms: 10,
    },
    gateway: {
      state: 'up',
      latency_ms: 5,
    },
    config: {
      state: 'in_sync',
      routes_state: 'in_sync',
      services_state: 'in_sync',
      upstreams_state: 'in_sync',
      drift_cycles: 0,
      max_index_routes: 10,
      max_index_services: 5,
      max_index_upstreams: 3,
    },
    plugins: {
      state: 'same',
    },
    disabled_reminder: false,
  },
};

describe('nodeApi.list', () => {
  it('constructs URL with instance ID', async () => {
    body = [mockNodeWithStatus];
    statusCode = 200;
    await nodeApi.list('test-id');
    expect(sent[sent.length - 1]).toBe('/api/v1/instances/test-id/nodes');
  });

  it('returns parsed node list', async () => {
    body = [mockNodeWithStatus];
    statusCode = 200;
    const result = await nodeApi.list('test-id');
    expect(result).toEqual([mockNodeWithStatus]);
  });
});

describe('nodeApi.get', () => {
  it('constructs URL with instance ID and node ID', async () => {
    body = mockNodeWithStatus;
    statusCode = 200;
    await nodeApi.get('test-id', 'node-1');
    expect(sent[sent.length - 1]).toBe('/api/v1/instances/test-id/nodes/node-1');
  });

  it('returns the node', async () => {
    body = mockNodeWithStatus;
    statusCode = 200;
    const result = await nodeApi.get('test-id', 'node-1');
    expect(result).toEqual(mockNodeWithStatus);
  });
});

describe('nodeApi.create', () => {
  it('posts to correct URL', async () => {
    body = { node: mockNode };
    statusCode = 200;
    const req: CreateNodeRequest = {
      name: 'Test Node',
      control_api_url: 'http://localhost:9180',
    };
    await nodeApi.create('test-id', req);
    expect(sent[sent.length - 1]).toBe('/api/v1/instances/test-id/nodes');
  });

  it('returns created node', async () => {
    body = { node: mockNode };
    statusCode = 200;
    const req: CreateNodeRequest = {
      name: 'Test Node',
      control_api_url: 'http://localhost:9180',
    };
    const result = await nodeApi.create('test-id', req);
    expect(result).toEqual(mockNode);
  });

  it('returns why the connection test of the new node failed', async () => {
    body = { node: mockNode, connection_warning: 'no such host' };
    statusCode = 201;
    const result = await nodeApi.create('test-id', {
      name: 'Test Node',
      control_api_url: 'http://localhost:9180',
    });
    expect(result).toEqual({ ...mockNode, connection_warning: 'no such host' });
  });
});

describe('nodeApi.update', () => {
  it('constructs URL with instance ID and node ID', async () => {
    body = mockNode;
    statusCode = 200;
    await nodeApi.update('test-id', 'node-1', { name: 'Updated Node' });
    expect(sent[sent.length - 1]).toBe('/api/v1/instances/test-id/nodes/node-1');
  });

  it('returns updated node', async () => {
    body = mockNode;
    statusCode = 200;
    const result = await nodeApi.update('test-id', 'node-1', { name: 'Updated Node' });
    expect(result).toEqual(mockNode);
  });
});

describe('nodeApi.delete', () => {
  it('constructs URL with instance ID and node ID', async () => {
    body = undefined;
    statusCode = 204;
    await nodeApi.delete('test-id', 'node-1');
    expect(sent[sent.length - 1]).toBe('/api/v1/instances/test-id/nodes/node-1');
  });
});

describe('nodeApi.test', () => {
  it('posts to test endpoint', async () => {
    body = { reachable: true, status_code: 200, duration_ms: 3 };
    statusCode = 200;
    await nodeApi.test('test-id', 'node-1');
    expect(sent[sent.length - 1]).toBe('/api/v1/instances/test-id/nodes/node-1/test');
  });

  it('returns what the test found, a node that does not answer included', async () => {
    body = { reachable: false, duration_ms: 10000, error: 'timeout' };
    statusCode = 200;
    const result = await nodeApi.test('test-id', 'node-1');
    expect(result).toEqual({ reachable: false, duration_ms: 10000, error: 'timeout' });
  });
});

// The router hands a page's $id over decoded. Each id is one segment of the
// address, as clusterApi.get writes it: a slash, a ? or a # in it would send
// the user's token to another endpoint of the API.
describe('nodeApi ids', () => {
  const instanceId = 'x/../../teams';
  const nodeId = 'n/../../../users?a#b';
  const nodes = '/api/v1/instances/x%2F..%2F..%2Fteams/nodes';
  const node = nodes + '/n%2F..%2F..%2F..%2Fusers%3Fa%23b';
  const calls: [string, () => Promise<unknown>, string][] = [
    ['list', () => nodeApi.list(instanceId), nodes],
    ['get', () => nodeApi.get(instanceId, nodeId), node],
    ['create', () => nodeApi.create(instanceId, {} as CreateNodeRequest), nodes],
    ['update', () => nodeApi.update(instanceId, nodeId, {}), node],
    ['delete', () => nodeApi.delete(instanceId, nodeId), node],
    ['test', () => nodeApi.test(instanceId, nodeId), node + '/test'],
  ];

  it.each(calls)('%s stays on the instance and node it names', async (_, call, path) => {
    body = [];
    statusCode = 200;
    await call();
    // Where a browser sends it: the dot segments of a path are resolved.
    expect(new URL(sent[sent.length - 1], 'http://dashboard.test').pathname).toBe(path);
  });
});

describe('getNodeConflict', () => {
  it('returns null for non-409 errors', () => {
    const error = new Error('Network error');
    expect(getNodeConflict(error)).toBeNull();
  });

  it('returns null for non-axios errors', () => {
    const error = new Error('Something went wrong');
    expect(getNodeConflict(error)).toBeNull();
  });

  it('returns null for axios errors with non-409 status', () => {
    const error = {
      isAxiosError: true,
      response: {
        status: 500,
        data: { error: 'Internal server error' },
      },
    };
    // Mock axios.isAxiosError to return true
    vi.spyOn(axios, 'isAxiosError').mockReturnValue(true);
    expect(getNodeConflict(error as never)).toBeNull();
  });

  it('returns payload for 409 errors', () => {
    const conflictPayload = {
      code: NODE_CONFLICT.duplicateName,
      error: 'Node name already exists',
      conflicting_node: 'node-1',
    };
    const error = {
      isAxiosError: true,
      response: {
        status: 409,
        data: conflictPayload,
      },
    };
    vi.spyOn(axios, 'isAxiosError').mockReturnValue(true);
    expect(getNodeConflict(error as never)).toEqual(conflictPayload);
  });

  it('returns null for 409 errors without response data', () => {
    const error = {
      isAxiosError: true,
      response: {
        status: 409,
        data: null,
      },
    };
    vi.spyOn(axios, 'isAxiosError').mockReturnValue(true);
    expect(getNodeConflict(error as never)).toBeNull();
  });
});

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

import type { ClusterNode, InstanceCluster } from '@/apis/cluster';

import { defaultTargetOf, testHostOf } from './route-test-target';

const node = (id: string, over: Partial<ClusterNode> = {}) =>
  ({ id, name: id, enabled: true, has_gateway: true, ...over }) as ClusterNode;

const cluster = (has_gateway: boolean, nodes: ClusterNode[]) =>
  ({ has_gateway, nodes }) as InstanceCluster;

describe('defaultTargetOf', () => {
  it('is the gateway of the instance when it has one', () => {
    expect(defaultTargetOf(cluster(true, [node('a')]))).toBeNull();
  });

  it('is the first node that can be tested when it has none', () => {
    const nodes = [node('off', { enabled: false }), node('bare', { has_gateway: false }), node('a')];
    expect(defaultTargetOf(cluster(false, nodes))).toEqual({ type: 'node', node_id: 'a' });
  });

  it('is left to the backend to refuse when nothing can be tested', () => {
    expect(defaultTargetOf(cluster(false, [node('bare', { has_gateway: false })]))).toBeNull();
    expect(defaultTargetOf(undefined)).toBeNull();
  });
});

describe('testHostOf', () => {
  it('is the first host that can be sent as it is', () => {
    expect(testHostOf({ host: 'a.example.com' })).toBe('a.example.com');
    expect(testHostOf({ hosts: ['*.example.com', 'b.example.org'] })).toBe('b.example.org');
  });

  it('is the wildcard of a route that has nothing else', () => {
    expect(testHostOf({ host: '*.example.com' })).toBe('*.example.com');
    expect(testHostOf({ hosts: ['*.example.com', '*.example.org'] })).toBe('*.example.com');
  });

  it('is nothing for a route bound to no host', () => {
    expect(testHostOf({})).toBeUndefined();
    expect(testHostOf({ host: '', hosts: [] })).toBeUndefined();
    expect(testHostOf(null)).toBeUndefined();
  });
});

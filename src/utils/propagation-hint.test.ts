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

import type { ClusterNode } from '@/apis/cluster';
import type { RouteTestResultItem } from '@/apis/route-test';

import { nodesMaybeBehind } from './propagation-hint';

const node = (id: string, routes: ClusterNode['routes_state'], enabled = true): ClusterNode => ({
  id,
  name: `name-${id}`,
  enabled,
  state: 'healthy',
  control_reachable: true,
  disabled_at: null,
  disabled_reminder: false,
  has_gateway: true,
  routes_state: routes,
});

const result = (id: string | undefined, status: number, target: 'node' | 'instance' = 'node'): RouteTestResultItem => ({
  target,
  node_id: id,
  node_name: id ? `n-${id}` : undefined,
  status,
  status_text: '',
  headers: {},
  body: '',
  duration_ms: 1,
});

describe('nodesMaybeBehind', () => {
  const nodes = [node('a', 'in_sync'), node('b', 'drift_pending'), node('c', 'drift'), node('d', 'unknown'), node('e', 'drift', false)];

  it('names the nodes that answered 404 while their routes are not in sync', () => {
    const got = nodesMaybeBehind(
      [result('a', 404), result('b', 404), result('c', 404), result('d', 404)],
      nodes
    );
    expect(got).toEqual(['n-b', 'n-c', 'n-d']);
  });

  it('ignores other statuses, the instance gateway, unknown and disabled nodes', () => {
    expect(
      nodesMaybeBehind(
        [result('b', 200), result('b', 500), result(undefined, 404, 'instance'), result('ghost', 404), result('e', 404)],
        nodes
      )
    ).toEqual([]);
  });
});

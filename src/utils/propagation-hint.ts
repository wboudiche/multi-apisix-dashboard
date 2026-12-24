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
import type { ClusterNode } from '@/apis/cluster';
import type { RouteTestResultItem } from '@/apis/route-test';

/**
 * The nodes a route test answered 404 on whose routes are not in sync with
 * the reference (spec v3.1 §7): a route just saved may not have reached them
 * yet, which a 404 right after a save cannot tell from a route that does not
 * exist. Returns their names, in the results' order. A node the cluster view
 * does not know, or whose routes are in sync, is not one.
 */
export const nodesMaybeBehind = (
  results: RouteTestResultItem[],
  nodes: ClusterNode[]
): string[] => {
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const names: string[] = [];
  for (const result of results) {
    if (result.status !== 404 || result.target !== 'node' || !result.node_id) continue;
    const node = byId.get(result.node_id);
    if (!node || !node.enabled || node.routes_state === 'in_sync') continue;
    names.push(result.node_name || node.name);
  }
  return names;
};

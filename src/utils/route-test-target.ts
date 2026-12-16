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
import type { ClusterNode, InstanceCluster } from '@/apis/cluster';
import type { RouteTestTarget } from '@/apis/route-test';

/**
 * The nodes a route test can go through: enabled, with a traffic address,
 * which the cluster view flags without giving it.
 */
export const testableNodesOf = (cluster: InstanceCluster | undefined): ClusterNode[] =>
  (cluster?.nodes ?? []).filter((node) => node.enabled && node.has_gateway);

/**
 * The target of a test nothing was picked for: null, the instance's own
 * gateway, as before nodes existed. A cluster may have none, as its load
 * balancer is optional: the backend would refuse every test of it, so its
 * first node that can be tested is the target then.
 */
export const defaultTargetOf = (cluster: InstanceCluster | undefined): RouteTestTarget | null => {
  if (!cluster || cluster.has_gateway) return null;
  const [first] = testableNodesOf(cluster);
  return first ? { type: 'node', node_id: first.id } : null;
};

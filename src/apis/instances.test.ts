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

import { deploymentFields, deploymentOf, nodesFromDNS } from './instances';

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

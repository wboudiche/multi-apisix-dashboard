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
import { cleanup, render, screen } from '@testing-library/react';
import { getDefaultStore } from 'jotai';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { Instance } from '@/apis/instances';
import { instancesAtom } from '@/stores/instance';

import { ManageNodesLink } from './ManageNodesLink';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

type RouteAnchorProps = { to: string; params: { id: string }; children: React.ReactNode };
vi.mock('@/components/Btn', () => ({
  RouteAnchor: ({ to, params, children }: RouteAnchorProps) => (
    <a href={to.replace('$id', params.id)}>{children}</a>
  ),
}));

let isSuperAdmin = true;
vi.mock('@/hooks/usePermission', () => ({ usePermission: () => ({ isSuperAdmin }) }));

const instance = (id: string, kind: Pick<Instance, 'type' | 'node_source'>) =>
  ({ id, ...kind }) as Instance;

const linkOf = (id: string) => {
  render(<ManageNodesLink instanceId={id} />);
  return screen.queryByRole('link')?.getAttribute('href');
};

describe('ManageNodesLink', () => {
  beforeEach(() => {
    isSuperAdmin = true;
    getDefaultStore().set(instancesAtom, [
      instance('alone', { type: 'standard', node_source: 'none' }),
      instance('by-hand', { type: 'standard', node_source: 'static' }),
      instance('by-dns', { type: 'standard', node_source: 'dns' }),
      instance('cp', { type: 'decoupled', node_source: 'static' }),
    ]);
  });
  afterEach(cleanup);

  it.each(['by-hand', 'by-dns', 'cp'])('leads to the nodes of a cluster: %s', (id) => {
    expect(linkOf(id)).toBe(`/instances/${id}/nodes`);
  });

  it.each(['alone', 'not-listed', ''])('is not there for what is no cluster: "%s"', (id) => {
    expect(linkOf(id)).toBeUndefined();
  });

  it('is only for the super admin', () => {
    isSuperAdmin = false;
    expect(linkOf('cp')).toBeUndefined();
  });
});

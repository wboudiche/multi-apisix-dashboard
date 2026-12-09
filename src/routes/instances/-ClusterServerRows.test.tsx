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
import { MantineProvider, Table } from '@mantine/core';
import { cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { InstanceNodeHealth } from '@/apis/instances';

import { ClusterServerRows } from './-ClusterServerRows';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

const server = (name: string, more: Partial<InstanceNodeHealth> = {}): InstanceNodeHealth => ({
  id: name,
  name,
  enabled: true,
  state: 'healthy',
  disabled_at: null,
  disabled_reminder: false,
  ...more,
});

const show = (nodes: InstanceNodeHealth[], fromDNS = false) =>
  render(
    <MantineProvider env="test">
      <Table>
        <Table.Tbody>
          <ClusterServerRows nodes={nodes} fromDNS={fromDNS} />
        </Table.Tbody>
      </Table>
    </MantineProvider>
  );

describe('ClusterServerRows', () => {
  afterEach(cleanup);

  it('lists the servers in the order they were added, with how each one is', () => {
    show([
      server('gw1b', {
        admin_api_url: 'http://gw1b:9180',
        admin_api_state: 'down',
        config_state: 'drift',
      }),
      server('gw1', {
        admin_api_url: 'http://gw1:9180',
        admin_api_state: 'up',
        config_state: 'in_sync',
      }),
    ]);

    const [first, second, ...others] = screen.getAllByTestId('cluster-server');
    expect(others).toEqual([]);
    expect(within(first).getByText('gw1')).toBeInTheDocument();
    expect(within(first).getByText('http://gw1:9180')).toBeInTheDocument();
    expect(within(first).getByText('nodes.adminApi.up')).toBeInTheDocument();
    expect(within(second).getByText('gw1b')).toBeInTheDocument();
    expect(within(second).getByText('nodes.adminApi.down')).toBeInTheDocument();
  });

  it('greys a disabled server out', () => {
    show([server('off', { enabled: false, state: 'disabled' }), server('on')]);

    const [on, off] = screen.getAllByTestId('cluster-server');
    expect(on.style.opacity).toBe('');
    expect(off.style.opacity).toBe('0.6');
  });

  it('offers no button: servers are added on the nodes page, and the last one ends the frame', () => {
    show([server('b'), server('a')]);

    expect(screen.queryByRole('button')).toBeNull();
    const [a, b] = screen.getAllByTestId('cluster-server');
    expect(within(a).getByText('a')).toBeInTheDocument();
    expect(a).not.toHaveClass('cluster-frame-end');
    expect(b).toHaveClass('cluster-frame-end');
  });

  it('shows nothing for a cluster that has no server yet', () => {
    show([]);

    expect(screen.queryByTestId('cluster-server')).toBeNull();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('lists the servers found by DNS in the order of their names', () => {
    show([server('a'), server('b')], true);

    const [a, b] = screen.getAllByTestId('cluster-server');
    expect(within(a).getByText('a')).toBeInTheDocument();
    expect(a).not.toHaveClass('cluster-frame-end');
    expect(b).toHaveClass('cluster-frame-end');
  });
});

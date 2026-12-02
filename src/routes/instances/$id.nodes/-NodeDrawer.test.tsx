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
import { MantineProvider } from '@mantine/core';
import { cleanup, render as rtlRender, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { TypeSync } from './-NodeDrawer';

const render = (ui: React.ReactElement) => rtlRender(<MantineProvider>{ui}</MantineProvider>);

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) => (opts ? `${key}:${JSON.stringify(opts)}` : key),
  }),
}));

vi.mock('@/components/ConfigSyncBadge', () => ({
  ConfigSyncBadge: ({ state }: { state: string }) => <span>{state}</span>,
}));

describe('TypeSync', () => {
  afterEach(cleanup);

  it('names the resources that differ, with how many more', () => {
    render(
      <TypeSync state="drift" maxIndex={120} diff={{ ids: ['r7', 'r9'], total: 5 }} />
    );

    const diff = screen.getByTestId('node-config-diff');
    expect(diff.textContent).toContain('nodes.drawer.differing:{"total":5}');
    expect(screen.getByText('r7')).toBeTruthy();
    expect(screen.getByText('r9')).toBeTruthy();
    expect(diff.textContent).toContain('nodes.drawer.differingMore:{"count":3}');
    expect(screen.getByText('nodes.drawer.maxRevision:{"index":120}')).toBeTruthy();
  });

  it('lists nothing for a type in sync', () => {
    render(<TypeSync state="in_sync" maxIndex={120} />);

    expect(screen.queryByTestId('node-config-diff')).toBeNull();
  });

  it('shows no "more" when every differing id is listed', () => {
    render(<TypeSync state="drift_pending" maxIndex={3} diff={{ ids: ['u3'], total: 1 }} />);

    expect(screen.getByTestId('node-config-diff').textContent).not.toContain('differingMore');
  });
});

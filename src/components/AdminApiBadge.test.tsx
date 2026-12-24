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
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { AdminApiState } from '@/apis/nodes';

import { AdminApiBadge } from './AdminApiBadge';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

describe('AdminApiBadge', () => {
  afterEach(cleanup);

  it.each([
    ['up', 'nodes.adminApi.up'],
    ['down', 'nodes.adminApi.down'],
    ['key_refused', 'nodes.adminApi.keyRefused'],
    ['not_verified', 'nodes.adminApi.notVerified'],
    ['different', 'nodes.adminApi.different'],
    ['not_configured', '—'],
    [undefined, 'nodes.status.unknown'],
    // From a newer backend.
    ['something_else' as AdminApiState, 'nodes.status.unknown'],
  ] as [AdminApiState | undefined, string][])('shows %s as %s', (state, text) => {
    render(
      <MantineProvider>
        <AdminApiBadge state={state} />
      </MantineProvider>
    );
    expect(screen.getByText(text)).toBeInTheDocument();
  });
});

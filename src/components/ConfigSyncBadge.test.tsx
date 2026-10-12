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
import { render, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import type { ConfigSyncState } from '@/apis/nodes';

import { ConfigSyncBadge } from './ConfigSyncBadge';

// Mock react-i18next
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) =>
      opts ? JSON.stringify(opts) : key,
  }),
}));

// Mock Mantine components
vi.mock('@mantine/core', () => ({
  Badge: ({ children, 'aria-label': ariaLabel }: { children: React.ReactNode; 'aria-label': string }) => (
    <div role="status" aria-label={ariaLabel}>
      {children}
    </div>
  ),
  Group: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  ThemeIcon: ({ children }: { children: React.ReactNode }) => <span>{children}</span>,
}));

describe('ConfigSyncBadge', () => {
  it('renders in_sync state', () => {
    const { container } = render(<ConfigSyncBadge state="in_sync" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.configSync.in_sync');
    expect(badge.textContent).toContain('nodes.configSync.in_sync');
  });

  it('renders drift_pending state', () => {
    const { container } = render(<ConfigSyncBadge state="drift_pending" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.configSync.drift_pending');
    expect(badge.textContent).toContain('nodes.configSync.drift_pending');
  });

  it('renders drift state', () => {
    const { container } = render(<ConfigSyncBadge state="drift" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.configSync.drift');
    expect(badge.textContent).toContain('nodes.configSync.drift');
  });

  it('renders too_large state', () => {
    const { container } = render(<ConfigSyncBadge state="too_large" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.configSync.too_large');
    expect(badge.textContent).toContain('nodes.configSync.too_large');
  });

  it('renders na state', () => {
    const { container } = render(<ConfigSyncBadge state="na" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.configSync.na');
    expect(badge.textContent).toContain('nodes.configSync.na');
  });

  it('renders unknown state', () => {
    const { container } = render(<ConfigSyncBadge state="unknown" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.configSync.unknown');
    expect(badge.textContent).toContain('nodes.configSync.unknown');
  });

  it('includes text content for all states', () => {
    const states: ConfigSyncState[] = [
      'in_sync',
      'drift_pending',
      'drift',
      'too_large',
      'na',
      'unknown',
    ];
    
    states.forEach((state) => {
      const { container, unmount } = render(<ConfigSyncBadge state={state} />);
      const badge = within(container).getByRole('status');
      expect(badge.textContent).toBeTruthy();
      expect(badge.textContent?.length).toBeGreaterThan(0);
      unmount(); // Clean up after each render
    });
  });
});

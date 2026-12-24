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

import type { ClusterHealth } from '@/apis/nodes';

import { ClusterHealthBadge } from './ClusterHealthBadge';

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

describe('ClusterHealthBadge', () => {
  it('returns null for absent health state', () => {
    const { container } = render(<ClusterHealthBadge health="absent" />);
    expect(container).toBeEmptyDOMElement();
  });

  it('renders unknown state', () => {
    const { container } = render(<ClusterHealthBadge health="unknown" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.clusterHealth.unknown');
    expect(badge.textContent).toContain('nodes.clusterHealth.unknown');
  });

  it('renders critical state', () => {
    const { container } = render(<ClusterHealthBadge health="critical" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.clusterHealth.critical');
    expect(badge.textContent).toContain('nodes.clusterHealth.critical');
  });

  it('renders degraded state', () => {
    const { container } = render(<ClusterHealthBadge health="degraded" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.clusterHealth.degraded');
    expect(badge.textContent).toContain('nodes.clusterHealth.degraded');
  });

  it('renders healthy state', () => {
    const { container } = render(<ClusterHealthBadge health="healthy" />);
    expect(container).not.toBeEmptyDOMElement();
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.clusterHealth.healthy');
    expect(badge.textContent).toContain('nodes.clusterHealth.healthy');
  });

  // A newer backend may answer a state this screen does not know: the page
  // stays up and the badge says unknown. It used to throw, and the overview
  // was replaced by its error page.
  it('reads a state it does not know as unknown', () => {
    const { container } = render(
      <ClusterHealthBadge health={'maintenance' as ClusterHealth} />
    );
    const badge = within(container).getByRole('status');
    expect(badge).toHaveAttribute('aria-label', 'nodes.clusterHealth.unknown');
    expect(badge.textContent).toContain('nodes.clusterHealth.unknown');
  });

  it('includes text content for all non-absent states', () => {
    const states: ClusterHealth[] = ['unknown', 'critical', 'degraded', 'healthy'];
    
    states.forEach((health) => {
      const { container, unmount } = render(<ClusterHealthBadge health={health} />);
      const badge = within(container).getByRole('status');
      expect(badge.textContent).toBeTruthy();
      expect(badge.textContent?.length).toBeGreaterThan(0);
      unmount(); // Clean up after each render
    });
  });
});

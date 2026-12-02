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

import type { NodeState } from '@/apis/nodes';

import { NodeStatusBadge } from './NodeStatusBadge';

// Mock react-i18next
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) =>
      opts ? JSON.stringify(opts) : key,
  }),
}));

// Mock Mantine components to avoid complex setup
vi.mock('@mantine/core', () => ({
  Badge: ({ children, 'aria-label': ariaLabel }: { children: React.ReactNode; 'aria-label': string }) => (
    <div role="status" aria-label={ariaLabel}>
      {children}
    </div>
  ),
  Group: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  ThemeIcon: ({ children }: { children: React.ReactNode }) => <span>{children}</span>,
  Tooltip: ({ children, label }: { children: React.ReactNode; label: string }) => (
    <div title={label}>{children}</div>
  ),
}));

describe('NodeStatusBadge', () => {
  it('renders unknown state', () => {
    const { container } = render(<NodeStatusBadge state="unknown" />);
    expect(container).not.toBeEmptyDOMElement();
    expect(within(container).getByRole('status')).toHaveAttribute('aria-label', 'nodes.status.unknown');
  });

  it('renders healthy state', () => {
    const { container } = render(<NodeStatusBadge state="healthy" />);
    expect(container).not.toBeEmptyDOMElement();
    expect(within(container).getByRole('status')).toHaveAttribute('aria-label', 'nodes.status.healthy');
  });

  it('renders degraded state without reason', () => {
    const { container } = render(<NodeStatusBadge state="degraded" />);
    expect(container).not.toBeEmptyDOMElement();
    expect(within(container).getByRole('status')).toHaveAttribute('aria-label', 'nodes.status.degraded');
  });

  it('renders degraded state with reason and tooltip', () => {
    const { container } = render(
      <NodeStatusBadge state="degraded" reason="Gateway unreachable" />
    );
    expect(container).not.toBeEmptyDOMElement();
    expect(within(container).getByRole('status')).toHaveAttribute('aria-label', 'nodes.status.degraded');
    // Tooltip is rendered via title attribute
    expect(container.querySelector('[title="Gateway unreachable"]')).toBeTruthy();
  });

  it('says the reason the backend sends in words', () => {
    for (const [code, key] of [
      ['control_api_down', 'nodes.degradedReason.controlApiDown'],
      ['gateway_down', 'nodes.degradedReason.gatewayDown'],
      ['gateway_tls_error', 'nodes.degradedReason.gatewayTlsError'],
    ]) {
      const { container, unmount } = render(<NodeStatusBadge state="degraded" reason={code} />);
      expect(container.querySelector(`[title="${key}"]`)).toBeTruthy();
      unmount();
    }
  });

  it('renders unreachable state', () => {
    const { container } = render(<NodeStatusBadge state="unreachable" />);
    expect(container).not.toBeEmptyDOMElement();
    expect(within(container).getByRole('status')).toHaveAttribute('aria-label', 'nodes.status.unreachable');
  });

  it('renders disabled state', () => {
    const { container } = render(<NodeStatusBadge state="disabled" />);
    expect(container).not.toBeEmptyDOMElement();
    expect(within(container).getByRole('status')).toHaveAttribute('aria-label', 'nodes.status.disabled');
  });

  it('renders text content for each state', () => {
    const states: NodeState[] = ['unknown', 'healthy', 'degraded', 'unreachable', 'disabled'];
    
    states.forEach((state) => {
      const { container, unmount } = render(<NodeStatusBadge state={state} />);
      const badge = within(container).getByRole('status');
      // Badge should have text content (the i18n key or translated value)
      expect(badge.textContent).toBeTruthy();
      expect(badge.textContent).toContain(`nodes.status.${state}`);
      unmount(); // Clean up after each render
    });
  });
});

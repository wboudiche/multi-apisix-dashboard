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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup,render, screen, within } from '@testing-library/react';
import { afterEach,describe, expect, it, vi } from 'vitest';

import type { NodeWithStatus } from '@/apis/nodes';

import { RouteTestTargetSelector } from './RouteTestTargetSelector';

// Mock react-i18next
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) => {
      if (opts) {
        return `${key}:${JSON.stringify(opts)}`;
      }
      return key;
    },
  }),
}));

// Mock Mantine components
vi.mock('@mantine/core', () => {
  const MockRadio = ({ value, label, disabled }: { value: string; label: React.ReactNode; disabled?: boolean }) => (
    <div data-testid={`radio-${value}`} data-disabled={disabled}>
      <input type="radio" value={value} disabled={disabled} />
      <label>{label}</label>
    </div>
  );
  MockRadio.displayName = 'Radio';
  MockRadio.Group = ({ children, value, onChange }: { children: React.ReactNode; value: string; onChange: (v: string) => void }) => (
    <div data-testid="radio-group" data-value={value} onClick={() => onChange('test')}>
      {children}
    </div>
  );
  MockRadio.Group.displayName = 'Radio.Group';

  return {
    Badge: ({ children }: { children: React.ReactNode }) => <span>{children}</span>,
    Group: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
    Radio: MockRadio,
    Select: ({ value, placeholder }: { value: string | null; placeholder: string }) => (
      <select data-testid="node-select" value={value ?? ''}>
        <option value="">{placeholder}</option>
      </select>
    ),
    Stack: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
    Text: ({ children }: { children: React.ReactNode }) => <span>{children}</span>,
    Tooltip: ({ children, label }: { children: React.ReactNode; label: string }) => (
      <div title={label}>{children}</div>
    ),
  };
});

// Mock the nodes API
vi.mock('@/apis/nodes', () => ({
  nodeApi: {
    list: vi.fn(() => Promise.resolve([])),
  },
}));

const createQueryClient = () => new QueryClient({
  defaultOptions: {
    queries: { retry: false },
  },
});

const mockNodes: NodeWithStatus[] = [
  {
    id: 'node-1',
    instance_id: 'inst-1',
    name: 'Node 1',
    description: '',
    control_api_url: 'http://node1:9180',
    gateway_url: 'http://node1:9080',
    enabled: true,
    disabled_at: null,
    created_at: null,
    updated_at: null,
  },
  {
    id: 'node-2',
    instance_id: 'inst-1',
    name: 'Node 2',
    description: '',
    control_api_url: 'http://node2:9180',
    gateway_url: 'http://node2:9080',
    enabled: true,
    disabled_at: null,
    created_at: null,
    updated_at: null,
  },
  {
    id: 'node-3',
    instance_id: 'inst-1',
    name: 'Node 3 (disabled)',
    description: '',
    control_api_url: 'http://node3:9180',
    gateway_url: 'http://node3:9080',
    enabled: false,
    disabled_at: null,
    created_at: null,
    updated_at: null,
  },
];

describe('RouteTestTargetSelector', () => {
  afterEach(() => {
    cleanup();
  });

  it('renders three radio options', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['nodes', 'inst-1'], mockNodes);

    const { container } = render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector
          instanceId="inst-1"
          method="GET"
          value={null}
          onChange={() => {}}
        />
      </QueryClientProvider>
    );

    expect(within(container).getByTestId('radio-instance')).toBeTruthy();
    expect(within(container).getByTestId('radio-node')).toBeTruthy();
    expect(within(container).getByTestId('radio-all_nodes')).toBeTruthy();
  });

  it('disables "All Nodes" for POST method', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['nodes', 'inst-1'], mockNodes);

    const { container } = render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector
          instanceId="inst-1"
          method="POST"
          value={null}
          onChange={() => {}}
        />
      </QueryClientProvider>
    );

    const allNodesRadio = within(container).getByTestId('radio-all_nodes');
    expect(allNodesRadio.getAttribute('data-disabled')).toBe('true');
  });

  it('disables "All Nodes" for PUT method', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['nodes', 'inst-1'], mockNodes);

    const { container } = render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector
          instanceId="inst-1"
          method="PUT"
          value={null}
          onChange={() => {}}
        />
      </QueryClientProvider>
    );

    const allNodesRadio = within(container).getByTestId('radio-all_nodes');
    expect(allNodesRadio.getAttribute('data-disabled')).toBe('true');
  });

  it('disables "All Nodes" for DELETE method', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['nodes', 'inst-1'], mockNodes);

    const { container } = render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector
          instanceId="inst-1"
          method="DELETE"
          value={null}
          onChange={() => {}}
        />
      </QueryClientProvider>
    );

    const allNodesRadio = within(container).getByTestId('radio-all_nodes');
    expect(allNodesRadio.getAttribute('data-disabled')).toBe('true');
  });

  it('enables "All Nodes" for GET method', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['nodes', 'inst-1'], mockNodes);

    const { container } = render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector
          instanceId="inst-1"
          method="GET"
          value={null}
          onChange={() => {}}
        />
      </QueryClientProvider>
    );

    const allNodesRadio = within(container).getByTestId('radio-all_nodes');
    expect(allNodesRadio.getAttribute('data-disabled')).not.toBe('true');
  });

  it('renders node dropdown when "Specific Node" is selected', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['nodes', 'inst-1'], mockNodes);

    render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector
          instanceId="inst-1"
          method="GET"
          value={{ type: 'node', node_id: 'node-1' }}
          onChange={() => {}}
        />
      </QueryClientProvider>
    );

    expect(screen.getByTestId('node-select')).toBeTruthy();
  });

  it('does not render when no testable nodes exist', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['nodes', 'inst-1'], []);

    const { container } = render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector
          instanceId="inst-1"
          method="GET"
          value={null}
          onChange={() => {}}
        />
      </QueryClientProvider>
    );

    expect(container.firstChild).toBeNull();
  });
});

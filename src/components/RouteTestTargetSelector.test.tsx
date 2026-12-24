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
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { ClusterNode, InstanceCluster } from '@/apis/cluster';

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
  // Named on its own const: TypeScript does not type a property set on a
  // property (MockRadio.Group.displayName).
  const RadioGroup = ({ children, value, onChange }: { children: React.ReactNode; value: string; onChange: (v: string) => void }) => (
    <div
      data-testid="radio-group"
      data-value={value}
      onClick={(e) => onChange((e.target as HTMLInputElement).value)}
    >
      {children}
    </div>
  );
  RadioGroup.displayName = 'Radio.Group';
  MockRadio.Group = RadioGroup;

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

// The nodes come from the cluster view, which every role reads.
vi.mock('@/apis/cluster', () => ({
  clusterApi: {
    get: vi.fn(() => Promise.resolve({ nodes: [] })),
  },
}));

let isSuperAdmin = true;
vi.mock('@/hooks/usePermission', () => ({
  usePermission: () => ({ isSuperAdmin }),
}));

const createQueryClient = () => new QueryClient({
  defaultOptions: {
    queries: { retry: false },
  },
});

const clusterNode = (id: string, name: string, enabled: boolean, hasGateway: boolean): ClusterNode => ({
  id,
  name,
  enabled,
  has_gateway: hasGateway,
  state: enabled ? 'healthy' : 'disabled',
  control_reachable: enabled,
  disabled_at: null,
  disabled_reminder: false,
});

const withNodes = (nodes: ClusterNode[]): InstanceCluster => ({
  instance_id: 'inst-1',
  type: 'decoupled',
  has_gateway: true,
  cluster_health: 'healthy',
  nodes_active_count: nodes.length,
  node_disabled_count: 0,
  nodes_healthy: nodes.length,
  nodes_degraded: 0,
  nodes_unreachable: 0,
  nodes_unknown: 0,
  nodes,
});

const mockNodes = withNodes([
  clusterNode('node-1', 'Node 1', true, true),
  clusterNode('node-2', 'Node 2', true, true),
  clusterNode('node-3', 'Node 3 (disabled)', false, true),
  clusterNode('node-4', 'Node 4 (no gateway)', true, false),
]);

describe('RouteTestTargetSelector', () => {
  beforeEach(() => {
    isSuperAdmin = true;
  });
  afterEach(() => {
    cleanup();
  });

  it('renders three radio options', () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['cluster', 'inst-1'], mockNodes);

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
    queryClient.setQueryData(['cluster', 'inst-1'], mockNodes);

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
    queryClient.setQueryData(['cluster', 'inst-1'], mockNodes);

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
    queryClient.setQueryData(['cluster', 'inst-1'], mockNodes);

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
    queryClient.setQueryData(['cluster', 'inst-1'], mockNodes);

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
    queryClient.setQueryData(['cluster', 'inst-1'], mockNodes);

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
    queryClient.setQueryData(['cluster', 'inst-1'], withNodes([]));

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
  const renderWith = (
    cluster: InstanceCluster,
    value: Parameters<typeof RouteTestTargetSelector>[0]['value'],
    onChange: Parameters<typeof RouteTestTargetSelector>[0]['onChange'] = () => {},
    method = 'GET'
  ) => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(['cluster', 'inst-1'], cluster);
    return render(
      <QueryClientProvider client={queryClient}>
        <RouteTestTargetSelector instanceId="inst-1" method={method} value={value} onChange={onChange} />
      </QueryClientProvider>
    );
  };

  it('offers one node to a developer, but not all nodes', () => {
    isSuperAdmin = false;
    const { container } = renderWith(mockNodes, null);

    expect(within(container).getByTestId('radio-node')).toBeTruthy();
    expect(within(container).queryByTestId('radio-all_nodes')).toBeNull();
  });

  it('counts only enabled nodes with a gateway', () => {
    const { container } = renderWith(mockNodes, null);

    expect(within(container).getByTestId('radio-all_nodes').textContent).toContain('"count":2');
  });

  it('does not render when no node has a gateway', () => {
    const { container } = renderWith(withNodes([clusterNode('node-4', 'Node 4', true, false)]), null);

    expect(container.firstChild).toBeNull();
  });

  it('does not offer the gateway of an instance that has none', () => {
    const { container } = renderWith(
      { ...mockNodes, has_gateway: false },
      { type: 'node', node_id: 'node-1' }
    );

    expect(within(container).queryByTestId('radio-instance')).toBeNull();
    expect(within(container).getByTestId('radio-node')).toBeTruthy();
  });

  it('selects the first testable node when "one node" is picked', () => {
    const onChange = vi.fn();
    const { container } = renderWith(mockNodes, null, onChange);

    fireEvent.click(within(container).getByTestId('radio-node').querySelector('input')!);

    expect(onChange).toHaveBeenCalledWith({ type: 'node', node_id: 'node-1' });
  });

  it('opens the node list when coming from all nodes', () => {
    // The target follows value: an all-nodes target switched to a node is a
    // node target, which shows the list (an effect used to reset it).
    const onChange = vi.fn();
    const { container } = renderWith(mockNodes, { type: 'all_nodes' }, onChange);

    fireEvent.click(within(container).getByTestId('radio-node').querySelector('input')!);
    expect(onChange).toHaveBeenCalledWith({ type: 'node', node_id: 'node-1' });

    cleanup();
    renderWith(mockNodes, { type: 'node', node_id: 'node-1' });
    expect(screen.getByTestId('node-select')).toBeTruthy();
  });
});

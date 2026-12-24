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
import { cleanup,render, screen } from '@testing-library/react';
import { afterEach,describe, expect, it, vi } from 'vitest';

import type { RouteTestResultItem } from '@/apis/route-test';

import { RouteTestResults } from './RouteTestResults';

// Mock react-i18next
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

// Mock Mantine components
vi.mock('@mantine/core', () => {
  const MockTable = ({ children }: { children: React.ReactNode }) => <table>{children}</table>;
  MockTable.displayName = 'Table';
  // Each part is named on its own const: TypeScript does not type a property
  // set on a property (MockTable.Thead.displayName).
  const Thead = ({ children }: { children: React.ReactNode }) => <thead>{children}</thead>;
  Thead.displayName = 'Table.Thead';
  MockTable.Thead = Thead;
  const Tbody = ({ children }: { children: React.ReactNode }) => <tbody>{children}</tbody>;
  Tbody.displayName = 'Table.Tbody';
  MockTable.Tbody = Tbody;
  const Tr = ({ children }: { children: React.ReactNode }) => <tr>{children}</tr>;
  Tr.displayName = 'Table.Tr';
  MockTable.Tr = Tr;
  const Th = ({ children }: { children: React.ReactNode }) => <th>{children}</th>;
  Th.displayName = 'Table.Th';
  MockTable.Th = Th;
  const Td = ({ children }: { children: React.ReactNode }) => <td>{children}</td>;
  Td.displayName = 'Table.Td';
  MockTable.Td = Td;

  const MockAlert = ({ children, title }: { children: React.ReactNode; title: string }) => (
    <div data-testid="divergence-alert" role="alert">
      <div>{title}</div>
      <div>{children}</div>
    </div>
  );
  MockAlert.displayName = 'Alert';

  return {
    Alert: MockAlert,
    Badge: ({ children, color }: { children: React.ReactNode; color?: string }) => (
      <span data-color={color}>{children}</span>
    ),
    Code: ({ children }: { children: React.ReactNode }) => <code>{children}</code>,
    Group: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
    Stack: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
    Table: MockTable,
    Text: ({ children }: { children: React.ReactNode }) => <span>{children}</span>,
    Tooltip: ({ children, label }: { children: React.ReactNode; label: string }) => (
      <div title={label}>{children}</div>
    ),
  };
});

// Mock icons
vi.mock('~icons/material-symbols/warning-outline', () => ({
  default: () => <span>⚠</span>,
}));

describe('RouteTestResults', () => {
  afterEach(() => {
    cleanup();
  });

  const mockResults: RouteTestResultItem[] = [
    {
      target: 'node',
      node_id: 'node-1',
      node_name: 'Node 1',
      status: 200,
      status_text: 'OK',
      headers: { 'content-type': 'application/json' },
      body: '{"success": true}',
      duration_ms: 45,
    },
    {
      target: 'node',
      node_id: 'node-2',
      node_name: 'Node 2',
      status: 200,
      status_text: 'OK',
      headers: { 'content-type': 'application/json' },
      body: '{"success": true}',
      duration_ms: 52,
    },
  ];

  it('renders table rows equal to results length', () => {
    const { container } = render(<RouteTestResults results={mockResults} />);
    const rows = container.querySelectorAll('tbody tr');
    expect(rows.length).toBe(2);
  });

  it('divergence banner appears when status codes differ', () => {
    const divergentResults: RouteTestResultItem[] = [
      { ...mockResults[0], status: 200 },
      { ...mockResults[1], status: 404 },
    ];

    render(<RouteTestResults results={divergentResults} />);
    expect(screen.getByTestId('divergence-alert')).toBeTruthy();
  });

  it('divergence banner absent when all status codes same', () => {
    render(<RouteTestResults results={mockResults} />);
    expect(screen.queryByTestId('divergence-alert')).toBeNull();
  });

  const skippedFor = (reason: string): RouteTestResultItem[] => [
    {
      target: 'node',
      node_id: 'node-1',
      node_name: 'Node 1',
      status: 0,
      status_text: '',
      headers: {},
      body: '',
      duration_ms: 0,
      skipped_reason: reason,
    },
  ];

  it('a node that was not tested is no divergence, and has no duration', () => {
    const { container } = render(
      <RouteTestResults results={[mockResults[0], ...skippedFor('no_gateway_url')]} />
    );
    expect(screen.queryByTestId('divergence-alert')).toBeNull();
    const cells = container.querySelectorAll('tbody tr')[1].querySelectorAll('td');
    expect(cells[3].textContent).toBe('—');
  });

  // As the backend sends a request that got no answer: omitempty leaves its
  // status out, and a duration of 0.
  const noAnswer: RouteTestResultItem = {
    target: 'node',
    node_id: 'node-2',
    node_name: 'Node 2',
    error: 'request failed: connect: connection refused',
    error_code: 'unreachable',
  };

  it('a node that got no answer shows no status, and is no divergence', () => {
    const { container } = render(<RouteTestResults results={[mockResults[0], noAnswer]} />);
    // One failed node among 200s raised the alert.
    expect(screen.queryByTestId('divergence-alert')).toBeNull();
    const cells = container.querySelectorAll('tbody tr')[1].querySelectorAll('td');
    // A dash, not an empty red badge, and the error beside it.
    expect(cells[2].querySelector('[data-color]')).toBeNull();
    expect(cells[2].textContent).toBe('—');
    expect(cells[5].textContent).toBe('request failed: connect: connection refused');
  });

  it('gives a duration to what took one, and 0 ms to an answer the backend left without', () => {
    const { container } = render(
      <RouteTestResults
        results={[
          { ...noAnswer, duration_ms: 10000 },
          noAnswer,
          { ...mockResults[0], duration_ms: undefined },
        ]}
      />
    );
    const durations = [...container.querySelectorAll('tbody tr')].map(
      (tr) => tr.querySelectorAll('td')[3].textContent
    );
    expect(durations).toEqual([
      'form.routeTest.results.duration',
      '—',
      'form.routeTest.results.duration',
    ]);
  });

  it('says in words what was tested, not the code it came as', () => {
    for (const [target, key] of [
      ['instance', 'form.routeTest.targetSelector.instanceGateway'],
      ['node', 'form.routeTest.results.node'],
      ['all_nodes', 'form.routeTest.results.allNodes'],
    ] as const) {
      const { container } = render(<RouteTestResults results={[{ ...mockResults[0], target }]} />);
      expect(container.querySelector('tbody td')?.textContent).toBe(key);
      cleanup();
    }
  });

  it('skipped item says why in words, not the code it came as', () => {
    for (const [code, key] of [
      ['no_gateway_url', 'form.routeTest.results.skippedNoGateway'],
      ['no_testable_node', 'form.routeTest.results.skippedNoTestableNode'],
    ]) {
      const { container } = render(<RouteTestResults results={skippedFor(code)} />);
      expect(screen.getByText('form.routeTest.results.skipped')).toBeTruthy();
      expect(container.querySelector(`[title="${key}"]`)).toBeTruthy();
      expect(container.querySelector(`[title="${code}"]`)).toBeNull();
      cleanup();
    }
  });

  it('skipped item with a reason it does not know says only that it was skipped', () => {
    for (const code of ['node_drained', 'toString']) {
      const { container } = render(<RouteTestResults results={skippedFor(code)} />);
      expect(screen.getByText('form.routeTest.results.skipped')).toBeTruthy();
      expect(container.querySelector('[title]')).toBeNull();
      cleanup();
    }
  });

  it('2xx status shows green badge', () => {
    const { container } = render(<RouteTestResults results={mockResults} />);
    const badges = container.querySelectorAll('[data-color="green"]');
    expect(badges.length).toBeGreaterThan(0);
  });

  it('5xx status shows red badge', () => {
    const errorResults: RouteTestResultItem[] = [
      { ...mockResults[0], status: 500, status_text: 'Internal Server Error' },
    ];

    const { container } = render(<RouteTestResults results={errorResults} />);
    const redBadges = container.querySelectorAll('[data-color="red"]');
    expect(redBadges.length).toBeGreaterThan(0);
  });

  it('4xx status shows orange badge', () => {
    const notFoundResults: RouteTestResultItem[] = [
      { ...mockResults[0], status: 404, status_text: 'Not Found' },
    ];

    const { container } = render(<RouteTestResults results={notFoundResults} />);
    const orangeBadges = container.querySelectorAll('[data-color="orange"]');
    expect(orangeBadges.length).toBeGreaterThan(0);
  });

  it('3xx status shows blue badge', () => {
    const redirectResults: RouteTestResultItem[] = [
      { ...mockResults[0], status: 301, status_text: 'Moved Permanently' },
    ];

    const { container } = render(<RouteTestResults results={redirectResults} />);
    const blueBadges = container.querySelectorAll('[data-color="blue"]');
    expect(blueBadges.length).toBeGreaterThan(0);
  });

  it('displays error message when present', () => {
    const errorResults: RouteTestResultItem[] = [
      { ...mockResults[0], error: 'Connection timeout' },
    ];

    const { container } = render(<RouteTestResults results={errorResults} />);
    expect(container.textContent).toContain('Connection timeout');
  });

  it('says why a node did not answer to those its address is kept from', () => {
    const failed = { ...mockResults[0], status: 0, body: '' };
    const { container } = render(
      <RouteTestResults
        results={[
          { ...failed, error_code: 'timeout' },
          { ...failed, error_code: 'unreachable' },
          { ...failed, error_code: 'a code from a newer backend' },
          { ...failed, error_code: 'unreachable', error: 'dial tcp: refused' },
        ]}
      />
    );
    const shown = [...container.querySelectorAll('tbody tr td:last-child')].map((td) => td.textContent);
    expect(shown).toEqual([
      'form.routeTest.results.errorTimeout',
      'form.routeTest.results.errorUnreachable',
      'form.routeTest.results.errorUnreachable',
      'dial tcp: refused',
    ]);
  });
});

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
import { Alert, Badge, Code, Group, Stack, Table, Text, Tooltip } from '@mantine/core';
import type { TFunction } from 'i18next';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import type { RouteTestResultItem } from '@/apis/route-test';
import { useClusterQuery } from '@/hooks/useClusterQuery';
import { nodesMaybeBehind } from '@/utils/propagation-hint';
import IconWarning from '~icons/material-symbols/warning-outline';

type RouteTestResultsProps = {
  results: RouteTestResultItem[];
  /** The tested route's instance, to tell a 404 from a change still propagating. */
  instanceId?: string;
};

/**
 * Said under a 404 on nodes whose routes are not in sync: the change may not
 * have reached them yet (spec v3.1 §7). Reads the cluster view the page
 * already holds.
 */
const PropagationHint = ({ instanceId, results }: { instanceId: string; results: RouteTestResultItem[] }) => {
  const { t } = useTranslation();
  const { data } = useClusterQuery(instanceId);
  const names = nodesMaybeBehind(results, data?.nodes ?? []);
  if (names.length === 0) return null;
  return (
    <Alert
      icon={<IconWarning width="20" height="20" />}
      color="yellow"
      title={t('form.routeTest.results.maybeNotPropagated')}
      data-testid="route-test-not-propagated"
    >
      {t('form.routeTest.results.maybeNotPropagatedDetails', { nodes: names.join(', ') })}
    </Alert>
  );
};

const statusColor = (status: number): string => {
  if (status >= 200 && status < 300) return 'green';
  if (status >= 300 && status < 400) return 'blue';
  if (status >= 400 && status < 500) return 'orange';
  return 'red';
};

const formatBodyPreview = (body: string, maxLength = 100): string => {
  if (body.length <= maxLength) return body;
  return `${body.substring(0, maxLength)}...`;
};

/**
 * Why a request got no answer. The error itself wins, for those it is sent to:
 * it is the detail that says what to fix.
 */
const errorText = (t: TFunction, result: RouteTestResultItem): string | undefined => {
  if (result.error) return result.error;
  switch (result.error_code) {
    case undefined:
      return undefined;
    case 'timeout':
      return t('form.routeTest.results.errorTimeout');
    default:
      return t('form.routeTest.results.errorUnreachable');
  }
};

/**
 * Why a target was not tested, in words: the backend sends a code. It used
 * to be shown as it came, a code or an English sentence in every language.
 */
const SKIP_REASONS = {
  no_gateway_url: 'form.routeTest.results.skippedNoGateway',
  no_testable_node: 'form.routeTest.results.skippedNoTestableNode',
} as const;

/** What a result is of, in words: the backend sends a code. */
const targetLabel = (t: TFunction, target: RouteTestResultItem['target']): string => {
  switch (target) {
    case 'instance':
      return t('form.routeTest.targetSelector.instanceGateway');
    case 'node':
      return t('form.routeTest.results.node');
    case 'all_nodes':
      return t('form.routeTest.results.allNodes');
    default:
      return target;
  }
};

/** The reason in words, or nothing for a code this page does not know. */
const skipReason = (t: TFunction, code: string): string | undefined =>
  // Own properties only: "toString" is no reason.
  Object.prototype.hasOwnProperty.call(SKIP_REASONS, code)
    ? // eslint-disable-next-line local/readable-key -- spelled in SKIP_REASONS, above
      t(SKIP_REASONS[code as keyof typeof SKIP_REASONS])
    : undefined;

export const RouteTestResults = ({ results, instanceId }: RouteTestResultsProps) => {
  const { t } = useTranslation();

  // Detect divergence: different status codes across results
  const hasDivergence = useMemo(() => {
    // A node that was not tested, or got no answer, has no status to compare:
    // its row says why. One failed node among 200s raised the alert.
    const statuses = new Set(
      results.filter((r) => !r.skipped_reason && r.status !== undefined).map((r) => r.status)
    );
    return statuses.size > 1;
  }, [results]);

  return (
    <Stack gap="md">
      {hasDivergence && (
        <Alert
          icon={<IconWarning width="20" height="20" />}
          title={t('form.routeTest.results.divergence')}
          color="orange"
        >
          {t('form.routeTest.results.divergenceDetails')}
        </Alert>
      )}

      {instanceId && <PropagationHint instanceId={instanceId} results={results} />}

      <Table striped highlightOnHover>
        <Table.Thead>
          <Table.Tr>
            <Table.Th>{t('form.routeTest.results.target')}</Table.Th>
            <Table.Th>{t('form.routeTest.results.node')}</Table.Th>
            <Table.Th>{t('form.routeTest.results.status')}</Table.Th>
            <Table.Th>{t('form.routeTest.results.latency')}</Table.Th>
            <Table.Th>{t('form.routeTest.results.bodyPreview')}</Table.Th>
            <Table.Th>{t('form.routeTest.results.error')}</Table.Th>
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {results.map((result, index) => {
            const error = errorText(t, result);
            const skipped = result.skipped_reason && (
              <Badge color="gray" size="sm">
                {t('form.routeTest.results.skipped')}
              </Badge>
            );
            const reason = result.skipped_reason && skipReason(t, result.skipped_reason);
            // A 0 is left out like an empty field: an answer in under a
            // millisecond took 0 ms, a request that never left took none.
            const duration = result.duration_ms ?? (result.status !== undefined ? 0 : undefined);
            return (
            <Table.Tr key={index}>
              <Table.Td>
                <Badge size="sm" variant="light">
                  {targetLabel(t, result.target)}
                </Badge>
              </Table.Td>
              <Table.Td>
                <Text size="sm" ff="monospace">
                  {result.node_name || result.node_id || '—'}
                </Text>
              </Table.Td>
              <Table.Td>
                {skipped ? (
                  reason ? (
                    <Tooltip label={reason} withArrow>
                      {skipped}
                    </Tooltip>
                  ) : (
                    skipped
                  )
                ) : result.status === undefined ? (
                  // No answer: the error says why. A badge here was an empty red one.
                  <Text size="sm" c="dimmed">
                    —
                  </Text>
                ) : (
                  <Group gap="xs">
                    <Badge color={statusColor(result.status)} size="sm">
                      {result.status}
                    </Badge>
                    <Text size="xs" c="dimmed">
                      {result.status_text}
                    </Text>
                  </Group>
                )}
              </Table.Td>
              <Table.Td>
                <Text size="sm" c="dimmed">
                  {result.skipped_reason || duration === undefined
                    ? '—'
                    : t('form.routeTest.results.duration', { ms: duration })}
                </Text>
              </Table.Td>
              <Table.Td>
                {result.body && !error && !result.skipped_reason ? (
                  <Code
                    block
                    style={{
                      maxWidth: 300,
                      fontSize: 'var(--mantine-font-size-xs)',
                      whiteSpace: 'pre-wrap',
                      overflow: 'hidden',
                    }}
                  >
                    {formatBodyPreview(result.body)}
                  </Code>
                ) : (
                  <Text size="xs" c="dimmed">
                    —
                  </Text>
                )}
              </Table.Td>
              <Table.Td>
                {error ? (
                  <Text size="xs" c="red">
                    {error}
                  </Text>
                ) : (
                  <Text size="xs" c="dimmed">
                    —
                  </Text>
                )}
              </Table.Td>
            </Table.Tr>
            );
          })}
        </Table.Tbody>
      </Table>
    </Stack>
  );
};

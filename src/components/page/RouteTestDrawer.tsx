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
import {
  ActionIcon,
  Badge,
  Box,
  Button,
  Code,
  Divider,
  Drawer,
  Group,
  Paper,
  ScrollArea,
  Select,
  Stack,
  Table,
  Tabs,
  Text,
  Textarea,
  TextInput,
} from '@mantine/core';
import { useAtom } from 'jotai';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';

import {
  type RouteTestMultiResponse,
  type RouteTestResponse,
  type RouteTestTarget,
  testRoute,
  testRouteMulti,
} from '@/apis/route-test';
import { RouteTestResults } from '@/components/RouteTestResults';
import { RouteTestTargetSelector } from '@/components/RouteTestTargetSelector';
import { useClusterQuery } from '@/hooks/useClusterQuery';
import { presetTargetFor, routeTestPresetAtom } from '@/stores/route-test';
import { probeLimitKey } from '@/utils/api-error';
import { defaultTargetOf, isWildcardHost } from '@/utils/route-test-target';
import IconAdd from '~icons/material-symbols/add';
import IconDelete from '~icons/material-symbols/close';
import IconSend from '~icons/material-symbols/send';

const HTTP_METHODS = ['GET', 'POST', 'PUT', 'DELETE', 'PATCH', 'HEAD', 'OPTIONS'];

/**
 * What the backend calls each of its own refusals, and what to say about it.
 *
 * By name rather than by status: a 400 from this endpoint is a path it will not
 * send for one of several reasons, and only the backend knows which.
 */
const ROUTE_TEST_REFUSALS = {
  route_test_bad_path: 'form.routeTest.badPath',
  route_test_other_team: 'form.routeTest.otherTeam',
  route_test_no_such_route: 'form.routeTest.noSuchRoute',
  route_test_path_not_matched: 'form.routeTest.pathNotMatched',
  route_test_host_not_matched: 'form.routeTest.hostNotMatched',
  route_test_unverified: 'form.routeTest.unverified',
  node_has_no_gateway: 'form.routeTest.nodeHasNoGateway',
  node_disabled: 'form.routeTest.nodeDisabled',
  node_not_found: 'form.routeTest.nodeNotFound',
  unsafe_method_for_all_nodes: 'form.routeTest.unsafeMethodAllNodes',
  all_nodes_requires_super_admin: 'form.routeTest.allNodesSuperAdminOnly',
} as const;

type HeaderRow = { key: string; value: string };

const isHostRow = (row: HeaderRow): boolean => row.key.trim().toLowerCase() === 'host';

type RouteTestDrawerProps = {
  opened: boolean;
  onClose: () => void;
  /** The route this drawer tests. The backend narrows the request to it. */
  routeId: string;
  /** The instance ID to fetch nodes from */
  instanceId: string;
  defaultPath?: string;
  defaultMethod?: string;
  /** A host of the route. For a wildcard, the drawer asks a name under it. */
  defaultHost?: string;
  // For SOAP routes that match per-operation on the SOAPAction header
  // (e.g. WSDL-imported routes), the value APISIX compares against — passed
  // through verbatim, quotes included, exactly as a SOAP 1.1 client sends it.
  defaultSoapAction?: string;
};

const statusColor = (status: number): string => {
  if (status >= 200 && status < 300) return 'green';
  if (status >= 300 && status < 400) return 'blue';
  if (status >= 400 && status < 500) return 'orange';
  return 'red';
};

const formatBody = (body: string): string => {
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
};

export const RouteTestDrawer = ({
  opened,
  onClose,
  routeId,
  instanceId,
  defaultPath = '/',
  defaultMethod = 'GET',
  defaultHost,
  defaultSoapAction,
}: RouteTestDrawerProps) => {
  const { t } = useTranslation();
  const [method, setMethod] = useState(defaultMethod);
  const [path, setPath] = useState(defaultPath);
  const [headers, setHeaders] = useState<HeaderRow[]>([
    { key: 'Content-Type', value: 'application/json' },
  ]);
  const [body, setBody] = useState('');
  const [queryParams, setQueryParams] = useState<HeaderRow[]>([]);
  const [loading, setLoading] = useState(false);
  const [response, setResponse] = useState<RouteTestResponse | null>(null);
  const [multiResponse, setMultiResponse] = useState<RouteTestMultiResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [activeTab, setActiveTab] = useState<string | null>('headers');
  const [responseTab, setResponseTab] = useState<string | null>('body');
  const [pickedTarget, setPickedTarget] = useState<RouteTestTarget | null>(null);
  const { data: cluster } = useClusterQuery(opened ? instanceId : '');
  const target = pickedTarget ?? defaultTargetOf(cluster);
  // A target set from elsewhere for this test (the Nodes drawer's "Test
  // propagation"): read when the drawer opens, dropped when it closes.
  const [preset, setPreset] = useAtom(routeTestPresetAtom);
  const handleClose = () => {
    if (preset) setPreset(null);
    onClose();
  };

  // Reset for the route the drawer is (re)opened on, and again if that route's
  // defaults change while it is open: while rendering, compared with the
  // defaults it last reset for, rather than in an effect.
  const openedFor = opened
    ? JSON.stringify([
        routeId,
        defaultPath,
        defaultMethod,
        defaultHost ?? null,
        defaultSoapAction ?? null,
      ])
    : null;
  const [lastOpenedFor, setLastOpenedFor] = useState<string | null>(null);
  if (openedFor !== lastOpenedFor) {
    setLastOpenedFor(openedFor);
    if (openedFor !== null) {
      setPath(defaultPath);
      setMethod(defaultMethod);
      setResponse(null);
      setMultiResponse(null);
      setError(null);
      setPickedTarget(presetTargetFor(preset, instanceId));
      // The drawer stays mounted between opens, so headers are rebuilt for the
      // route it was (re)opened on — otherwise a previous route's Host/SOAPAction
      // (and a content type ratcheted to text/xml) would leak into the next test.
      // A per-operation SOAP route is matched purely on SOAPAction, so seed that
      // header (the routing discriminator) plus SOAP 1.1's text/xml content type.
      const seeded: HeaderRow[] = [
        {
          key: 'Content-Type',
          value: defaultSoapAction ? 'text/xml' : 'application/json',
        },
      ];
      if (defaultHost) {
        // A wildcard is no host to send: its row waits for a name.
        seeded.push({ key: 'Host', value: isWildcardHost(defaultHost) ? '' : defaultHost });
      }
      if (defaultSoapAction) {
        seeded.push({ key: 'SOAPAction', value: defaultSoapAction });
      }
      setHeaders(seeded);
    }
  }

  const wildcardHost = isWildcardHost(defaultHost) ? defaultHost : undefined;

  const handleSend = useCallback(async () => {
    setError(null);
    setResponse(null);
    setMultiResponse(null);
    // Sent empty, the Host would be the gateway's own address, which the route
    // does not answer for. Without the row, that is what was asked for.
    if (wildcardHost && headers.some((h) => isHostRow(h) && !h.value.trim())) {
      setActiveTab('headers');
      setError(t('form.routeTest.hostNeeded', { host: wildcardHost }));
      return;
    }
    setLoading(true);
    try {
      const headerMap: Record<string, string> = {};
      for (const h of headers) {
        if (h.key.trim()) headerMap[h.key.trim()] = h.value;
      }
      const queryMap: Record<string, string> = {};
      for (const q of queryParams) {
        if (q.key.trim()) queryMap[q.key.trim()] = q.value;
      }

      const requestData = {
        route_id: routeId,
        method,
        path,
        headers: Object.keys(headerMap).length > 0 ? headerMap : undefined,
        body: body.trim() || undefined,
        query: Object.keys(queryMap).length > 0 ? queryMap : undefined,
        target: target || undefined,
      };

      if (target) {
        // Multi-node test
        const result = await testRouteMulti(requestData);
        setMultiResponse(result);
        setResponseTab('body');
      } else {
        // Single test (instance gateway)
        const result = await testRoute(requestData);
        setResponse(result);
        setResponseTab('body');
      }
    } catch (err: unknown) {
      const e = err as {
        response?: { data?: { error?: string; code?: string } };
        message?: string;
      };
      // The backend names its own refusals, so they read in the operator's
      // language rather than as the English sentence beside the name (#311),
      // and a ceiling says which one it was (#331).
      const code = e?.response?.data?.code;
      const named =
        probeLimitKey(err) ??
        (code && code in ROUTE_TEST_REFUSALS
          ? ROUTE_TEST_REFUSALS[code as keyof typeof ROUTE_TEST_REFUSALS]
          : undefined);
      setError(
        named
          // eslint-disable-next-line local/readable-key -- spelled where `named` is worked out, above
          ? t(named)
          : (e?.response?.data?.error || e?.message || t('form.routeTest.requestFailed'))
      );
    } finally {
      setLoading(false);
    }
  }, [routeId, method, path, headers, body, queryParams, target, wildcardHost, t]);

  const addHeader = () => setHeaders((prev) => [...prev, { key: '', value: '' }]);
  const removeHeader = (i: number) => setHeaders((prev) => prev.filter((_, idx) => idx !== i));
  const updateHeader = (i: number, field: 'key' | 'value', val: string) =>
    setHeaders((prev) => prev.map((h, idx) => (idx === i ? { ...h, [field]: val } : h)));

  const addQuery = () => setQueryParams((prev) => [...prev, { key: '', value: '' }]);
  const removeQuery = (i: number) => setQueryParams((prev) => prev.filter((_, idx) => idx !== i));
  const updateQuery = (i: number, field: 'key' | 'value', val: string) =>
    setQueryParams((prev) => prev.map((q, idx) => (idx === i ? { ...q, [field]: val } : q)));

  const showBody = !['GET', 'HEAD', 'OPTIONS'].includes(method);

  return (
    <Drawer
      opened={opened}
      onClose={handleClose}
      title={<Text fw={600}>{t('form.routeTest.title')}</Text>}
      position="right"
      size="xl"
      styles={{
        body: { height: 'calc(100% - 60px)', display: 'flex', flexDirection: 'column', padding: 0 },
        header: { borderBottom: '1px solid var(--border-light)' },
      }}
    >
      <ScrollArea style={{ flex: 1 }} p="md">
        <Stack gap="md">
          {/* Method + Path */}
          <Group gap="xs" align="flex-end">
            <Select
              data={HTTP_METHODS}
              value={method}
              onChange={(v) => v && setMethod(v)}
              w={120}
              label={t('form.routes.methods')}
              size="sm"
            />
            <TextInput
              value={path}
              onChange={(e) => setPath(e.target.value)}
              label={t('form.routes.uri')}
              // An example of a path, as the body's placeholder below is
              // an example of a body: not sentences.
              /* eslint-disable-next-line i18next/no-literal-string */
              placeholder="/api/v1/resource"
              style={{ flex: 1 }}
              size="sm"
            />
            <Button
              onClick={handleSend}
              loading={loading}
              leftSection={<IconSend width="16" height="16" />}
              size="sm"
            >
              {t('form.routeTest.send')}
            </Button>
          </Group>

          {/* Target Selector */}
          <RouteTestTargetSelector
            instanceId={instanceId}
            method={method}
            value={target}
            onChange={setPickedTarget}
          />

          {/* Request config tabs */}
          <Tabs value={activeTab} onChange={setActiveTab}>
            <Tabs.List>
              <Tabs.Tab value="headers">
                {t('form.routeTest.headers')} {headers.filter((h) => h.key.trim()).length > 0 && (
                  <Badge size="xs" variant="light" ml={4}>{headers.filter((h) => h.key.trim()).length}</Badge>
                )}
              </Tabs.Tab>
              <Tabs.Tab value="query">
                {t('form.routeTest.query')} {queryParams.filter((q) => q.key.trim()).length > 0 && (
                  <Badge size="xs" variant="light" ml={4}>{queryParams.filter((q) => q.key.trim()).length}</Badge>
                )}
              </Tabs.Tab>
              {showBody && <Tabs.Tab value="body">{t('form.routeTest.body')}</Tabs.Tab>}
            </Tabs.List>

            <Tabs.Panel value="headers" pt="xs">
              <Stack gap="xs">
                {headers.map((h, i) => (
                  <Group key={i} gap="xs">
                    <TextInput
                      value={h.key}
                      onChange={(e) => updateHeader(i, 'key', e.target.value)}
                      size="xs"
                      style={{ flex: 1 }}
                    />
                    <TextInput
                      value={h.value}
                      onChange={(e) => updateHeader(i, 'value', e.target.value)}
                      placeholder={isHostRow(h) ? wildcardHost : undefined}
                      size="xs"
                      style={{ flex: 2 }}
                    />
                    <ActionIcon
                      variant="subtle"
                      color="gray"
                      size="sm"
                      onClick={() => removeHeader(i)}
                      aria-label={t('form.routeTest.removeHeader')}
                    >
                      <IconDelete width="14" height="14" />
                    </ActionIcon>
                  </Group>
                ))}
                <Button
                  variant="subtle"
                  size="compact-xs"
                  leftSection={<IconAdd width="14" height="14" />}
                  onClick={addHeader}
                  w="fit-content"
                >
                  {t('form.routeTest.addHeader')}
                </Button>
              </Stack>
            </Tabs.Panel>

            <Tabs.Panel value="query" pt="xs">
              <Stack gap="xs">
                {queryParams.map((q, i) => (
                  <Group key={i} gap="xs">
                    <TextInput
                      value={q.key}
                      onChange={(e) => updateQuery(i, 'key', e.target.value)}
                      size="xs"
                      style={{ flex: 1 }}
                    />
                    <TextInput
                      value={q.value}
                      onChange={(e) => updateQuery(i, 'value', e.target.value)}
                      size="xs"
                      style={{ flex: 2 }}
                    />
                    <ActionIcon
                      variant="subtle"
                      color="gray"
                      size="sm"
                      onClick={() => removeQuery(i)}
                      aria-label={t('form.routeTest.removeParameter')}
                    >
                      <IconDelete width="14" height="14" />
                    </ActionIcon>
                  </Group>
                ))}
                <Button
                  variant="subtle"
                  size="compact-xs"
                  leftSection={<IconAdd width="14" height="14" />}
                  onClick={addQuery}
                  w="fit-content"
                >
                  {t('form.routeTest.addParameter')}
                </Button>
              </Stack>
            </Tabs.Panel>

            {showBody && (
              <Tabs.Panel value="body" pt="xs">
                <Textarea
                  /* eslint-disable-next-line i18next/no-literal-string */
                  placeholder='{"key": "value"}'
                  value={body}
                  onChange={(e) => setBody(e.target.value)}
                  minRows={6}
                  maxRows={12}
                  autosize
                  styles={{ input: { fontFamily: "'JetBrains Mono', monospace", fontSize: 13 } }}
                />
              </Tabs.Panel>
            )}
          </Tabs>

          <Divider />

          {/* Response section */}
          <Text fw={600} size="sm">{t('form.routeTest.response')}</Text>

          {error && (
            <Paper p="sm" withBorder bg="var(--mantine-color-red-light)">
              <Text size="sm" c="red">{error}</Text>
            </Paper>
          )}

          {multiResponse && (
            <RouteTestResults results={multiResponse.results} instanceId={instanceId} />
          )}

          {response && !multiResponse && (
            <Stack gap="sm">
              {/* Status bar */}
              <Group gap="md">
                <Badge
                  size="lg"
                  variant="light"
                  color={statusColor(response.status)}
                  // Named so a test can tell the answer's status from the count
                  // badges on the request tabs, which it used to match (#152).
                  data-testid="route-test-status"
                >
                  {response.status} {response.status_text}
                </Badge>
                <Text size="xs" c="dimmed" data-testid="route-test-duration">
                  {`${response.duration_ms}ms`}
                </Text>
              </Group>

              <Tabs value={responseTab} onChange={setResponseTab}>
                <Tabs.List>
                  <Tabs.Tab value="body">{t('form.routeTest.body')}</Tabs.Tab>
                  <Tabs.Tab value="headers">
                    {t('form.routeTest.headers')} {response.headers && (
                      <Badge size="xs" variant="light" ml={4}>
                        {Object.keys(response.headers).length}
                      </Badge>
                    )}
                  </Tabs.Tab>
                </Tabs.List>

                <Tabs.Panel value="body" pt="xs">
                  <Box
                    style={{
                      maxHeight: 400,
                      overflow: 'auto',
                      borderRadius: 'var(--mantine-radius-sm)',
                    }}
                  >
                    <Code block style={{ fontSize: 13, whiteSpace: 'pre-wrap' }}>
                      {formatBody(response.body)}
                    </Code>
                  </Box>
                </Tabs.Panel>

                <Tabs.Panel value="headers" pt="xs">
                  <Table striped>
                    <Table.Thead>
                      <Table.Tr>
                        <Table.Th>{t('form.routeTest.header')}</Table.Th>
                        <Table.Th>{t('form.routeTest.value')}</Table.Th>
                      </Table.Tr>
                    </Table.Thead>
                    <Table.Tbody>
                      {response.headers && Object.entries(response.headers).map(([key, values]) => (
                        <Table.Tr key={key}>
                          <Table.Td>
                            <Text size="xs" ff="monospace" fw={500}>{key}</Text>
                          </Table.Td>
                          <Table.Td>
                            <Text size="xs" ff="monospace">{Array.isArray(values) ? values.join(', ') : values}</Text>
                          </Table.Td>
                        </Table.Tr>
                      ))}
                    </Table.Tbody>
                  </Table>
                </Tabs.Panel>
              </Tabs>
            </Stack>
          )}

          {!response && !multiResponse && !error && !loading && (
            <Paper p="xl" withBorder ta="center">
              <Text c="dimmed" size="sm">
                {t('form.routeTest.emptyResponse')}
              </Text>
            </Paper>
          )}
        </Stack>
      </ScrollArea>
    </Drawer>
  );
};

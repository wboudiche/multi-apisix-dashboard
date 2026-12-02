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
  Badge,
  Box,
  Button,
  Center,
  Container,
  Grid,
  Group,
  Loader,
  Paper,
  RingProgress,
  SimpleGrid,
  Stack,
  Table,
  Text,
  ThemeIcon,
  Title,
  Tooltip,
} from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { createFileRoute } from '@tanstack/react-router';
import dayjs from 'dayjs';
import { type FC, Fragment, useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { InstanceHealth, InstanceNodeHealth } from '@/apis/instances';
import type { NodeState } from '@/apis/nodes';
import { overviewApi,type OverviewData } from '@/apis/overview';
import { ClusterHealthBadge } from '@/components/ClusterHealthBadge';
import { NodeStatusBadge } from '@/components/NodeStatusBadge';
import { healthReason } from '@/config/health-reason';
import { describeError } from '@/utils/api-error';
import IconActivity from '~icons/material-symbols/activity-zone-outline';
import IconCheck from '~icons/material-symbols/check-circle-outline';
import IconServer from '~icons/material-symbols/dns-outline';
import IconError from '~icons/material-symbols/error-outline';
import IconUpstream from '~icons/material-symbols/hub-outline';
import IconChevronDown from '~icons/material-symbols/keyboard-arrow-down';
import IconRefresh from '~icons/material-symbols/refresh';
import IconRoute from '~icons/material-symbols/route-outline';
import IconService from '~icons/material-symbols/settings-suggest-outline';
import IconWarning from '~icons/material-symbols/warning-outline';

/**
 * Whether a gateway's last refresh left anything to report, and what: in the
 * reader's language, from the code the backend sends rather than a sentence of
 * its own (#340).
 */
const RefreshBadge: FC<{ health: InstanceHealth }> = ({ health }) => {
  const { t } = useTranslation();
  const reason = healthReason(t, health);
  return reason ? (
    <Tooltip label={reason}>
      <Badge color="red" variant="dot" size="sm">{t('overview.logError')}</Badge>
    </Tooltip>
  ) : (
    <Badge color="green" variant="dot" size="sm">{t('overview.stable')}</Badge>
  );
};

const Overview = () => {
  const { t } = useTranslation();
  const [data, setData] = useState<OverviewData | null>(null);
  const [loading, setLoading] = useState(true);
  // Expanded CP rows: which decoupled instances currently show their nodes
  // underneath (spec v3.0 §6.9 — the overview's read-only node table).
  const [expanded, setExpanded] = useState<Set<string>>(new Set());

  const toggleExpanded = (instanceID: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(instanceID)) {
        next.delete(instanceID);
      } else {
        next.add(instanceID);
      }
      return next;
    });
  };

  // Label helpers with the keys written in full at each site (the repo's i18n
  // rule bans dynamic keys). A state the code does not know reads as a dash.
  const gatewayStateLabel = (state?: string): string => {
    switch (state) {
      case 'up': return t('nodes.status.up');
      case 'down': return t('nodes.status.down');
      case 'tls_error': return t('nodes.status.tls_error');
      case 'not_configured': return t('nodes.status.not_configured');
      default: return '—';
    }
  };

  const configStateLabel = (state?: string): string => {
    switch (state) {
      case 'in_sync': return t('nodes.configSync.in_sync');
      case 'drift_pending': return t('nodes.configSync.drift_pending');
      case 'drift': return t('nodes.configSync.drift');
      case 'too_large': return t('nodes.configSync.too_large');
      case 'na': return t('nodes.configSync.na');
      case 'unknown': return t('nodes.configSync.unknown');
      default: return '—';
    }
  };

  const pluginsStateLabel = (state?: string): string => {
    switch (state) {
      case 'same': return t('nodes.plugins.same');
      case 'different': return t('nodes.plugins.different');
      case 'na': return t('nodes.plugins.na');
      case 'unknown': return t('nodes.plugins.unknown');
      default: return '—';
    }
  };

  // Friendly name of the deployment type (spec v3.0 §3.7): "Standard" for a
  // single/traditional gateway, "Multi-Node" for a decoupled instance whose
  // Control Plane manages several Data Plane nodes. An instance an older
  // backend sends no type for reads as a dash.
  const instanceTypeLabel = (type?: string): string => {
    switch (type) {
      case 'standard': return t('overview.typeStandard');
      case 'decoupled': return t('overview.typeMultiNode');
      default: return '—';
    }
  };

  const fetchOverview = useCallback(async (forceRefresh = false) => {
    setLoading(true);
    try {
      // Read before it is shown: a body that is not an overview throws here
      // rather than reaching state, where reading its counters replaced the
      // page with the root's error component (#165). A non-2xx now reports
      // too - it used to leave the last numbers on screen with nothing said.
      setData(await overviewApi.get(forceRefresh));
    } catch (err) {
      notifications.show({
        // A fixed id: this runs again every 30s, and an outage otherwise
        // stacks one notification per tick until it fills the screen.
        id: 'overview-load-failed',
        title: t('overview.loadFailedTitle'),
        message: describeError(err, t('overview.loadFailed')),
        color: 'red',
      });
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    // A fetch on mount, then every 30s. The setState this rule flags is that
    // request's own loading flag, raised as it starts — not state derived from
    // other state.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    fetchOverview(true);
    const timer = setInterval(() => fetchOverview(true), 30000);
    return () => clearInterval(timer);
  }, [fetchOverview]);

  if (loading && !data) {
    return (
      <Center style={{ height: '50vh' }}>
        <Loader size="lg" />
      </Center>
    );
  }

  const activePercent = data ? (data.active_instances / data.total_instances) * 100 : 0;

  return (
    <Container size="xl" className="animate-fade-in-up">
      <Box className="PageTitle-root" mb="xl">
        <Group justify="space-between">
          <Box>
            <Title order={1}>{t('overview.title')}</Title>
            <Text c="dimmed" mt={4}>
              {t('overview.subtitle')}
            </Text>
          </Box>
          <Button 
            variant="light" 
            leftSection={<IconRefresh width="18" height="18" />}
            onClick={() => fetchOverview(true)}
            loading={loading}
          >
            {t('overview.refresh')}
          </Button>
        </Group>
      </Box>

      <Grid gutter="lg">
        {/* Health Summary Widget */}
        <Grid.Col span={{ base: 12, md: 4 }}>
          <Paper className="Card-root" p="xl" h="100%">
            <Group justify="space-between" mb="md">
              <Text fw={600} size="lg">{t('overview.gatewayHealth')}</Text>
              <ThemeIcon variant="light" color="apisix-red" size="lg" radius="md">
                <IconActivity width="20" height="20" />
              </ThemeIcon>
            </Group>
            
            <Center>
              <RingProgress
                size={160}
                thickness={14}
                roundCaps
                label={
                  <Center>
                    <Stack gap={0} align="center">
                      <Text fw={700} size="xl">{data?.active_instances}/{data?.total_instances}</Text>
                      <Text size="xs" c="dimmed">{t('overview.online')}</Text>
                    </Stack>
                  </Center>
                }
                sections={[
                  { value: activePercent, color: 'green', tooltip: t('overview.healthyGateways') },
                  { value: 100 - activePercent, color: 'red', tooltip: t('overview.disconnectedGateways') },
                ]}
              />
            </Center>
            
            <Stack gap="xs" mt="lg">
              <Group justify="space-between">
                <Text size="sm" c="dimmed">{t('overview.operationalStatus')}</Text>
                <Badge color={activePercent === 100 ? 'green' : 'orange'} variant="light">
                  {activePercent === 100 ? t('overview.allClear') : t('overview.issuesDetected')}
                </Badge>
              </Group>
            </Stack>
          </Paper>
        </Grid.Col>

        {/* Global Resource Stats Widget */}
        <Grid.Col span={{ base: 12, md: 8 }}>
          <Paper className="Card-root" p="xl" h="100%">
            <Group justify="space-between" mb="xl">
              <Box>
                <Text fw={600} size="lg">{t('overview.resourceMatrix')}</Text>
                <Text size="xs" c="dimmed">{t('overview.resourceMatrixDesc')}</Text>
              </Box>
              <ThemeIcon variant="light" color="blue" size="lg" radius="md">
                <IconServer width="20" height="20" />
              </ThemeIcon>
            </Group>

            <SimpleGrid cols={{ base: 1, sm: 3 }} spacing="xl">
              <Box>
                <Group gap="xs" mb="xs">
                  <IconRoute width="18" height="18" color="var(--brand)" />
                  <Text size="sm" fw={500} c="dimmed">{t('overview.totalRoutes')}</Text>
                </Group>
                <Title order={2}>{data?.global_stats.routes}</Title>
              </Box>
              <Box>
                <Group gap="xs" mb="xs">
                  <IconService width="18" height="18" color="var(--brand)" />
                  <Text size="sm" fw={500} c="dimmed">{t('overview.totalServices')}</Text>
                </Group>
                <Title order={2}>{data?.global_stats.services}</Title>
              </Box>
              <Box>
                <Group gap="xs" mb="xs">
                  <IconUpstream width="18" height="18" color="var(--brand)" />
                  <Text size="sm" fw={500} c="dimmed">{t('overview.totalUpstreams')}</Text>
                </Group>
                <Title order={2}>{data?.global_stats.upstreams}</Title>
              </Box>
            </SimpleGrid>

            {/* A sum over what could be counted. A gateway left out of it
                without a word reads as a smaller estate rather than as an
                incomplete answer (#286). */}
            {!!data?.uncounted_instances && (
              <Text size="xs" c="dimmed" mt="md" data-testid="overview-uncounted">
                {t('overview.uncountedInstances', {
                  count: data.uncounted_instances,
                })}
              </Text>
            )}

            <Paper withBorder p="md" mt="xl" bg="var(--surface-1)" radius="md">
              <Group justify="space-between">
                <Text size="sm" fw={500}>{t('overview.systemConfig')}</Text>
                <Text size="xs" c="dimmed">{t('overview.systemConfigDesc')}</Text>
              </Group>
            </Paper>
          </Paper>
        </Grid.Col>

        {/* Detailed Instance Health List */}
        <Grid.Col span={12}>
          <Paper className="Card-root" p="xl">
            <Title order={3} mb="lg">{t('overview.connectivity')}</Title>
            <Table horizontalSpacing="md" verticalSpacing="sm">
              <Table.Thead>
                <Table.Tr>
                  <Table.Th>{t('overview.columnInstance')}</Table.Th>
                  <Table.Th>{t('overview.columnInstanceType')}</Table.Th>
                  <Table.Th>{t('overview.columnConnectivity')}</Table.Th>
                  <Table.Th>{t('overview.columnClusterHealth')}</Table.Th>
                  <Table.Th>{t('overview.columnLastCheck')}</Table.Th>
                  <Table.Th style={{ textAlign: 'right' }}>{t('overview.columnDiagnostic')}</Table.Th>
                </Table.Tr>
              </Table.Thead>
              <Table.Tbody>
                {data?.all_instances.map((inst, index) => {
                  const expandable = !!inst.nodes && inst.nodes.length > 0;
                  const isOpen = expanded.has(inst.instance_id);
                  return (
                  <Fragment key={inst.instance_id}>
                  <Table.Tr
                    className={`stagger-${(index % 5) + 1}${expandable ? ' overview-cp-row' : ''}`}
                    onClick={expandable ? () => toggleExpanded(inst.instance_id) : undefined}
                    style={expandable ? { cursor: 'pointer' } : undefined}
                  >
                    <Table.Td>
                      <Group gap="xs" wrap="nowrap">
                        {expandable && (
                          <IconChevronDown
                            width="16"
                            height="16"
                            style={{
                              transition: 'transform 150ms ease',
                              transform: isOpen ? 'rotate(180deg)' : 'none',
                              flexShrink: 0,
                              color: 'var(--mantine-color-dimmed)',
                            }}
                          />
                        )}
                        <Box>
                          <Text fw={600} size="sm">{inst.name}</Text>
                          <Text size="10px" ff="monospace" c="dimmed">{inst.instance_id}</Text>
                        </Box>
                      </Group>
                    </Table.Td>
                    <Table.Td>
                      <Text size="sm">{instanceTypeLabel(inst.type)}</Text>
                    </Table.Td>
                    <Table.Td>
                      {/* Three states, not two: a gateway the refresh did not
                          get to is not one it reached and found unwell, and
                          red would say it was (#286, #330). */}
                      <Group gap="xs">
                        {inst.status === 'Connected' ? (
                          <IconCheck width="16" height="16" color="green" />
                        ) : inst.status === 'Unknown' ? (
                          <IconWarning width="16" height="16" color="gray" />
                        ) : (
                          <IconError width="16" height="16" color="red" />
                        )}
                        <Text
                          size="sm"
                          fw={500}
                          c={
                            inst.status === 'Connected'
                              ? 'green'
                              : inst.status === 'Unknown'
                                ? 'dimmed'
                                : 'red'
                          }
                        >
                          {inst.status}
                        </Text>
                      </Group>
                    </Table.Td>
                    <Table.Td>
                      {/* Node health summary for decoupled instances. The backend sends it
                          to the super admin only: the overview is the same for every
                          user, so other roles read their instance's through /cluster. */}
                      {/* One line: the cluster state, then the node count in
                          parentheses, e.g. "Healthy (2/2 nodes · 1 disabled)". */}
                      {inst.cluster_health && inst.cluster_health !== 'absent' ? (
                        <Group gap="xs" wrap="nowrap">
                          <ClusterHealthBadge health={inst.cluster_health} />
                          <Text size="xs" c="dimmed">
                            ({inst.node_disabled_count && inst.node_disabled_count > 0
                              ? t('nodes.instance.clusterSummary', {
                                  active: inst.nodes_healthy ?? 0,
                                  total: inst.nodes_active_count ?? 0,
                                  disabled: inst.node_disabled_count,
                                })
                              : t('nodes.instance.clusterSummaryNoDisabled', {
                                  active: inst.nodes_healthy ?? 0,
                                  total: inst.nodes_active_count ?? 0,
                                })}
                            )
                          </Text>
                        </Group>
                      ) : (
                        <Text size="xs" c="dimmed">—</Text>
                      )}
                    </Table.Td>
                    <Table.Td>
                      <Text size="xs" c="dimmed">
                        {new Date(inst.last_check).toLocaleTimeString()}
                      </Text>
                    </Table.Td>
                    <Table.Td style={{ textAlign: 'right' }}>
                      <RefreshBadge health={inst} />
                    </Table.Td>
                  </Table.Tr>
                  {isOpen && inst.nodes && (
                    <Table.Tr key={`${inst.instance_id}-nodes`}>
                      <Table.Td colSpan={6} p={0} style={{ backgroundColor: 'var(--mantine-color-gray-0)' }}>
                        <Box px="md" py="sm">
                          <Text size="xs" fw={600} c="dimmed" tt="uppercase" mb={4}>
                            {t('nodes.overview.clusterNodes')}
                          </Text>
                          <Table verticalSpacing={4} horizontalSpacing="sm" fz="xs">
                            <Table.Thead>
                              <Table.Tr>
                                <Table.Th>{t('nodes.columnName')}</Table.Th>
                                <Table.Th>{t('nodes.columnState')}</Table.Th>
                                <Table.Th>{t('nodes.columnGateway')}</Table.Th>
                                <Table.Th>{t('nodes.columnConfig')}</Table.Th>
                                <Table.Th>{t('nodes.columnPlugins')}</Table.Th>
                              </Table.Tr>
                            </Table.Thead>
                            <Table.Tbody>
                              {inst.nodes.map((node: InstanceNodeHealth) => (
                                <Table.Tr
                                  key={node.id}
                                  style={node.enabled ? undefined : { opacity: 0.55 }}
                                >
                                  <Table.Td>
                                    <Text size="sm" fw={500} c={node.enabled ? undefined : 'dimmed'}>
                                      {node.name}
                                    </Text>
                                    {!node.enabled && node.disabled_at && (
                                      <Text size="10px" c="dimmed">
                                        {t('nodes.disabledSince', {
                                          date: new Date(node.disabled_at).toLocaleDateString(),
                                        })}
                                      </Text>
                                    )}
                                    {node.disabled_reminder && (
                                      <Text size="10px" c="orange">
                                        ⚠ {t('nodes.drawer.disabledReminder', {
                                          days: node.disabled_at
                                            ? dayjs().diff(dayjs(node.disabled_at), 'day')
                                            : 0,
                                        })}
                                      </Text>
                                    )}
                                  </Table.Td>
                                  <Table.Td>
                                    <NodeStatusBadge state={node.state as NodeState} reason={node.degraded_reason} />
                                  </Table.Td>
                                  <Table.Td>
                                    {node.enabled ? (
                                      <Text size="sm">{gatewayStateLabel(node.gateway_state)}</Text>
                                    ) : (
                                      <Text size="sm" c="dimmed">—</Text>
                                    )}
                                  </Table.Td>
                                  <Table.Td>
                                    <Text size="sm">
                                      {node.enabled ? configStateLabel(node.config_state) : '—'}
                                    </Text>
                                  </Table.Td>
                                  <Table.Td>
                                    <Text size="sm">
                                      {node.enabled ? pluginsStateLabel(node.plugins_state) : '—'}
                                    </Text>
                                  </Table.Td>
                                </Table.Tr>
                              ))}
                            </Table.Tbody>
                          </Table>
                        </Box>
                      </Table.Td>
                    </Table.Tr>
                  )}
                  </Fragment>
                  );
                })}
              </Table.Tbody>
            </Table>
          </Paper>
        </Grid.Col>
      </Grid>
    </Container>
  );
};

export const Route = createFileRoute('/overview/')({
  component: Overview,
});

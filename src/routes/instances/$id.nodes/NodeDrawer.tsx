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

import { Badge, Box, Divider, Drawer, Group, ScrollArea, Stack, Text, ThemeIcon, Tooltip } from '@mantine/core';
import dayjs from 'dayjs';
import relativeTime from 'dayjs/plugin/relativeTime';
import { useTranslation } from 'react-i18next';

import type { NodeWithStatus } from '@/apis/nodes';
import { ConfigSyncBadge } from '@/components/ConfigSyncBadge';
import { NodeStatusBadge } from '@/components/NodeStatusBadge';
import { usePermission } from '@/hooks/usePermission';
import IconCheck from '~icons/material-symbols/check-circle-outline';
import IconError from '~icons/material-symbols/error-outline';
import IconWarning from '~icons/material-symbols/warning-outline';

dayjs.extend(relativeTime);

type NodeDrawerProps = {
  node: NodeWithStatus | null;
  onClose: () => void;
};

const SectionHeader = ({ title }: { title: string }) => (
  <Text fw={600} size="sm" c="dimmed" tt="uppercase" mb="xs">
    {title}
  </Text>
);

const KeyValue = ({ label, value }: { label: string; value: React.ReactNode }) => (
  <Group justify="space-between">
    <Text size="sm" c="dimmed">
      {label}
    </Text>
    <Text size="sm">{value}</Text>
  </Group>
);

export const NodeDrawer = ({ node, onClose }: NodeDrawerProps) => {
  const { t } = useTranslation();
  const { isSuperAdmin } = usePermission();

  if (!node) return null;

  return (
    <Drawer opened={node !== null} onClose={onClose} position="right" size="lg" title={node.name}>
      <ScrollArea style={{ height: 'calc(100vh - 80px)' }}>
        <Stack gap="md" p="md">
          {/* Section 1 — General */}
          <Box>
            <SectionHeader title={t('nodes.drawer.general')} />
            <Stack gap="xs">
              <KeyValue label={t('nodes.drawer.name')} value={node.name} />
              <KeyValue label={t('nodes.drawer.description')} value={node.description || '—'} />
              <KeyValue
                label={t('nodes.drawer.controlApiUrl')}
                value={
                  <Text size="sm" ff="monospace">
                    {node.control_api_url}
                  </Text>
                }
              />
              <KeyValue
                label={t('nodes.drawer.gatewayUrl')}
                value={
                  <Text size="sm" ff="monospace">
                    {node.gateway_url || '—'}
                  </Text>
                }
              />
              <KeyValue
                label={t('nodes.drawer.enabled')}
                value={
                  <Badge color={node.enabled ? 'green' : 'gray'}>
                    {node.enabled ? t('nodes.drawer.enabledYes') : t('nodes.drawer.enabledNo')}
                  </Badge>
                }
              />
              {node.created_at && (
                <KeyValue
                  label={t('nodes.drawer.createdAt')}
                  value={dayjs(node.created_at).format('YYYY-MM-DD HH:mm:ss')}
                />
              )}
              {node.updated_at && (
                <KeyValue
                  label={t('nodes.drawer.updatedAt')}
                  value={dayjs(node.updated_at).format('YYYY-MM-DD HH:mm:ss')}
                />
              )}
            </Stack>
          </Box>

          {/* Section 2 — State */}
          {node.status && (
            <>
              <Divider my="md" />
              <Box>
                <SectionHeader title={t('nodes.drawer.state')} />
                <Stack gap="xs">
                  <KeyValue
                    label={t('nodes.drawer.overallState')}
                    value={
                      <NodeStatusBadge
                        state={node.status.state}
                        reason={node.status.degraded_reason}
                      />
                    }
                  />
                  <KeyValue
                    label={t('nodes.drawer.controlApi')}
                    value={
                      <Group gap="xs">
                        <ThemeIcon
                          size="xs"
                          color={node.status.control_api.reachable ? 'green' : 'red'}
                          variant="transparent"
                        >
                          {node.status.control_api.reachable ? <IconCheck /> : <IconError />}
                        </ThemeIcon>
                        <Text size="sm">
                          {node.status.control_api.reachable
                            ? t('nodes.drawer.reachable')
                            : t('nodes.drawer.unreachable')}
                        </Text>
                        {node.status.control_api.latency_ms > 0 && (
                          <Text size="sm" c="dimmed">
                            ({node.status.control_api.latency_ms}ms)
                          </Text>
                        )}
                      </Group>
                    }
                  />
                  <KeyValue
                    label={t('nodes.drawer.gateway')}
                    value={
                      <Group gap="xs">
                        <Badge
                          color={
                            node.status.gateway.state === 'up'
                              ? 'green'
                              : node.status.gateway.state === 'down'
                                ? 'red'
                                : 'gray'
                          }
                        >
                          {t(`nodes.status.${node.status.gateway.state}`)}
                        </Badge>
                        {node.status.gateway.http_status && (
                          <Text size="sm" c="dimmed">
                            HTTP {node.status.gateway.http_status}
                          </Text>
                        )}
                        {node.status.gateway.latency_ms > 0 && (
                          <Text size="sm" c="dimmed">
                            ({node.status.gateway.latency_ms}ms)
                          </Text>
                        )}
                      </Group>
                    }
                  />
                  <KeyValue
                    label={t('nodes.drawer.lastChecked')}
                    value={dayjs(node.status.last_check_at).fromNow()}
                  />
                </Stack>
              </Box>
            </>
          )}

          {/* Section 3 — Config Sync */}
          {node.status && (
            <>
              <Divider my="md" />
              <Box>
                <SectionHeader title={t('nodes.drawer.config')} />
                <Stack gap="xs">
                  <KeyValue
                    label={t('nodes.drawer.overallConfig')}
                    value={<ConfigSyncBadge state={node.status.config.state} />}
                  />
                  <KeyValue
                    label={t('nodes.drawer.routes')}
                    value={
                      <Group gap="xs">
                        <ConfigSyncBadge state={node.status.config.routes_state} />
                        <Text size="sm" c="dimmed">
                          (max: {node.status.config.max_index_routes})
                        </Text>
                      </Group>
                    }
                  />
                  <KeyValue
                    label={t('nodes.drawer.services')}
                    value={
                      <Group gap="xs">
                        <ConfigSyncBadge state={node.status.config.services_state} />
                        <Text size="sm" c="dimmed">
                          (max: {node.status.config.max_index_services})
                        </Text>
                      </Group>
                    }
                  />
                  <KeyValue
                    label={t('nodes.drawer.upstreams')}
                    value={
                      <Group gap="xs">
                        <ConfigSyncBadge state={node.status.config.upstreams_state} />
                        <Text size="sm" c="dimmed">
                          (max: {node.status.config.max_index_upstreams})
                        </Text>
                      </Group>
                    }
                  />
                  {node.status.config.drift_types && node.status.config.drift_types.length > 0 && (
                    <KeyValue
                      label={t('nodes.drawer.driftTypes')}
                      value={
                        <Group gap="xs">
                          {node.status.config.drift_types.map((type) => (
                            <Badge key={type} color="orange" size="sm">
                              {type}
                            </Badge>
                          ))}
                        </Group>
                      }
                    />
                  )}
                  {node.status.config.drift_cycles > 0 && (
                    <KeyValue
                      label={t('nodes.drawer.driftCycles')}
                      value={t('nodes.drawer.cycles', { count: node.status.config.drift_cycles })}
                    />
                  )}
                  {node.status.config.behind && (
                    <Group gap="xs">
                      <IconWarning size={16} color="orange" />
                      <Text size="sm" c="orange">
                        {t('nodes.drawer.behind')}
                      </Text>
                    </Group>
                  )}
                  {node.status.config.ahead && (
                    <Group gap="xs">
                      <IconWarning size={16} color="orange" />
                      <Text size="sm" c="orange">
                        {t('nodes.drawer.ahead')}
                      </Text>
                    </Group>
                  )}
                  {node.status.config.state === 'drift' && (
                    <Group gap="xs" mt="xs">
                      <Text size="sm" c="dimmed">
                        {t('nodes.drawer.testPropagationHint')}
                      </Text>
                    </Group>
                  )}
                </Stack>
              </Box>
            </>
          )}

          {/* Section 4 — Backends */}
          {node.status && (
            <>
              <Divider my="md" />
              <Box>
                <SectionHeader title={t('nodes.drawer.backends')} />
                <Stack gap="xs">
                  {node.status.health.backends_state === 'measured' ? (
                    <KeyValue
                      label={t('nodes.drawer.backendsHealth')}
                      value={t('nodes.backends.measured', {
                        healthy: node.status.health.backends_healthy,
                        total: node.status.health.backends_total,
                      })}
                    />
                  ) : node.status.health.backends_state === 'not_measured' ? (
                    <KeyValue
                      label={t('nodes.drawer.backendsHealth')}
                      value={
                        <Tooltip label={t('nodes.backends.notMeasured')}>
                          <Text size="sm" c="dimmed">
                            —
                          </Text>
                        </Tooltip>
                      }
                    />
                  ) : (
                    <KeyValue
                      label={t('nodes.drawer.backendsHealth')}
                      value={
                        <Tooltip label={t('nodes.backends.notConfigured')}>
                          <Text size="sm" c="dimmed">
                            —
                          </Text>
                        </Tooltip>
                      }
                    />
                  )}
                </Stack>
              </Box>
            </>
          )}

          {/* Section 5 — Plugins */}
          {node.status && (
            <>
              <Divider my="md" />
              <Box>
                <SectionHeader title={t('nodes.drawer.plugins')} />
                <Stack gap="xs">
                  <KeyValue
                    label={t('nodes.drawer.pluginState')}
                    value={
                      <Badge
                        color={
                          node.status.plugins.state === 'same'
                            ? 'green'
                            : node.status.plugins.state === 'different'
                              ? 'orange'
                              : 'gray'
                        }
                      >
                        {t(`nodes.plugins.${node.status.plugins.state}`)}
                      </Badge>
                    }
                  />
                  {node.status.plugins.schema_fingerprint && (
                    <KeyValue
                      label={t('nodes.drawer.schemaFingerprint')}
                      value={
                        <Text size="sm" ff="monospace">
                          {node.status.plugins.schema_fingerprint.length > 12
                            ? `${node.status.plugins.schema_fingerprint.slice(0, 12)}...`
                            : node.status.plugins.schema_fingerprint}
                        </Text>
                      }
                    />
                  )}
                </Stack>
              </Box>
            </>
          )}

          {/* Section 6 — Metadata (super_admin only) */}
          {isSuperAdmin && (
            <>
              <Divider my="md" />
              <Box>
                <SectionHeader title={t('nodes.drawer.metadata')} />
                <Stack gap="xs">
                  {node.status?.last_error && (
                    <KeyValue
                      label={t('nodes.drawer.lastError')}
                      value={
                        <Text size="sm" c="red">
                          {node.status.last_error}
                        </Text>
                      }
                    />
                  )}
                  {node.disabled_at && (
                    <KeyValue
                      label={t('nodes.drawer.disabledAt')}
                      value={dayjs(node.disabled_at).format('YYYY-MM-DD HH:mm:ss')}
                    />
                  )}
                  {node.status?.disabled_reminder && (
                    <Group gap="xs">
                      <IconWarning size={16} color="orange" />
                      <Text size="sm" c="orange">
                        {t('nodes.drawer.disabledReminder', {
                          days: node.disabled_at
                            ? dayjs().diff(dayjs(node.disabled_at), 'day')
                            : 0,
                        })}
                      </Text>
                    </Group>
                  )}
                </Stack>
              </Box>
            </>
          )}
        </Stack>
      </ScrollArea>
    </Drawer>
  );
};

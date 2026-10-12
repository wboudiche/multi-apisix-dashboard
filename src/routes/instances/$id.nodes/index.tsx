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
  Alert,
  Badge,
  Box,
  Button,
  Container,
  Group,
  Modal,
  Paper,
  Stack,
  Switch,
  Table,
  Text,
  Textarea,
  TextInput,
  Title,
  Tooltip,
} from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createFileRoute, useParams } from '@tanstack/react-router';
import dayjs from 'dayjs';
import relativeTime from 'dayjs/plugin/relativeTime';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { instanceApi } from '@/apis/instances';
import {
  type CreateNodeRequest,
  getNodeConflict,
  nodeApi,
  NODE_CONFLICT,
  type NodeWithStatus,
} from '@/apis/nodes';
import { ConfigSyncBadge } from '@/components/ConfigSyncBadge';
import { NodeStatusBadge } from '@/components/NodeStatusBadge';
import { usePermission } from '@/hooks/usePermission';
import { describeError } from '@/utils/api-error';
import IconDelete from '~icons/material-symbols/delete-forever-outline';
import IconEdit from '~icons/material-symbols/edit-outline';
import IconPlus from '~icons/material-symbols/add';
import IconTest from '~icons/material-symbols/network-check';
import IconWarning from '~icons/material-symbols/warning-outline';

import { NodeDrawer } from './NodeDrawer';

dayjs.extend(relativeTime);

export const Route = createFileRoute('/instances/$id/nodes/')({
  component: NodesPage,
});

function NodesPage() {
  const { t } = useTranslation();
  const { isSuperAdmin } = usePermission();
  const queryClient = useQueryClient();
  const [formOpen, setFormOpen] = useState(false);
  const [editingNode, setEditingNode] = useState<NodeWithStatus | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<NodeWithStatus | null>(null);
  const [selectedNode, setSelectedNode] = useState<NodeWithStatus | null>(null);

  // Get instance ID from route params
  const { id: instanceId } = useParams({ from: '/instances/$id/nodes/' });

  // Fetch instance to check type
  const { data: instance } = useQuery({
    queryKey: ['instances', instanceId],
    queryFn: () => instanceApi.get(instanceId),
    enabled: !!instanceId,
  });

  // Fetch nodes list
  const { data: nodes = [], isLoading } = useQuery({
    queryKey: ['nodes', instanceId],
    queryFn: () => nodeApi.list(instanceId),
    enabled: !!instanceId && instance?.type === 'decoupled',
  });

  const form = useForm<CreateNodeRequest>({
    initialValues: {
      name: '',
      description: '',
      control_api_url: '',
      gateway_url: '',
      enabled: true,
    },
    validate: {
      name: (value) => (!value ? t('form.error.required') : null),
      control_api_url: (value) => {
        if (!value) return t('form.error.required');
        try {
          const url = new URL(value);
          if (!['http:', 'https:'].includes(url.protocol)) {
            return t('form.error.invalidUrl');
          }
          if (url.username || url.password) {
            return t('nodes.form.noCredentialsInUrl');
          }
        } catch {
          return t('form.error.invalidUrl');
        }
        return null;
      },
      gateway_url: (value) => {
        if (!value) return null;
        try {
          const url = new URL(value);
          if (!['http:', 'https:'].includes(url.protocol)) {
            return t('form.error.invalidUrl');
          }
          if (url.username || url.password) {
            return t('nodes.form.noCredentialsInUrl');
          }
        } catch {
          return t('form.error.invalidUrl');
        }
        return null;
      },
    },
  });

  const createMutation = useMutation({
    mutationFn: (data: CreateNodeRequest) => nodeApi.create(instanceId, data),
    onSuccess: () => {
      notifications.show({
        title: t('nodes.createSuccess'),
        message: '',
        color: 'green',
      });
      queryClient.invalidateQueries({ queryKey: ['nodes', instanceId] });
      setFormOpen(false);
      form.reset();
    },
    onError: (error) => {
      const conflict = getNodeConflict(error);
      if (conflict?.code === NODE_CONFLICT.duplicateName) {
        notifications.show({
          title: t('nodes.createFailed'),
          message: t('nodes.conflicts.duplicateName', { name: conflict.conflicting_node }),
          color: 'red',
        });
      } else if (conflict?.code === NODE_CONFLICT.duplicateURL) {
        notifications.show({
          title: t('nodes.createFailed'),
          message: t('nodes.conflicts.duplicateUrl', { name: conflict.conflicting_node }),
          color: 'red',
        });
      } else {
        notifications.show({
          title: t('nodes.createFailed'),
          message: describeError(t, error),
          color: 'red',
        });
      }
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ nodeId, data }: { nodeId: string; data: Partial<CreateNodeRequest> }) =>
      nodeApi.update(instanceId, nodeId, data),
    onSuccess: () => {
      notifications.show({
        title: t('nodes.updateSuccess'),
        message: '',
        color: 'green',
      });
      queryClient.invalidateQueries({ queryKey: ['nodes', instanceId] });
      setFormOpen(false);
      setEditingNode(null);
      form.reset();
    },
    onError: (error) => {
      notifications.show({
        title: t('nodes.updateFailed'),
        message: describeError(t, error),
        color: 'red',
      });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (nodeId: string) => nodeApi.delete(instanceId, nodeId),
    onSuccess: () => {
      notifications.show({
        title: t('nodes.deleteSuccess'),
        message: '',
        color: 'green',
      });
      queryClient.invalidateQueries({ queryKey: ['nodes', instanceId] });
      setDeleteTarget(null);
    },
    onError: (error) => {
      notifications.show({
        title: t('nodes.deleteFailed'),
        message: describeError(t, error),
        color: 'red',
      });
    },
  });

  const testMutation = useMutation({
    mutationFn: (nodeId: string) => nodeApi.test(instanceId, nodeId),
    onSuccess: () => {
      notifications.show({
        title: t('nodes.testSuccess'),
        message: '',
        color: 'green',
      });
    },
    onError: (error) => {
      notifications.show({
        title: t('nodes.testFailed'),
        message: describeError(t, error),
        color: 'red',
      });
    },
  });

  const handleOpenForm = (node?: NodeWithStatus) => {
    if (node) {
      setEditingNode(node);
      form.setValues({
        name: node.name,
        description: node.description,
        control_api_url: node.control_api_url,
        gateway_url: node.gateway_url,
        enabled: node.enabled,
      });
    } else {
      setEditingNode(null);
      form.reset();
    }
    setFormOpen(true);
  };

  const handleSubmit = form.onSubmit((values) => {
    if (editingNode) {
      updateMutation.mutate({ nodeId: editingNode.id, data: values });
    } else {
      createMutation.mutate(values);
    }
  });

  // RBAC check
  if (!isSuperAdmin) {
    return (
      <Container size="sm" py="xl">
        <Alert color="red" title={t('instances.accessDeniedTitle')}>
          {t('instances.accessDeniedBody')}
        </Alert>
      </Container>
    );
  }

  // Type guard check
  if (instance && instance.type !== 'decoupled') {
    return (
      <Container size="sm" py="xl">
        <Alert color="blue">{t('nodes.decoupledOnly')}</Alert>
      </Container>
    );
  }

  return (
    <Container size="xl" py="md">
      <Stack gap="md">
        <Group justify="space-between">
          <Title order={2}>{t('nodes.title')}</Title>
          <Button leftSection={<IconPlus />} onClick={() => handleOpenForm()}>
            {t('nodes.addNode')}
          </Button>
        </Group>

        {nodes.length === 0 && !isLoading ? (
          <Paper p="xl" withBorder>
            <Stack align="center" gap="sm">
              <Text c="dimmed" size="lg">
                {t('nodes.noNodes')}
              </Text>
              <Text c="dimmed" size="sm">
                {t('nodes.noNodesBody')}
              </Text>
            </Stack>
          </Paper>
        ) : (
          <Paper withBorder>
            <Table.ScrollContainer minWidth={800}>
              <Table>
                <Table.Thead>
                  <Table.Tr>
                    <Table.Th>{t('nodes.columnName')}</Table.Th>
                    <Table.Th>{t('nodes.columnControlApi')}</Table.Th>
                    <Table.Th>{t('nodes.columnGateway')}</Table.Th>
                    <Table.Th>{t('nodes.columnState')}</Table.Th>
                    <Table.Th>{t('nodes.columnConfig')}</Table.Th>
                    <Table.Th>{t('nodes.columnBackends')}</Table.Th>
                    <Table.Th>{t('nodes.columnPlugins')}</Table.Th>
                    <Table.Th>{t('nodes.columnActions')}</Table.Th>
                  </Table.Tr>
                </Table.Thead>
                <Table.Tbody>
                  {nodes.map((node) => {
                    const isDisabled = !node.enabled;
                    const disabledDays = node.disabled_at
                      ? dayjs().diff(dayjs(node.disabled_at), 'day')
                      : 0;
                    const showReminder = node.status?.disabled_reminder;

                    return (
                      <Table.Tr
                        key={node.id}
                        style={{ cursor: 'pointer', opacity: isDisabled ? 0.6 : 1 }}
                        onClick={() => setSelectedNode(node)}
                      >
                        <Table.Td>
                          <Stack gap={0}>
                            <Text fw={500}>{node.name}</Text>
                            {node.description && (
                              <Text size="xs" c="dimmed">
                                {node.description}
                              </Text>
                            )}
                          </Stack>
                        </Table.Td>
                        <Table.Td>
                          <Text size="sm" c="dimmed">
                            {node.control_api_url}
                          </Text>
                        </Table.Td>
                        <Table.Td>
                          <Text size="sm" c="dimmed">
                            {node.gateway_url || '—'}
                          </Text>
                        </Table.Td>
                        <Table.Td>
                          <Stack gap="xs">
                            {node.status ? (
                              <NodeStatusBadge
                                state={node.status.state}
                                reason={node.status.degraded_reason}
                              />
                            ) : (
                              <Badge color="gray">{t('nodes.status.unknown')}</Badge>
                            )}
                            {isDisabled && node.disabled_at && (
                              <Text size="xs" c="dimmed">
                                {t('nodes.disabledSince', {
                                  date: dayjs(node.disabled_at).format('YYYY-MM-DD'),
                                })}
                              </Text>
                            )}
                            {showReminder && (
                              <Group gap="xs">
                                <IconWarning size={14} />
                                <Text size="xs" c="orange">
                                  {t('nodes.drawer.disabledReminder', { days: disabledDays })}
                                </Text>
                              </Group>
                            )}
                          </Stack>
                        </Table.Td>
                        <Table.Td>
                          {node.status?.config ? (
                            <ConfigSyncBadge state={node.status.config.state} />
                          ) : (
                            <Text size="sm" c="dimmed">
                              —
                            </Text>
                          )}
                        </Table.Td>
                        <Table.Td>
                          {node.status?.health.backends_state === 'measured' ? (
                            <Text size="sm">
                              {t('nodes.backends.measured', {
                                healthy: node.status.health.backends_healthy,
                                total: node.status.health.backends_total,
                              })}
                            </Text>
                          ) : node.status?.health.backends_state === 'not_measured' ? (
                            <Tooltip label={t('nodes.backends.notMeasured')}>
                              <Text size="sm" c="dimmed">
                                —
                              </Text>
                            </Tooltip>
                          ) : (
                            <Tooltip label={t('nodes.backends.notConfigured')}>
                              <Text size="sm" c="dimmed">
                                —
                              </Text>
                            </Tooltip>
                          )}
                        </Table.Td>
                        <Table.Td>
                          {node.status?.plugins.state === 'same' ? (
                            <Badge color="green">{t('nodes.plugins.same')}</Badge>
                          ) : node.status?.plugins.state === 'different' ? (
                            <Badge color="orange">{t('nodes.plugins.different')}</Badge>
                          ) : (
                            <Badge color="gray">{t('nodes.plugins.na')}</Badge>
                          )}
                        </Table.Td>
                        <Table.Td>
                          <Group gap="xs">
                            <Tooltip label={t('nodes.actionTest')}>
                              <ActionIcon
                                variant="subtle"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  testMutation.mutate(node.id);
                                }}
                                loading={testMutation.isPending}
                              >
                                <IconTest />
                              </ActionIcon>
                            </Tooltip>
                            <Tooltip label={t('nodes.actionEdit')}>
                              <ActionIcon
                                variant="subtle"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  handleOpenForm(node);
                                }}
                              >
                                <IconEdit />
                              </ActionIcon>
                            </Tooltip>
                            <Tooltip label={t('nodes.actionDelete')}>
                              <ActionIcon
                                variant="subtle"
                                color="red"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setDeleteTarget(node);
                                }}
                              >
                                <IconDelete />
                              </ActionIcon>
                            </Tooltip>
                          </Group>
                        </Table.Td>
                      </Table.Tr>
                    );
                  })}
                </Table.Tbody>
              </Table>
            </Table.ScrollContainer>
          </Paper>
        )}
      </Stack>

      {/* Node Form Modal */}
      <Modal
        opened={formOpen}
        onClose={() => {
          setFormOpen(false);
          setEditingNode(null);
          form.reset();
        }}
        title={editingNode ? t('nodes.editNode') : t('nodes.addNode')}
        size="lg"
      >
        <form onSubmit={handleSubmit}>
          <Stack gap="md">
            <TextInput
              label={t('nodes.form.name')}
              placeholder={t('nodes.form.namePlaceholder')}
              required
              {...form.getInputProps('name')}
            />

            <Textarea
              label={t('nodes.form.description')}
              placeholder={t('nodes.form.descriptionPlaceholder')}
              {...form.getInputProps('description')}
            />

            <TextInput
              label={t('nodes.form.controlApiUrl')}
              placeholder="https://node1.example.com:9090"
              description={t('nodes.form.controlApiUrlHint')}
              required
              {...form.getInputProps('control_api_url')}
            />

            <TextInput
              label={t('nodes.form.gatewayUrl')}
              placeholder="https://node1.example.com:9080"
              description={t('nodes.form.gatewayUrlHint')}
              {...form.getInputProps('gateway_url')}
            />

            <Box>
              <Switch
                label={t('nodes.form.enabled')}
                description={t('nodes.form.enabledHint')}
                {...form.getInputProps('enabled', { type: 'checkbox' })}
              />
              {form.values.enabled ? (
                <Text size="sm" c="dimmed" mt="xs">
                  {t('nodes.form.enableWarning')}
                </Text>
              ) : (
                <Text size="sm" c="orange" mt="xs">
                  {t('nodes.form.disableWarning')}
                </Text>
              )}
            </Box>

            <Group justify="flex-end" mt="md">
              <Button variant="default" onClick={() => setFormOpen(false)}>
                {t('form.btn.cancel')}
              </Button>
              <Button
                type="submit"
                loading={createMutation.isPending || updateMutation.isPending}
              >
                {editingNode ? t('form.btn.save') : t('form.btn.create')}
              </Button>
            </Group>
          </Stack>
        </form>
      </Modal>

      {/* Delete Confirmation Modal */}
      <Modal
        opened={!!deleteTarget}
        onClose={() => setDeleteTarget(null)}
        title={t('nodes.deleteTitle', { name: deleteTarget?.name })}
      >
        <Stack gap="md">
          <Text>{t('nodes.deleteConfirm')}</Text>
          <Group justify="flex-end">
            <Button variant="default" onClick={() => setDeleteTarget(null)}>
              {t('form.btn.cancel')}
            </Button>
            <Button
              color="red"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget.id)}
            >
              {t('nodes.actionDelete')}
            </Button>
          </Group>
        </Stack>
      </Modal>

      {/* Node Detail Drawer */}
      <NodeDrawer node={selectedNode} onClose={() => setSelectedNode(null)} />
    </Container>
  );
}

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
  ThemeIcon,
  Title,
  Tooltip,
} from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createFileRoute, useParams } from '@tanstack/react-router';
import dayjs from 'dayjs';
import relativeTime from 'dayjs/plugin/relativeTime';
import { useAtomValue } from 'jotai';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { deploymentOf, instanceApi, nodesFromDNS } from '@/apis/instances';
import {
  type CreateNodeRequest,
  nodeApi,
  type NodeWithStatus,
  type SavedNode,
} from '@/apis/nodes';
import { AdminApiBadge } from '@/components/AdminApiBadge';
import { ClusterSummaryLine } from '@/components/ClusterPanel';
import { ConfigSyncBadge } from '@/components/ConfigSyncBadge';
import { NodeStatusBadge } from '@/components/NodeStatusBadge';
import { nodeRefusal } from '@/config/node-refusal';
import { useClusterQuery } from '@/hooks/useClusterQuery';
import { usePermission } from '@/hooks/usePermission';
import { currentUserAtom } from '@/stores/auth';
import { describeError } from '@/utils/api-error';
import { disabledForText } from '@/utils/disabled-reminder';
import { nodeUrlError, sameAddress } from '@/utils/node-url';
import { trimStrings } from '@/utils/trim-strings';
import { useOverflowX } from '@/utils/useOverflowX';
import IconPlus from '~icons/material-symbols/add';
import IconDelete from '~icons/material-symbols/delete-forever-outline';
import IconEdit from '~icons/material-symbols/edit-outline';
import IconInfo from '~icons/material-symbols/info-outline';
import IconTest from '~icons/material-symbols/network-check';
import IconWarning from '~icons/material-symbols/warning-outline';

import { NodeDrawer } from './-NodeDrawer';

dayjs.extend(relativeTime);

/**
 * A column title with what its states mean, in the spec's words (v3.0 §3.3,
 * §3.5): "reachable" and "up" are easy to read as "serves traffic", and
 * "in sync" as a proof.
 */
const ColumnTitle = ({ title, help }: { title: string; help: string }) => {
  const { t } = useTranslation();
  return (
    <Group gap={4} wrap="nowrap">
      <span>{title}</span>
      <Tooltip label={help} multiline w={320} withArrow>
        <ThemeIcon
          role="img"
          aria-label={t('nodes.help.about', { column: title })}
          tabIndex={0}
          size="xs"
          variant="transparent"
          color="gray"
        >
          <IconInfo />
        </ThemeIcon>
      </Tooltip>
    </Group>
  );
};

// Whole days since a node was disabled, 0 when it carries no date.
export const Route = createFileRoute('/instances/$id/nodes/')({
  component: NodesPage,
});

function NodesPage() {
  const { t } = useTranslation();
  const { isSuperAdmin } = usePermission();
  const queryClient = useQueryClient();
  const [formOpen, setFormOpen] = useState(false);
  const [scrollRef, overflowing] = useOverflowX<HTMLDivElement>();
  const [editingNode, setEditingNode] = useState<NodeWithStatus | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<NodeWithStatus | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);

  // Get instance ID from route params
  const { id: instanceId } = useParams({ from: '/instances/$id/nodes/' });

  // Not read without an account: signing out renders this page once more
  // before the login page replaces it, and a read made then went out with no
  // token, whose 401 reloaded the tab.
  const signedIn = !!useAtomValue(currentUserAtom);

  // Fetch instance to check type
  const { data: instance } = useQuery({
    queryKey: ['instances', instanceId],
    queryFn: () => instanceApi.get(instanceId),
    enabled: signedIn && !!instanceId,
  });

  // Fetch nodes list
  const { data: nodes = [], isLoading, isLoadingError } = useQuery({
    queryKey: ['nodes', instanceId],
    queryFn: () => nodeApi.list(instanceId),
    enabled: signedIn && !!instanceId,
    // As often as the states are read.
    refetchInterval: 30_000,
  });

  // Found by DNS, they come and go by themselves, and are not edited here.
  const fromDNS = nodesFromDNS(instance);
  // A server of a standard cluster has an Admin API, a data plane has none.
  const hasAdminApis = instance?.type === 'standard' && !fromDNS;
  const { data: cluster } = useClusterQuery(fromDNS ? instanceId : '');
  // Never shown: the key of a server that has one is kept when none is typed,
  // as long as its address is: a key is one address's.
  const keepsKey = (adminApiUrl = '') =>
    !!editingNode?.admin_api_url && adminApiUrl.trim() === editingNode.admin_api_url;

  const form = useForm<CreateNodeRequest>({
    initialValues: {
      name: '',
      description: '',
      control_api_url: '',
      gateway_url: '',
      admin_api_url: '',
      admin_key: '',
      enabled: true,
    },
    transformValues: trimStrings,
    validate: {
      name: (value) => (value.trim() ? null : t('form.error.required')),
      control_api_url: (value) =>
        value.trim() ? nodeUrlError(t, value) : t('form.error.required'),
      gateway_url: (value) => nodeUrlError(t, value),
      // The dashboard goes on configuring the cluster through it when another
      // server is down. Required by the form only, not by the API.
      admin_api_url: (value) =>
        hasAdminApis && !value?.trim() ? t('form.error.required') : nodeUrlError(t, value),
      admin_key: (value, values) =>
        hasAdminApis && !keepsKey(values.admin_api_url) && !value?.trim()
          ? t('form.error.required')
          : null,
    },
  });

  // Saved either way: a node that does not answer is kept, but reporting it as
  // a plain success would hide it (as for an instance).
  const notifySaved = (saved: SavedNode, title: string) =>
    notifications.show(
      saved.connection_warning
        ? {
            title: t('instances.saveWarningTitle'),
            message: saved.connection_warning,
            color: 'yellow',
          }
        : { title, message: '', color: 'green' }
    );

  const createMutation = useMutation({
    mutationFn: (data: CreateNodeRequest) => nodeApi.create(instanceId, data),
    onSuccess: (saved) => {
      notifySaved(saved, t('nodes.createSuccess'));
      queryClient.invalidateQueries({ queryKey: ['nodes', instanceId] });
      // Its first node makes a single instance a cluster.
      queryClient.invalidateQueries({ queryKey: ['instances'] });
      setFormOpen(false);
      form.reset();
    },
    onError: (error) => {
      notifications.show({
        title: t('nodes.createFailed'),
        message: nodeRefusal(t, error, t('nodes.createFailed')),
        color: 'red',
      });
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ nodeId, data }: { nodeId: string; data: Partial<CreateNodeRequest> }) =>
      nodeApi.update(instanceId, nodeId, data),
    onSuccess: (saved) => {
      notifySaved(saved, t('nodes.updateSuccess'));
      queryClient.invalidateQueries({ queryKey: ['nodes', instanceId] });
      setFormOpen(false);
      setEditingNode(null);
      form.reset();
    },
    onError: (error) => {
      notifications.show({
        title: t('nodes.updateFailed'),
        message: nodeRefusal(t, error, t('nodes.updateFailed')),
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
        message: describeError(error, t('nodes.deleteFailed')),
        color: 'red',
      });
    },
  });

  const testMutation = useMutation({
    mutationFn: (nodeId: string) => nodeApi.test(instanceId, nodeId),
    // The test itself went through: what it found is in the answer.
    onSuccess: (result) => {
      notifications.show(
        result.reachable
          ? { title: t('nodes.testSuccess'), message: '', color: 'green' }
          : { title: t('nodes.testFailed'), message: result.error ?? '', color: 'red' }
      );
    },
    onError: (error) => {
      notifications.show({
        title: t('nodes.testFailed'),
        message: describeError(error, t('nodes.testFailed')),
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
        admin_api_url: node.admin_api_url ?? '',
        admin_key: '',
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

  // Every instance may carry nodes. On a standard one they are the servers of
  // a standard cluster, the registered server included.
  const isDecoupled = instance?.type === 'decoupled';

  // Field bindings, read outside the JSX: the names are form keys, not prose.
  const fieldProps = {
    name: form.getInputProps('name'),
    description: form.getInputProps('description'),
    controlApiUrl: form.getInputProps('control_api_url'),
    gatewayUrl: form.getInputProps('gateway_url'),
    adminApiUrl: form.getInputProps('admin_api_url'),
    adminKey: form.getInputProps('admin_key'),
    enabled: form.getInputProps('enabled', { type: 'checkbox' }),
  };

  return (
    <Container size="xl" py="md">
      <Stack gap="md">
        <Group justify="space-between">
          {/* Named: it may not be the instance the header has selected. */}
          <Title order={2} style={{ overflowWrap: 'anywhere' }}>
            {isDecoupled ? t('nodes.titleDecoupled') : t('nodes.title')}
            {instance && (
              <Text span inherit c="dimmed">
                {` · ${instance.name}`}
              </Text>
            )}
          </Title>
          {instance && !fromDNS && (
            <Button leftSection={<IconPlus />} onClick={() => handleOpenForm()}>
              {t('nodes.addNode')}
            </Button>
          )}
        </Group>

        {fromDNS && (
          <Alert color="blue">{t('nodes.dnsHelp', { name: instance?.node_dns ?? '' })}</Alert>
        )}
        {fromDNS && cluster && <ClusterSummaryLine cluster={cluster} />}
        {instance && !fromDNS && !isLoading && (
          <Alert color="blue">
            {isDecoupled
              ? t('nodes.decoupledHelp')
              : deploymentOf(instance) === 'standardCluster'
                ? t('nodes.standardHelp')
                : t('nodes.standaloneHelp')}
          </Alert>
        )}

        {/* Not read is not the same as none: none invites to add them again. */}
        {isLoadingError ? (
          <Alert color="red">{t('nodes.cluster.loadFailed')}</Alert>
        ) : nodes.length === 0 && !isLoading ? (
          <Paper p="xl" withBorder>
            <Stack align="center" gap="sm">
              <Text c="dimmed" size="lg">
                {fromDNS ? t('nodes.cluster.noNodes') : t('nodes.noNodes')}
              </Text>
              {isDecoupled && !fromDNS && (
                <Text c="dimmed" size="sm">
                  {t('nodes.noNodesBody')}
                </Text>
              )}
            </Stack>
          </Paper>
        ) : (
          <Paper withBorder>
            <Table.ScrollContainer
              ref={scrollRef}
              data-overflowing={overflowing}
              minWidth={800}
              type="native"
            >
              <Table>
                <Table.Thead>
                  <Table.Tr>
                    <Table.Th>{t('nodes.columnName')}</Table.Th>
                    <Table.Th>{t('nodes.columnControlApi')}</Table.Th>
                    {hasAdminApis && <Table.Th>{t('nodes.columnAdminApi')}</Table.Th>}
                    <Table.Th>
                      <ColumnTitle title={t('nodes.columnGateway')} help={t('nodes.help.gateway')} />
                    </Table.Th>
                    <Table.Th>
                      <ColumnTitle title={t('nodes.columnState')} help={t('nodes.help.state')} />
                    </Table.Th>
                    <Table.Th>
                      <ColumnTitle title={t('nodes.columnConfig')} help={t('nodes.help.config')} />
                    </Table.Th>
                    <Table.Th>{t('nodes.columnPlugins')}</Table.Th>
                    <Table.Th className="sticky-actions">{t('nodes.columnActions')}</Table.Th>
                  </Table.Tr>
                </Table.Thead>
                <Table.Tbody>
                  {nodes.map((node) => {
                    const isDisabled = !node.enabled;
                    const showReminder = node.status?.disabled_reminder;

                    return (
                      <Table.Tr
                        key={node.id}
                        style={{ cursor: 'pointer', opacity: isDisabled ? 0.6 : 1 }}
                        onClick={() => setSelectedId(node.id)}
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
                        {hasAdminApis && (
                          <Table.Td>
                            <Text size="sm" c="dimmed">
                              {node.admin_api_url}
                            </Text>
                            <AdminApiBadge
                              state={
                                node.admin_api_url
                                  ? node.status?.admin_api_state
                                  : 'not_configured'
                              }
                            />
                          </Table.Td>
                        )}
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
                                <IconWarning style={{ width: 14, height: 14 }} />
                                <Text size="xs" c="orange">
                                  {disabledForText(t, node.disabled_at)}
                                </Text>
                              </Group>
                            )}
                          </Stack>
                        </Table.Td>
                        <Table.Td>
                          {node.status?.config?.state ? (
                            <ConfigSyncBadge state={node.status.config.state} />
                          ) : (
                            <Text size="sm" c="dimmed">
                              —
                            </Text>
                          )}
                        </Table.Td>
                        <Table.Td>
                          {node.status?.plugins?.state === 'same' ? (
                            <Badge color="green">{t('nodes.plugins.same')}</Badge>
                          ) : node.status?.plugins.state === 'different' ? (
                            <Badge color="orange">{t('nodes.plugins.different')}</Badge>
                          ) : (
                            <Badge color="gray">{t('nodes.plugins.na')}</Badge>
                          )}
                        </Table.Td>
                        <Table.Td className="sticky-actions">
                          <Group gap="xs" wrap="nowrap">
                            <Tooltip label={t('nodes.actionTest')}>
                              <ActionIcon
                                aria-label={t('nodes.actionTest')}
                                variant="subtle"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  testMutation.mutate(node.id);
                                }}
                                loading={
                                  testMutation.isPending && testMutation.variables === node.id
                                }
                              >
                                <IconTest />
                              </ActionIcon>
                            </Tooltip>
                            {!fromDNS && (
                              <>
                                <Tooltip label={t('nodes.actionEdit')}>
                                  <ActionIcon
                                    aria-label={t('nodes.actionEdit')}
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
                                    aria-label={t('nodes.actionDelete')}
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
                              </>
                            )}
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
        title={
          editingNode ? t('nodes.editNode') : t('nodes.addNodeTo', { name: instance?.name ?? '' })
        }
        size="lg"
      >
        <form onSubmit={handleSubmit}>
          <Stack gap="md">
            <TextInput
              label={t('nodes.form.name')}
              placeholder={t('nodes.form.namePlaceholder')}
              required
              {...fieldProps.name}
            />

            <Textarea
              label={t('nodes.form.description')}
              placeholder={t('nodes.form.descriptionPlaceholder')}
              {...fieldProps.description}
            />

            {hasAdminApis && (
              <>
                <TextInput
                  label={t('nodes.form.adminApiUrl')}
                  /* eslint-disable-next-line i18next/no-literal-string -- an example address, not prose */
                  placeholder="http://node1.example.com:9180"
                  description={t('nodes.form.adminApiUrlHint')}
                  required
                  {...fieldProps.adminApiUrl}
                />
                <TextInput
                  label={t('instances.fieldAdminKey')}
                  placeholder={t('instances.fieldAdminKeyPlaceholder')}
                  description={
                    keepsKey(form.values.admin_api_url)
                      ? t('instances.fieldAdminKeyHintEdit')
                      : t('nodes.form.adminKeyHint')
                  }
                  required={!keepsKey(form.values.admin_api_url)}
                  type="password"
                  // Not the dashboard's own password, which the browser would
                  // fill in otherwise (as on the instance form).
                  autoComplete="new-password"
                  {...fieldProps.adminKey}
                />
              </>
            )}

            <TextInput
              label={t('nodes.form.controlApiUrl')}
              /* eslint-disable-next-line i18next/no-literal-string -- an example address, not prose */
              placeholder="http://node1.example.com:9090"
              description={t('nodes.form.controlApiUrlHint')}
              required
              {...fieldProps.controlApiUrl}
            />

            <TextInput
              label={t('nodes.form.gatewayUrl')}
              /* eslint-disable-next-line i18next/no-literal-string -- an example address, not prose */
              placeholder="http://node1.example.com:9080"
              description={t('nodes.form.gatewayUrlHint')}
              {...fieldProps.gatewayUrl}
            />

            <Box>
              <Switch
                label={t('nodes.form.enabled')}
                description={t('nodes.form.enabledHint')}
                {...fieldProps.enabled}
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
          {hasAdminApis && sameAddress(deleteTarget?.admin_api_url, instance?.admin_api_url) && (
            <Alert color="orange">{t('nodes.deleteClusterAdminApi')}</Alert>
          )}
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
      <NodeDrawer
        node={nodes.find((node) => node.id === selectedId) ?? null}
        onClose={() => setSelectedId(null)}
      />
    </Container>
  );
}

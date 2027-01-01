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
  List,
  Loader,
  Modal,
  Paper,
  Stack,
  Switch,
  Table,
  Text,
  ThemeIcon,
  Title,
  Tooltip,
} from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useQuery } from '@tanstack/react-query';
import { createFileRoute } from '@tanstack/react-router';
import { useAtom, useAtomValue } from 'jotai';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import {
  deploymentOf,
  type Instance,
  instanceApi,
  type InstanceDependencies,
  nodesFromDNS,
} from '@/apis/instances';
import { instanceGroupingQueryOptions, instancesQueryOptions } from '@/apis/queries';
import { AddressText } from '@/components/AddressText';
import { RouteActionIconBtn } from '@/components/Btn';
import { ConnectivityBadge } from '@/components/ConnectivityBadge';
import { deploymentLabel } from '@/config/deployment-label';
import { useInstancesHealth } from '@/hooks/useInstancesHealth';
import { usePermission } from '@/hooks/usePermission';
import { currentUserAtom } from '@/stores/auth';
import { currentInstanceIdAtom } from '@/stores/instance';
import { describeError } from '@/utils/api-error';
import { useOverflowX } from '@/utils/useOverflowX';
import IconPlus from '~icons/material-symbols/add';
import IconCheck from '~icons/material-symbols/check-circle-outline';
import IconDelete from '~icons/material-symbols/delete-forever-outline';
import IconServer from '~icons/material-symbols/dns-outline';
import IconEdit from '~icons/material-symbols/edit-outline';
import IconChevronDown from '~icons/material-symbols/keyboard-arrow-down';
import IconLan from '~icons/material-symbols/lan-outline';
import IconRefresh from '~icons/material-symbols/refresh';
import IconPlugConnected from '~icons/material-symbols/wifi-tethering';

import { ClusterServerRows } from './-ClusterServerRows';
import { InstanceFormModal } from './-InstanceFormModal';

/** How often the list is read again: as often as the states it shows are. */
const REFRESH_MS = 30_000;

/** Resources that live on the gateway and survive the instance's deletion. */
const GATEWAY_RESOURCES = [
  'routes',
  'services',
  'upstreams',
  'consumers',
  'stream_routes',
] as const;

/** Dashboard-owned records that the deletion discards. */
const DASHBOARD_RECORDS = ['nodes', 'user_assignments', 'ownership_records'] as const;

/**
 * The countable fields of InstanceDependencies — everything but `reachable` and
 * `error`. `-?` strips optionality, which would otherwise leak `undefined` into
 * the union and make it unusable as an index.
 */
type CountableDependency = {
  [K in keyof InstanceDependencies]-?: InstanceDependencies[K] extends number ? K : never;
}[keyof InstanceDependencies];

/**
 * Label for every countable dependency. `satisfies Record<CountableDependency,
 * ...>` makes this fail to compile the moment the backend adds a count —
 * landing the developer right here, next to the two display groups they also
 * need to add it to. Silently omitting a count would understate the blast
 * radius, which is the failure this dialog exists to prevent. `as const` keeps
 * the literal key types so they still typecheck against t().
 */
const DEPENDENCY_LABELS = {
  routes: 'instances.resourceRoutes',
  services: 'instances.resourceServices',
  upstreams: 'instances.resourceUpstreams',
  consumers: 'instances.resourceConsumers',
  stream_routes: 'instances.resourceStreamRoutes',
  nodes: 'instances.resourceNodes',
  user_assignments: 'instances.resourceUserAssignments',
  ownership_records: 'instances.resourceOwnershipRecords',
} as const satisfies Record<CountableDependency, string>;

type ImpactLabel = (typeof DEPENDENCY_LABELS)[CountableDependency];

type ImpactCount = { label: ImpactLabel; count: number };

/**
 * Spells out what the deletion discards and what it leaves behind on the
 * gateway. Replaces a bare confirm() that deleted the instance record and
 * reported success while silently orphaning its ownership and role-assignment
 * keys.
 */
const DeleteImpact = ({ dependencies }: { dependencies: InstanceDependencies }) => {
  const { t } = useTranslation();

  const countsFor = (group: readonly CountableDependency[]): ImpactCount[] =>
    group
      .map((key) => ({ label: DEPENDENCY_LABELS[key], count: dependencies[key] }))
      .filter((entry) => entry.count > 0);

  const attached = countsFor(GATEWAY_RESOURCES);
  const records = countsFor(DASHBOARD_RECORDS);

  const renderCounts = (entries: ImpactCount[]) => (
    <List size="sm" spacing={4} withPadding>
      {entries.map((entry) => (
        <List.Item key={entry.label}>
          {/* eslint-disable-next-line local/readable-key -- spelled in the entries built above */}
          {entry.count} {t(entry.label)}
        </List.Item>
      ))}
    </List>
  );

  if (dependencies.reachable && attached.length === 0 && records.length === 0) {
    return <Text size="sm">{t('instances.deleteEmpty')}</Text>;
  }

  return (
    <Stack gap="sm">
      {!dependencies.reachable && (
        <Alert color="orange" variant="light">
          <Text size="sm">{t('instances.deleteUnreachable')}</Text>
          {/* The probe's reason distinguishes a dead gateway from a rejected
              admin key — deleting is the right call for one and not the other. */}
          {dependencies.error && (
            <Text size="xs" mt={4}>
              {t('instances.deleteUnreachableReason', { reason: dependencies.error })}
            </Text>
          )}
        </Alert>
      )}
      {attached.length > 0 && (
        <Box>
          <Text size="sm">{t('instances.deleteAttachedIntro')}</Text>
          {renderCounts(attached)}
        </Box>
      )}
      {records.length > 0 && (
        <Box>
          <Text size="sm">{t('instances.deleteOrphanIntro')}</Text>
          {renderCounts(records)}
        </Box>
      )}
    </Stack>
  );
};

/** A delete awaiting confirmation. `dependencies` is null while still loading. */
type PendingDelete = {
  instance: Instance;
  dependencies: InstanceDependencies | null;
};

const InstancesPage = () => {
  const { t } = useTranslation();
  const { isSuperAdmin } = usePermission();
  const currentUser = useAtomValue(currentUserAtom);
  // The same query the header and InstanceGuard read: one request, one answer,
  // one place a fix lands (#165). The list still reaches `instancesAtom` -
  // the header writes it from this very cache entry - so the pages that read
  // the atom are unaffected.
  const {
    data: instances = [],
    isFetching: loading,
    error: loadError,
    refetch: reloadInstances,
  } = useQuery({
    ...instancesQueryOptions(currentUser?.id),
    // Not read without an account: signing out renders this page once more
    // before the login page replaces it, and a read made then went out with
    // no token, whose 401 reloaded the tab.
    enabled: !!currentUser,
    refetchInterval: REFRESH_MS,
  });
  // For the form, which proposes the groups: read with the page, so that they
  // are there when it opens, and again with the instances, which may be in a
  // group added since.
  const {
    data: grouping,
    isError: groupingFailed,
    refetch: reloadGrouping,
  } = useQuery({
    ...instanceGroupingQueryOptions(currentUser?.id),
    refetchInterval: REFRESH_MS,
  });
  const [currentInstanceId, setCurrentInstanceId] = useAtom(currentInstanceIdAtom);
  const [scrollRef, overflowing] = useOverflowX<HTMLDivElement>();
  // A new key each time the form is opened: its state is what it opened with.
  const [form, setForm] = useState<{
    key: number;
    opened: boolean;
    editing?: Instance;
  }>({ key: 0, opened: false });
  const [testingId, setTestingId] = useState<string | null>(null);
  // The standard clusters whose servers are shown: none until one is opened.
  const [openClusters, setOpenClusters] = useState<ReadonlySet<string>>(new Set());
  const [pendingDelete, setPendingDelete] = useState<PendingDelete | null>(null);
  const [deleting, setDeleting] = useState(false);
  // Generation counter for dependency probes; see openDeleteModal.
  const deleteRequestRef = useRef(0);

  /**
   * Connectivity is a live property of the gateway, not of the stored record, so
   * it is read separately and never inferred from `is_active`. It is the health
   * the header polls, through the same query: this page used to poll it a second
   * time on a timer of its own, which neither waited for a slow answer nor kept
   * the last one, so a failed read closed every cluster left open.
   */
  const {
    data: health = {},
    isPending: healthPending,
    isError: healthError,
    refetch: reloadHealth,
  } = useInstancesHealth();

  if (!isSuperAdmin) {
    return (
      <Container size="xl">
        <Paper p="xl" withBorder ta="center">
          <Title order={2} mt="md">{t('instances.accessDeniedTitle')}</Title>
          <Text c="dimmed" mt="sm">
            {t('instances.accessDeniedBody')}
          </Text>
        </Paper>
      </Container>
    );
  }

  const toggleCluster = (id: string) =>
    setOpenClusters((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  const openForm = (what: { editing?: Instance } = {}) =>
    setForm(({ key }) => ({ ...what, key: key + 1, opened: true }));

  /**
   * Opens the delete confirmation and loads what the deletion would orphan. The
   * instance is not touched until the operator confirms.
   */
  const openDeleteModal = async (instance: Instance) => {
    // The probe walks five Admin API endpoints at up to 5s each, so it can
    // outlive the operator's patience. Tag the request and drop its result if
    // they closed the dialog or moved to another instance meanwhile — otherwise
    // the modal reopens itself minutes later with the confirm button armed.
    const requestId = deleteRequestRef.current + 1;
    deleteRequestRef.current = requestId;

    setPendingDelete({ instance, dependencies: null });
    try {
      const dependencies = await instanceApi.dependencies(instance.id);
      if (deleteRequestRef.current !== requestId) return;
      setPendingDelete({ instance, dependencies });
    } catch (error) {
      if (deleteRequestRef.current !== requestId) return;
      setPendingDelete(null);
      notifications.show({
        title: t('instances.errorTitle'),
        message: describeError(error, t('instances.dependencyCheckFailed')),
        color: 'red',
      });
    }
  };

  const confirmDelete = async () => {
    // Guarded here and not only by the button's disabled state: forcing a delete
    // before the blast radius has been shown is the one thing this dialog exists
    // to prevent, and a second trigger (Enter, a form submit) must not bypass it.
    if (!pendingDelete?.dependencies) return;
    const { id } = pendingDelete.instance;

    setDeleting(true);
    try {
      await instanceApi.delete(id, true);
      notifications.show({
        title: t('instances.successTitle'),
        message: t('instances.deleted'),
        color: 'green',
      });
      if (currentInstanceId === id) {
        setCurrentInstanceId('');
      }
      setPendingDelete(null);
      reloadInstances();
      reloadHealth();
    } catch (error) {
      notifications.show({
        title: t('instances.errorTitle'),
        message: describeError(error, t('instances.deleteFailed')),
        color: 'red',
      });
    } finally {
      setDeleting(false);
    }
  };

  const handleTestConnection = async (id: string) => {
    setTestingId(id);
    try {
      await instanceApi.testConnection(id);
      notifications.show({
        title: t('instances.testSuccessTitle'),
        message: t('instances.testSuccess'),
        color: 'green',
        icon: <IconCheck width="18" height="18" />,
      });
    } catch {
      notifications.show({
        title: t('instances.testFailedTitle'),
        message: t('instances.testFailed'),
        color: 'red',
      });
    } finally {
      setTestingId(null);
      // Keep the Connectivity column consistent with what the test just reported.
      reloadHealth();
    }
  };

  // Not async: both statements are synchronous, and the promise an async
  // arrow returns here is one no caller awaits.
  const handleSetActive = (instance: Instance) => {
    setCurrentInstanceId(instance.id);
    notifications.show({
      title: t('instances.selectedTitle'),
      message: t('instances.selected', { name: instance.name }),
      color: 'blue',
    });
  };

  return (
    <Container fluid className="animate-fade-in-up">
      <Box className="PageTitle-root" mb="xl">
        <Group justify="space-between">
          <Box>
            <Title order={1}>{t('sources.instances')}</Title>
            <Text c="dimmed" mt={4}>
              {t('instances.subtitle')}
            </Text>
          </Box>
          {instances.length > 0 && (
            <Button
              leftSection={<IconPlus width="18" height="18" />}
              onClick={() => openForm()}
              className="animate-pulse-hover"
            >
              {t('instances.addInstance')}
            </Button>
          )}
        </Group>
      </Box>

      <Box>
        {/* Scrolled rather than clipped, as on the routes list. Not in a card:
            each instance is one (instance-cards, in global.css). */}
        <Table.ScrollContainer ref={scrollRef} data-overflowing={overflowing} minWidth={0} type="native">
        <Table className="instance-cards" horizontalSpacing="lg" verticalSpacing="md">
          <Table.Thead>
            <Table.Tr>
              <Table.Th>{t('instances.columnName')}</Table.Th>
              <Table.Th style={{ whiteSpace: 'normal' }}>{t('instances.columnInstanceType')}</Table.Th>
              <Table.Th>{t('instances.columnAdminUrl')}</Table.Th>
              <Table.Th>
                <Tooltip label={t('instances.enabledHint')}>
                  <span>{t('instances.columnEnabled')}</span>
                </Tooltip>
              </Table.Th>
              <Table.Th>
                <Tooltip label={t('instances.connectivityHint')}>
                  <span>{t('instances.columnConnectivity')}</span>
                </Tooltip>
              </Table.Th>
              {/* On two lines when room runs short: the column holds a switch,
                  and its title on one line took more room than any cell. */}
              <Table.Th style={{ whiteSpace: 'normal' }}>{t('instances.columnActiveManager')}</Table.Th>
              <Table.Th className="sticky-actions" style={{ textAlign: 'right' }}>{t('table.actions')}</Table.Th>
            </Table.Tr>
          </Table.Thead>
            {instances.map((instance, index) => {
              const isActive = currentInstanceId === instance.id;
              const deployment = deploymentOf(instance);
              // Its servers follow it once it is opened, in one frame with it.
              const framed = deployment === 'standardCluster';
              const servers = health[instance.id]?.nodes ?? [];
              const open = framed && servers.length > 0 && openClusters.has(instance.id);

              return (
                <Table.Tbody
                  key={instance.id}
                  className={`instance-card${framed ? ' cluster-frame' : ''}`}
                >
                <Table.Tr
                  className={`stagger-${(index % 5) + 1}`}
                  data-active={isActive || undefined}
                >
                  <Table.Td>
                    <Group gap="sm" wrap="nowrap">
                      {framed && (
                        <Tooltip label={t('instances.nodesOf', { name: instance.name })}>
                          <ActionIcon
                            variant="subtle"
                            color="gray"
                            size="sm"
                            aria-label={t('instances.nodesOf', { name: instance.name })}
                            aria-expanded={open}
                            onClick={() => toggleCluster(instance.id)}
                            // Its place is kept while there is nothing to open,
                            // so that the row does not move once there is.
                            style={{ visibility: servers.length > 0 ? undefined : 'hidden' }}
                          >
                            <IconChevronDown
                              width="18"
                              height="18"
                              style={{
                                transition: 'transform 150ms ease',
                                transform: open ? 'rotate(180deg)' : 'none',
                              }}
                            />
                          </ActionIcon>
                        </Tooltip>
                      )}
                      <ThemeIcon 
                        variant={isActive ? 'filled' : 'light'} 
                        color={isActive ? 'apisix-red' : 'gray'}
                        size="lg"
                        radius="md"
                      >
                        <IconServer width="18" height="18" />
                      </ThemeIcon>
                      <Box>
                        <Group gap="xs" wrap="nowrap">
                          <Text fw={600} size="sm" c={isActive ? 'apisix-red' : undefined}>
                            {instance.name}
                          </Text>
                        </Group>
                        <Text size="xs" c="dimmed" title={instance.description || undefined} style={{ maxWidth: '130px', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          {instance.description || t('instances.noDescription')}
                        </Text>
                      </Box>
                    </Group>
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm">{deploymentLabel(t, instance)}</Text>
                  </Table.Td>
                  <Table.Td>
                    <AddressText address={instance.admin_api_url} />
                  </Table.Td>
                  <Table.Td>
                    <Badge
                      color={instance.is_active ? 'green' : 'gray'}
                      variant={instance.is_active ? 'light' : 'outline'}
                    >
                      {instance.is_active ? t('instances.enabled') : t('instances.disabled')}
                    </Badge>
                  </Table.Td>
                  <Table.Td>
                    <ConnectivityBadge
                      health={health[instance.id]}
                      loaded={!healthPending}
                      failed={healthError}
                    />
                  </Table.Td>
                  <Table.Td>
                    {/* Picks the current instance for the resource pages. A
                        disabled instance cannot be managed, so its switch is
                        greyed out and the reason is explained (#…). */}
                    <Tooltip
                      label={instance.is_active
                        ? t('instances.activeManagerHint')
                        : t('instances.disabledCannotManage')}
                    >
                      <span>
                        <Switch
                          checked={isActive}
                          onChange={() => handleSetActive(instance)}
                          disabled={!instance.is_active}
                          color={instance.is_active ? 'apisix-red' : 'gray'}
                          size="md"
                          // One per row, with no label of its own: named for the
                          // instance it makes the one managed.
                          aria-label={t('instances.activeManagerFor', { name: instance.name })}
                        />
                      </span>
                    </Tooltip>
                  </Table.Td>
                  <Table.Td className="sticky-actions" style={{ textAlign: 'right' }}>
                    <Group gap="xs" justify="flex-end" wrap="nowrap">
                      {/* A gateway on its own has no nodes: a first one would
                          make it a cluster without a word (clusters spec §3.3). */}
                      {deployment !== 'standard' && (
                        <Tooltip label={t('nodes.instance.manageNodes')}>
                          <RouteActionIconBtn
                            variant="light"
                            color="grape"
                            aria-label={t('nodes.instance.manageNodes')}
                            to="/instances/$id/nodes"
                            params={{ id: instance.id }}
                          >
                            <IconLan width="18" height="18" />
                          </RouteActionIconBtn>
                        </Tooltip>
                      )}
                      <Tooltip label={t('instances.actionTest')}>
                        <ActionIcon
                          variant="light"
                          color="blue"
                          aria-label={t('instances.actionTest')}
                          onClick={() => handleTestConnection(instance.id)}
                          loading={testingId === instance.id}
                        >
                          <IconPlugConnected width="18" height="18" />
                        </ActionIcon>
                      </Tooltip>
                      <Tooltip label={t('instances.actionEdit')}>
                        <ActionIcon variant="light" color="yellow" aria-label={t('instances.actionEdit')} onClick={() => openForm({ editing: instance })}>
                          <IconEdit width="18" height="18" />
                        </ActionIcon>
                      </Tooltip>
                      <Tooltip label={t('instances.actionDelete')}>
                        <ActionIcon variant="light" color="red" aria-label={t('instances.actionDelete')} onClick={() => openDeleteModal(instance)}>
                          <IconDelete width="18" height="18" />
                        </ActionIcon>
                      </Tooltip>
                    </Group>
                  </Table.Td>
                </Table.Tr>
                {open && (
                  <ClusterServerRows nodes={servers} fromDNS={nodesFromDNS(instance)} />
                )}
                </Table.Tbody>
              );
            })}
            
            {/* The failure stays on screen while it is being retried - the
                button's spinner is the only sign the click did anything, and
                blanking the row would take it away. */}
            {instances.length === 0 && (loadError || !loading) && (
              <Table.Tbody className="instance-card">
              <Table.Tr>
                <Table.Td colSpan={7}>
                  {loadError ? (
                    // Not the same as having none. "Get started by connecting
                    // to your first APISIX instance", said to someone who has
                    // five and a backend that is down, costs them the time it
                    // takes to find out the advice was wrong - and this page is
                    // where InstanceGuard sends them to act on it (#165).
                    <Box className="EmptyState-root" ta="center">
                      <IconServer width="48" height="48" color="var(--text-tertiary)" />
                      <Text fw={600} size="lg" mt="md" c="var(--text-primary)">
                        {t('instances.unreadableTitle')}
                      </Text>
                      <Text c="dimmed" size="sm" mt="xs">
                        {t('instances.unreadableBody')}
                      </Text>
                      {describeError(loadError, '') && (
                        <Text c="dimmed" size="xs" mt="xs">
                          {describeError(loadError, '')}
                        </Text>
                      )}
                      <Box mt="lg" />
                      <Button
                        variant="light"
                        leftSection={<IconRefresh width="16" height="16" />}
                        onClick={() => { reloadInstances(); reloadHealth(); }}
                        loading={loading}
                      >
                        {t('instances.unreadableCta')}
                      </Button>
                    </Box>
                  ) : (
                    <Box className="EmptyState-root" ta="center">
                      <IconServer width="48" height="48" color="var(--text-tertiary)" />
                      <Text fw={600} size="lg" mt="md" c="var(--text-primary)">
                        {t('instances.emptyTitle')}
                      </Text>
                      <Text c="dimmed" size="sm" mt="xs" mb="lg">
                        {t('instances.emptyBody')}
                      </Text>
                      <Button
                        leftSection={<IconPlus width="16" height="16" />}
                        onClick={() => openForm()}
                      >
                        {t('instances.addInstance')}
                      </Button>
                    </Box>
                  )}
                </Table.Td>
              </Table.Tr>
              </Table.Tbody>
            )}
        </Table>
        </Table.ScrollContainer>
      </Box>

      <InstanceFormModal
        key={form.key}
        opened={form.opened}
        onClose={() => setForm((f) => ({ ...f, opened: false }))}
        onSaved={() => { reloadInstances(); reloadHealth(); }}
        editing={form.editing}
        grouping={grouping}
        groupingFailed={groupingFailed}
        onGroupGone={reloadGrouping}
      />

      <Modal
        opened={pendingDelete !== null}
        onClose={() => setPendingDelete(null)}
        title={t('instances.deleteTitle', { name: pendingDelete?.instance.name ?? '' })}
        size="md"
      >
        <Stack gap="md">
          {pendingDelete?.dependencies ? (
            <DeleteImpact dependencies={pendingDelete.dependencies} />
          ) : (
            <Group gap="sm">
              <Loader size="sm" />
              <Text size="sm" c="dimmed">
                {t('instances.checking')}
              </Text>
            </Group>
          )}
          <Group justify="flex-end">
            <Button variant="subtle" color="gray" onClick={() => setPendingDelete(null)}>
              {t('form.btn.cancel')}
            </Button>
            <Button
              color="red"
              loading={deleting}
              disabled={!pendingDelete?.dependencies}
              onClick={confirmDelete}
            >
              {t('instances.deleteConfirm')}
            </Button>
          </Group>
        </Stack>
      </Modal>
    </Container>
  );
};

export const Route = createFileRoute('/instances/')({
  component: InstancesPage,
});

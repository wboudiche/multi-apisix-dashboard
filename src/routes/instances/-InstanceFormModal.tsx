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
  Alert,
  Box,
  Button,
  Group,
  Modal,
  Paper,
  ScrollArea,
  Select,
  Stack,
  Switch,
  Text,
  Textarea,
  TextInput,
} from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import {
  CITY_MAX,
  getGroupingRefusal,
  groupIdOf,
  type GroupingMode,
  groupsOf,
  type InstanceGrouping,
} from '@/apis/instance-grouping';
import {
  type CreateInstanceRequest,
  type Deployment,
  deploymentFields,
  deploymentOf,
  getInstanceConflict,
  type Instance,
  INSTANCE_CONFLICT,
  instanceApi,
  type InstancePlace,
  type NodeDns,
  nodesFromDNS,
  type UpdateInstanceRequest,
} from '@/apis/instances';
import { getNodeConflict, NODE_CONFLICT, nodeApi } from '@/apis/nodes';
import { RouteAnchor } from '@/components/Btn';
import { nodeRefusal } from '@/config/node-refusal';
import { describeError } from '@/utils/api-error';
import { NODE_DNS_EXAMPLES, nodeDnsError } from '@/utils/node-dns';
import { nodeUrlError } from '@/utils/node-url';
import { trimStrings } from '@/utils/trim-strings';
import IconInfo from '~icons/material-symbols/info-outline';
import IconWarning from '~icons/material-symbols/warning-outline';

import { NodeDnsFields } from './-NodeDnsFields';

/** What the gateway address is for, in each deployment. */
const GATEWAY_URL_HINTS = {
  standard: 'instances.gatewayUrlHint.standard',
  standardCluster: 'instances.gatewayUrlHint.standardCluster',
  decoupled: 'instances.gatewayUrlHint.decoupled',
} as const satisfies Record<Deployment, string>;

/**
 * What the Control API address is for, in each deployment that asks it. A new
 * standard cluster with its servers entered by hand takes its first server's;
 * a decoupled cluster is its control plane, which serves no traffic, so its
 * Control API is never read and not asked (spec v3.1 §3.3).
 */
const CONTROL_URL_HINTS = {
  standard: 'instances.controlUrlHint.standard',
  standardCluster: 'instances.controlUrlHint.standardCluster',
} as const satisfies Record<Exclude<Deployment, 'decoupled'>, string>;

/** A server of a standard cluster, as it is entered. */
type Server = {
  name: string;
  control_api_url: string;
  admin_api_url: string;
  admin_key: string;
  gateway_url: string;
};

/** What the operator was warned about, and went on with. */
type Confirmed = { force: boolean; dropNodes: boolean };

type Props = {
  opened: boolean;
  onClose: () => void;
  /** Something was saved: the list is to be read again. */
  onSaved: () => void;
  /** The instance to edit; none to add one. */
  editing?: Instance;
  /** What the instances are grouped by; none while it is not read. */
  grouping?: InstanceGrouping;
  /** It could not be read. */
  groupingFailed?: boolean;
  /** The group chosen is no more: the grouping is to be read again. */
  onGroupGone?: () => void;
};

/**
 * Adds an instance, a standard cluster with its first server among them, or
 * edits one. The servers of a cluster that exists are added on its nodes
 * page. Its state is what it was opened with: the caller gives it a new key
 * each time it opens it.
 */
export const InstanceFormModal = ({
  opened,
  onClose,
  onSaved,
  editing,
  grouping,
  groupingFailed,
  onGroupGone,
}: Props) => {
  const { t } = useTranslation();
  const [deployment, setDeployment] = useState<Deployment>(
    (editing && deploymentOf(editing)) ?? 'standard'
  );
  // A cluster created here whose first server was not: what is left to do is
  // to add the server, not to create the cluster again.
  const [created, setCreated] = useState<Instance | null>(null);
  const [formData, setFormData] = useState<CreateInstanceRequest>({
    name: editing?.name ?? '',
    description: editing?.description ?? '',
    admin_api_url: editing?.admin_api_url ?? '',
    admin_key: '', // Don't show existing key for security
    gateway_url: editing?.gateway_url ?? '',
    control_api_url: editing?.control_api_url ?? '',
    is_active: editing?.is_active ?? true,
  });
  // Null until one is picked: the grouping may be read after the form opens.
  // With its mode, which may change while the form is open: a department is no
  // region.
  const [picked, setPicked] = useState<{ mode: GroupingMode; id: string } | null>(null);
  const [groupError, setGroupError] = useState<string | null>(null);
  // Null until it is typed.
  const [typedCity, setTypedCity] = useState<string | null>(null);
  const [server, setServer] = useState<Server>({
    name: '',
    control_api_url: '',
    admin_api_url: '',
    admin_key: '',
    gateway_url: '',
  });
  const [byDNS, setByDNS] = useState(nodesFromDNS(editing));
  const [nodeDns, setNodeDns] = useState<NodeDns>({
    node_dns: editing?.node_dns ?? '',
    node_dns_scheme: editing?.node_dns_scheme ?? 'http',
    node_dns_gateway_port: editing?.node_dns_gateway_port ?? 0,
  });
  const [dnsError, setDnsError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [nameError, setNameError] = useState<string | null>(null);
  const [adminUrlError, setAdminUrlError] = useState<string | null>(null);
  const [adminKeyError, setAdminKeyError] = useState<string | null>(null);
  const [serverErrors, setServerErrors] = useState<Partial<Record<keyof Server, string>>>({});
  // Why the server was refused, when no field of it is to blame.
  const [serverRefusal, setServerRefusal] = useState<string | null>(null);
  // The instance already using the submitted Admin API URL, awaiting confirmation.
  const [urlConflict, setUrlConflict] = useState<({ name: string } & Confirmed) | null>(null);
  // The nodes of a cluster that is to have them no more, awaiting confirmation.
  const [droppingNodes, setDroppingNodes] = useState<Confirmed | null>(null);

  // The cluster the server goes to: the one created here, once it is.
  const inCluster = !editing && deployment === 'standardCluster';
  const cluster = created;
  const joining = cluster !== null;
  const hasNodes = deployment !== 'standard' && !joining;
  const findsNodes = hasNodes && byDNS;
  const founding = inCluster && !joining && !findsNodes;
  // A cluster of servers entered by hand has no key of its own: each server
  // has one, entered with it, and the cluster's Admin API is one server's.
  const keysOnNodes = !!editing && deployment === 'standardCluster' && !byDNS;

  const byRegion = grouping?.mode === 'region';
  const groups = grouping ? groupsOf(grouping, grouping.mode) : [];
  const pickedGroup = picked && picked.mode === grouping?.mode ? picked.id : undefined;
  // A new instance is proposed the default one. One that exists shows what it
  // has: with none, it is not given one without a word.
  const wantedGroup =
    pickedGroup ??
    (editing && grouping
      ? groupIdOf(editing, grouping.mode)
      : groups.find((group) => group.default)?.id);
  // Shown as none when it is not in the list: deleted since, or added by
  // someone else and not read yet.
  const groupId = groups.find((group) => group.id === wantedGroup)?.id ?? '';

  /**
   * What is asked is sent, and nothing else: the other mode's is kept as it is.
   * On an edit, only what was changed: sent back as it is shown, a group that is
   * not in the list would be taken from the instance without a word.
   */
  const place = (): InstancePlace => {
    // One picked is sent as it is, even deleted since: the backend says so.
    const group = pickedGroup ?? (editing ? undefined : groupId);
    const city = typedCity?.trim();
    // Changed and changed back is not changed.
    const sameGroup = editing && grouping && group === groupIdOf(editing, grouping.mode);
    const sameCity = editing && city === (editing.city ?? '');
    return {
      ...(groups.length > 0 &&
        group !== undefined &&
        !sameGroup &&
        (byRegion ? { region_id: group } : { department_id: group })),
      ...(byRegion && city !== undefined && !sameCity && { city }),
    };
  };

  const editServer = (change: Partial<Server>) => {
    setServer((s) => ({ ...s, ...change }));
    setServerErrors((e) => ({
      ...e,
      ...Object.fromEntries(Object.keys(change).map((field) => [field, undefined])),
    }));
    setServerRefusal(null);
  };

  const required = (value: string | undefined) =>
    value?.trim() ? null : t('form.error.required');

  /** What every deployment asks. An emptied name would be ignored, not saved. */
  const ownFieldsAreValid = (): boolean => {
    const errors = [
      required(formData.name),
      // Left empty on an edit, the key held is kept.
      editing ? null : required(formData.admin_key),
      // A server's too, on the form that makes a cluster: held to the same.
      required(formData.admin_api_url) ??
        (founding ? nodeUrlError(t, formData.admin_api_url) : null),
    ];
    setNameError(errors[0]);
    setAdminKeyError(errors[1]);
    setAdminUrlError(errors[2]);
    return errors.every((error) => !error);
  };

  const serverIsValid = (): boolean => {
    const errors = {
      name: required(server.name) ?? undefined,
      control_api_url:
        required(server.control_api_url) ?? nodeUrlError(t, server.control_api_url) ?? undefined,
      // Held in the instance until the cluster is created.
      admin_api_url: joining
        ? (required(server.admin_api_url) ?? nodeUrlError(t, server.admin_api_url) ?? undefined)
        : undefined,
      admin_key: joining ? (required(server.admin_key) ?? undefined) : undefined,
      gateway_url: nodeUrlError(t, server.gateway_url) ?? undefined,
    };
    setServerErrors(errors);
    return Object.values(errors).every((error) => !error);
  };

  const dnsExample =
    deployment === 'decoupled' ? NODE_DNS_EXAMPLES.decoupled : NODE_DNS_EXAMPLES.standardCluster;

  const dnsIsValid = (): boolean => {
    const error = nodeDnsError(t, nodeDns.node_dns, dnsExample);
    setDnsError(error);
    return !error;
  };

  /** Checks everything that is asked, so that all that is missing shows at once. */
  const formIsValid = (): boolean => {
    if (joining) return serverIsValid();
    const checks = [ownFieldsAreValid()];
    if (founding) checks.push(serverIsValid());
    if (findsNodes) checks.push(dnsIsValid());
    return checks.every(Boolean);
  };

  /** Saved, but reporting it as a plain success would hide that nothing answers there. */
  const notifySaved = (message: string, warning?: string) =>
    notifications.show(
      warning
        ? { title: t('instances.saveWarningTitle'), message: warning, color: 'yellow' }
        : { title: t('instances.successTitle'), message, color: 'green' }
    );

  /** Adds the server, and answers whether it was. The form stays on it when not. */
  const addServer = async (
    to: Instance,
    adminApi: Pick<Server, 'admin_api_url' | 'admin_key'>
  ): Promise<boolean> => {
    setServerRefusal(null);
    try {
      const saved = await nodeApi.create(
        to.id,
        trimStrings({
          ...server,
          admin_api_url: adminApi.admin_api_url,
          admin_key: adminApi.admin_key,
        })
      );
      notifySaved(t('nodes.createSuccess'), saved.connection_warning);
      return true;
    } catch (error) {
      const reason = nodeRefusal(t, error, t('nodes.createFailed'));
      switch (getNodeConflict(error)?.code) {
        case NODE_CONFLICT.duplicateName:
          setServerErrors({ name: reason });
          break;
        case NODE_CONFLICT.duplicateURL:
          setServerErrors({ control_api_url: reason });
          break;
        case NODE_CONFLICT.adminApiInUse:
        case NODE_CONFLICT.differentConfiguration:
          setServerErrors({ admin_api_url: reason });
          break;
        default:
          setServerRefusal(reason);
      }
      return false;
    }
  };

  /**
   * A cluster whose first server was refused holds what was typed for that
   * server: its Control API and its Admin API are the server's. The retry
   * corrects them, so the cluster takes them first, as when it was created:
   * adding the server alone left the cluster with the addresses refused. A key
   * alone goes with the server, which hands it over. Answers the cluster as it
   * now is, null when it was refused.
   */
  const alignCluster = async (to: Instance): Promise<Instance | null> => {
    const { control_api_url, admin_api_url, admin_key } = trimStrings(server);
    const changes: UpdateInstanceRequest = {
      ...(control_api_url !== to.control_api_url && { control_api_url }),
      // With its key: a cluster's key is its Admin API's.
      ...(admin_api_url !== to.admin_api_url && { admin_api_url, admin_key }),
    };
    if (Object.keys(changes).length === 0) return to;
    try {
      const saved = await instanceApi.update(to.id, changes);
      setCreated(saved);
      if (saved.connection_warning) notifySaved(t('instances.updated'), saved.connection_warning);
      return saved;
    } catch (error) {
      const conflict = getInstanceConflict(error);
      if (conflict?.code === INSTANCE_CONFLICT.adminApiInUse) {
        setServerErrors({
          admin_api_url: t('nodes.conflicts.adminApiInUse', {
            name: conflict.conflicting_instance,
          }),
        });
      } else {
        setServerRefusal(describeError(error, t('instances.saveFailed')));
      }
      return null;
    }
  };

  const reportInstanceError = (error: unknown, confirmed: Confirmed) => {
    if (getGroupingRefusal(error)?.code === 'unknown_group') {
      setGroupError(byRegion ? t('instances.regionGone') : t('instances.departmentGone'));
      // The field now shows none: that is what is sent if it is saved as it is.
      if (grouping) setPicked({ mode: grouping.mode, id: '' });
      onGroupGone?.();
      return;
    }
    const conflict = getInstanceConflict(error);
    switch (conflict?.code) {
      case INSTANCE_CONFLICT.duplicateName:
        setNameError(t('instances.duplicateName', { name: formData.name.trim() }));
        return;
      case INSTANCE_CONFLICT.adminApiInUse:
        setAdminUrlError(
          t('nodes.conflicts.adminApiInUse', { name: conflict.conflicting_instance })
        );
        return;
      case INSTANCE_CONFLICT.adminApiNotANode:
        setAdminUrlError(t('instances.adminApiNotANode'));
        return;
      case INSTANCE_CONFLICT.duplicateAdminAPIURL:
        setUrlConflict({ name: conflict.conflicting_instance ?? '', ...confirmed });
        return;
      case INSTANCE_CONFLICT.hasNodes:
        // Its nodes are to be found by DNS: those entered by hand go.
        setDroppingNodes(confirmed);
        return;
      default:
        notifications.show({
          title: t('instances.errorTitle'),
          message: describeError(error, t('instances.saveFailed')),
          color: 'red',
        });
    }
  };

  /** Saves the instance, null when it was refused. */
  const saveInstance = async (confirmed: Confirmed): Promise<Instance | null> => {
    const { force, dropNodes } = confirmed;
    const data = {
      ...formData,
      ...trimStrings({
        admin_api_url: formData.admin_api_url,
        gateway_url: formData.gateway_url,
        // A new cluster's is its first server's.
        control_api_url: founding ? server.control_api_url : formData.control_api_url,
      }),
      ...place(),
      ...deploymentFields(deployment, byDNS),
      ...(findsNodes && { ...nodeDns, node_dns: nodeDns.node_dns.trim() }),
      // Not asked of a control plane, so not sent: the address held is kept,
      // for when the instance becomes a gateway again.
      ...(deployment === 'decoupled' && { control_api_url: undefined }),
      // Not shown, so not sent, whatever was typed while the nodes were to be
      // found by DNS.
      ...(keysOnNodes && { admin_key: undefined }),
    };
    try {
      return editing
        ? await instanceApi.update(
            editing.id,
            dropNodes ? { ...data, drop_static_nodes: true } : data,
            force
          )
        : await instanceApi.create(data, force);
    } catch (error) {
      reportInstanceError(error, confirmed);
      return null;
    }
  };

  /**
   * Each is set only once the operator has confirmed what they were warned
   * about, and confirming one does not confirm the other.
   */
  const submit = async ({ force = false, dropNodes = false } = {}) => {
    if (!formIsValid()) return;
    setSaving(true);
    setNameError(null);
    setAdminUrlError(null);
    setUrlConflict(null);
    setDroppingNodes(null);
    try {
      if (joining) {
        const aligned = await alignCluster(cluster);
        if (!aligned || !(await addServer(aligned, server))) return;
      } else {
        const saved = await saveInstance({ force, dropNodes });
        if (!saved) return;
        notifySaved(
          editing ? t('instances.updated') : t('instances.created'),
          saved.connection_warning
        );
        if (founding) {
          // The cluster's Admin API is its first server's, and so is its key.
          if (!(await addServer(saved, formData))) {
            editServerAfterCluster(saved);
            return;
          }
        }
      }
      onSaved();
      onClose();
    } finally {
      setSaving(false);
    }
  };

  /** The cluster is there and its server is not: what is left is the server. */
  const editServerAfterCluster = (saved: Instance) => {
    setCreated(saved);
    setServer((s) => ({
      ...s,
      admin_api_url: formData.admin_api_url,
      admin_key: formData.admin_key,
    }));
    onSaved();
  };

  const title = editing
    ? t('instances.editTitle')
    : cluster
      ? t('nodes.addNodeTo', { name: cluster.name })
      : t('instances.addTitle');

  // The instance's own, asked with the first server of a new cluster: it is
  // that server's.
  const adminUrlField = (
    <TextInput
      label={t('instances.fieldAdminUrl')}
      description={
        founding
          ? t('instances.firstNodeAdminUrlHint')
          : deployment === 'decoupled'
            ? t('instances.fieldAdminUrlHintDecoupled')
            : keysOnNodes
              ? t('instances.fieldAdminUrlHintCluster')
              : t('instances.fieldAdminUrlHint')
      }
      // An address, not a sentence: the placeholders on this form show
      // APISIX's own default ports, and a translator cannot improve one
      // without pointing the operator somewhere else (the Users page keeps
      // "johndoe" for the same reason).
      /* eslint-disable-next-line i18next/no-literal-string */
      placeholder="http://localhost:9180"
      required
      value={formData.admin_api_url}
      error={adminUrlError}
      onChange={(e) => {
        setAdminUrlError(null);
        setFormData({ ...formData, admin_api_url: e.target.value });
      }}
    />
  );

  /** An Admin API's key, asked beside its address. */
  const adminKeyField = (
    hint: string,
    value: string,
    error: string | null | undefined,
    onChange: (key: string) => void
  ) => (
    <TextInput
      label={t('instances.fieldAdminKey')}
      description={hint}
      placeholder={t('instances.fieldAdminKeyPlaceholder')}
      required={!editing}
      type="password"
      // Not the dashboard's own password: without this the browser takes
      // the form for a login and fills this with the password it saved,
      // and the Admin API URL above with the user name. On an edit, saving
      // would then replace the gateway's key.
      autoComplete="new-password"
      value={value}
      error={error}
      onChange={(e) => onChange(e.target.value)}
    />
  );

  const ownKeyField = (hint: string) =>
    adminKeyField(hint, formData.admin_key, adminKeyError, (admin_key) => {
      setAdminKeyError(null);
      setFormData({ ...formData, admin_key });
    });

  const serverFields = (
    <>
      <TextInput
        label={t('instances.nodeName')}
        placeholder={t('nodes.form.namePlaceholder')}
        required
        value={server.name}
        error={serverErrors.name}
        onChange={(e) => editServer({ name: e.target.value })}
      />
      {founding && (
        <>
          {adminUrlField}
          {ownKeyField(t('nodes.form.adminKeyHint'))}
        </>
      )}
      {joining && (
        <>
          <TextInput
            label={t('nodes.form.adminApiUrl')}
            description={t('nodes.form.adminApiUrlHint')}
            /* eslint-disable-next-line i18next/no-literal-string -- an address, as below */
            placeholder="http://localhost:9180"
            required
            value={server.admin_api_url}
            error={serverErrors.admin_api_url}
            onChange={(e) => editServer({ admin_api_url: e.target.value })}
          />
          {adminKeyField(
            t('nodes.form.adminKeyHint'),
            server.admin_key,
            serverErrors.admin_key,
            (admin_key) => editServer({ admin_key })
          )}
        </>
      )}
      <TextInput
        label={t('nodes.form.controlApiUrl')}
        description={t('instances.firstNodeControlUrlHint')}
        /* eslint-disable-next-line i18next/no-literal-string -- an address, as below */
        placeholder="http://localhost:9090"
        required
        value={server.control_api_url}
        error={serverErrors.control_api_url}
        onChange={(e) => editServer({ control_api_url: e.target.value })}
      />
      <TextInput
        label={t('nodes.form.gatewayUrl')}
        description={t('instances.firstNodeGatewayUrlHint')}
        /* eslint-disable-next-line i18next/no-literal-string -- an address, as below */
        placeholder="http://localhost:9080"
        value={server.gateway_url}
        error={serverErrors.gateway_url}
        onChange={(e) => editServer({ gateway_url: e.target.value })}
      />
      {serverRefusal && (
        <Alert color="red" variant="light">
          {serverRefusal}
        </Alert>
      )}
    </>
  );

  // Found by DNS, the servers of a standard cluster are configured through one
  // address, which any of them may answer: they have one key. The data planes
  // of a decoupled one have no Admin API, so no key.
  const adminKeyHint =
    deployment === 'standardCluster'
      ? editing
        ? t('instances.fieldAdminKeyHintEditDns')
        : t('instances.fieldAdminKeyHintNewDns')
      : editing
        ? t('instances.fieldAdminKeyHintEdit')
        : t('instances.fieldAdminKeyHintNew');

  /** Where the instance belongs: it, and none of its nodes (grouping spec §2.2). */
  const placeFields = (
    <>
      {groupingFailed && !grouping && (
        <Alert variant="light" color="yellow">{t('instances.groupingUnread')}</Alert>
      )}
      {grouping && groups.length > 0 && (
        <Select
          label={byRegion ? t('instances.fieldRegion') : t('instances.fieldDepartment')}
          description={
            byRegion ? t('instances.fieldRegionHint') : t('instances.fieldDepartmentHint')
          }
          placeholder={t('instances.unassigned')}
          clearable
          data={groups.map(({ id, name }) => ({ value: id, label: name }))}
          value={groupId || null}
          error={groupError}
          onChange={(value) => {
            setGroupError(null);
            setPicked({ mode: grouping.mode, id: value ?? '' });
          }}
        />
      )}
      {grouping && groups.length === 0 && (
        <Text size="sm" c="dimmed">
          {byRegion ? t('instances.noRegion') : t('instances.noDepartment')}{' '}
          {/* In a tab of its own, for what is typed here not to be lost. Back
              on this one, the grouping is read again, with what was added. */}
          <RouteAnchor
            to="/settings"
            search={{ tab: 'clusters-grouping' }}
            target="_blank"
            size="sm"
          >
            {byRegion ? t('instances.addRegions') : t('instances.addDepartments')}
          </RouteAnchor>
        </Text>
      )}
      {byRegion && (
        <TextInput
          label={t('instances.fieldCity')}
          description={t('instances.fieldCityHint')}
          placeholder={t('instances.fieldCityPlaceholder')}
          maxLength={CITY_MAX}
          value={typedCity ?? editing?.city ?? ''}
          onChange={(e) => setTypedCity(e.target.value)}
        />
      )}
    </>
  );

  const instanceFields = (
    <>
      <TextInput
        label={t('instances.fieldName')}
        description={t('instances.fieldNameHint')}
        placeholder={t('instances.fieldNamePlaceholder')}
        required
        value={formData.name}
        error={nameError}
        onChange={(e) => {
          setNameError(null);
          setFormData({ ...formData, name: e.target.value });
        }}
        data-autofocus
      />
      {placeFields}
      <Textarea
        label={t('instances.fieldDescription')}
        placeholder={t('instances.fieldDescriptionPlaceholder')}
        value={formData.description}
        onChange={(e) => setFormData({ ...formData, description: e.target.value })}
        rows={3}
      />
      {deployment === 'decoupled' && (
        <Alert variant="light" color="blue" icon={<IconInfo width="16" height="16" />}>
          {findsNodes ? t('instances.decoupledDnsHelp') : t('instances.decoupledHelp')}
        </Alert>
      )}
      {!founding && adminUrlField}
      {!founding && !keysOnNodes && ownKeyField(adminKeyHint)}
      <TextInput
        // A cluster's is the one its clients use: each of its nodes has a Gateway
        // URL of its own.
        label={
          deployment === 'standard'
            ? t('instances.fieldGatewayUrl')
            : t('instances.fieldClusterGatewayUrl')
        }
        // eslint-disable-next-line local/readable-key -- spelled in GATEWAY_URL_HINTS, above
        description={t(GATEWAY_URL_HINTS[deployment])}
        /* eslint-disable-next-line i18next/no-literal-string */
        placeholder="http://localhost:9080"
        value={formData.gateway_url}
        onChange={(e) => setFormData({ ...formData, gateway_url: e.target.value })}
      />
      {/* Optional, and empty for most gateways: APISIX binds its Control API to
          loopback unless the deployment says otherwise, and it carries no
          authentication of its own. Left empty, upstream health is simply not
          known here rather than reported as bad (#281). A new cluster takes its
          first server's; a control plane's is not asked (CONTROL_URL_HINTS). */}
      {!founding && deployment !== 'decoupled' && (
        <TextInput
          label={t('instances.fieldControlUrl')}
          // eslint-disable-next-line local/readable-key -- spelled in CONTROL_URL_HINTS, above
          description={t(CONTROL_URL_HINTS[deployment])}
          /* eslint-disable-next-line i18next/no-literal-string */
          placeholder="http://localhost:9090"
          value={formData.control_api_url}
          onChange={(e) => setFormData({ ...formData, control_api_url: e.target.value })}
        />
      )}
      {findsNodes && (
        <NodeDnsFields
          value={nodeDns}
          onChange={(value) => {
            setDnsError(null);
            setNodeDns(value);
          }}
          error={dnsError}
          validate={dnsIsValid}
          example={dnsExample}
        />
      )}
      {founding && (
        <Paper
          p="md"
          withBorder
          role="group"
          aria-label={t('instances.firstNode')}
        >
          <Stack gap="md">
            <Box>
              <Text fw={500} size="sm">{t('instances.firstNode')}</Text>
              <Text size="xs" c="dimmed">{t('instances.firstNodeHint')}</Text>
            </Box>
            {serverFields}
          </Stack>
        </Paper>
      )}

      <Paper p="md" withBorder bg="var(--surface-1)" mt="sm">
        <Group justify="space-between">
          <Box>
            <Text fw={500} size="sm">{t('instances.enabledFieldLabel')}</Text>
            <Text size="xs" c="dimmed">{t('instances.enabledFieldHint')}</Text>
          </Box>
          <Switch
            checked={formData.is_active}
            onChange={(e) => setFormData({ ...formData, is_active: e.target.checked })}
            size="md"
            // The text beside it names it on screen, not to a reader.
            aria-label={t('instances.enabledFieldLabel')}
          />
        </Group>
      </Paper>
    </>
  );

  return (
    <>
      <Modal
        opened={opened}
        onClose={onClose}
        title={title}
        size="lg"
        scrollAreaComponent={ScrollArea.Autosize}
        overlayProps={{
          backgroundOpacity: 0.55,
          blur: 3,
        }}
      >
        <Stack gap="md" mt="md">
          {created && (
            <Alert variant="light" color="orange" icon={<IconWarning width="16" height="16" />}>
              {t('instances.clusterCreated')}
            </Alert>
          )}
          {!created && (
            <Select
              label={t('instances.fieldType')}
              description={
                editing ? t('instances.fieldTypeHintEdit') : t('instances.fieldTypeHint')
              }
              // What an instance is stays what it was added as.
              disabled={!!editing}
              allowDeselect={false}
              data={[
                { value: 'standard', label: t('instances.typeStandard') },
                { value: 'standardCluster', label: t('instances.typeStandardCluster') },
                { value: 'decoupled', label: t('instances.typeDecoupled') },
              ]}
              value={deployment}
              onChange={(value) => {
                setAdminUrlError(null);
                setDeployment((value ?? 'standard') as Deployment);
              }}
            />
          )}
          {hasNodes && (
            <Select
              label={t('instances.fieldNodes')}
              description={t('instances.fieldNodesHint')}
              allowDeselect={false}
              data={[
                { value: 'static', label: t('instances.nodesByHand') },
                { value: 'dns', label: t('instances.nodesByDns') },
              ]}
              value={byDNS ? 'dns' : 'static'}
              onChange={(value) => setByDNS(value === 'dns')}
            />
          )}

          {joining ? serverFields : instanceFields}

          <Group justify="flex-end" mt="xl">
            <Button variant="subtle" color="gray" onClick={onClose}>
              {t('form.btn.cancel')}
            </Button>
            <Button onClick={() => submit()} loading={saving}>
              {editing
                ? t('form.btn.saveChanges')
                : joining
                  ? t('nodes.addNode')
                  : t('instances.createInstance')}
            </Button>
          </Group>
        </Stack>
      </Modal>

      <Modal
        opened={urlConflict !== null}
        onClose={() => setUrlConflict(null)}
        title={t('instances.duplicateUrlTitle')}
        size="md"
      >
        <Stack gap="md">
          <Text size="sm">
            {t('instances.duplicateUrlBody', { name: urlConflict?.name ?? '' })}
          </Text>
          <Group justify="flex-end">
            <Button variant="subtle" color="gray" onClick={() => setUrlConflict(null)}>
              {t('form.btn.cancel')}
            </Button>
            <Button
              color="yellow"
              loading={saving}
              onClick={() => submit({ ...urlConflict, force: true })}
            >
              {t('instances.saveAnyway')}
            </Button>
          </Group>
        </Stack>
      </Modal>

      <Modal
        opened={droppingNodes !== null}
        onClose={() => setDroppingNodes(null)}
        title={t('instances.dropNodesTitle', { name: editing?.name ?? '' })}
        size="md"
      >
        <Stack gap="md">
          <Text size="sm">
            {t('instances.dropNodesDnsBody')}
          </Text>
          <Group justify="flex-end">
            <Button variant="subtle" color="gray" onClick={() => setDroppingNodes(null)}>
              {t('form.btn.cancel')}
            </Button>
            <Button
              color="red"
              loading={saving}
              onClick={() => submit({ ...droppingNodes, dropNodes: true })}
            >
              {t('instances.dropNodesConfirm')}
            </Button>
          </Group>
        </Stack>
      </Modal>
    </>
  );
};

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
import { Divider, InputWrapper, Text } from '@mantine/core';
import { useQuery, useSuspenseQuery } from '@tanstack/react-query';
import { useMemo } from 'react';
import { type Control, type FieldValues, useFormContext, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';

import {
  getPluginConfigListQueryOptions,
  getServiceListQueryOptions,
  getUpstreamListQueryOptions,
  useListTeamId,
} from '@/apis/hooks';
import { FormItemEditor } from '@/components/form/Editor';
import { LabelWithTooltip } from '@/components/form/LabelWithTooltip';
import { FormItemNumberInput } from '@/components/form/NumberInput';
import { FormItemSelect } from '@/components/form/Select';
import { FormItemSwitch } from '@/components/form/Switch';
import { FormItemTagsInput } from '@/components/form/TagInput';
import { FormItemTextarea } from '@/components/form/Textarea';
import { FormItemTextInput } from '@/components/form/TextInput';
import { usePermission } from '@/hooks/usePermission';
import { APISIX } from '@/types/schema/apisix';
import { oidcRouteContext } from '@/utils/keycloak-client';
import { NamePrefixProvider } from '@/utils/useNamePrefix';
import { zGetDefault } from '@/utils/zod';

import { useFormReadOnlyFields } from '../../../utils/form-context';
import { AdvancedSection } from '../AdvancedSection';
import { FormItemPlugins } from '../FormItemPlugins';
import { FormPartBasic } from '../FormPartBasic';
import { FormPartUpstream, FormSectionTimeout } from '../FormPartUpstream';
import { FormSection, type FormSectionProps } from '../FormSection';
import { ReusableUpstreamOption } from './ReusableUpstreamOption';
import type { RoutePostType } from './schema';
import { SERVICE_NONE, UPSTREAM_CUSTOM } from './util';

/**
 * A route's name, description, labels and status. Its priority, which decides
 * between routes that match the same request, is with the other matching
 * settings in FormSectionMatchRules.
 */
export const FormPartRouteBasic = ({
  showGeneral,
}: {
  showGeneral?: boolean;
}) => <FormPartBasic showStatus showGeneral={showGeneral} />;

// The matching settings most routes never set, folded away until one is.
const ADVANCED_MATCH_FIELDS = [
  'enable_websocket',
  'uris',
  'hosts',
  'remote_addr',
  'remote_addrs',
  'vars',
  'filter_func',
  'priority',
];

// A priority of 0 is the one every route has until told otherwise.
const isDefaultMatch = (name: string, value: unknown) =>
  name === 'priority' && value === zGetDefault(APISIX.Route).priority;

export const FormSectionMatchRules = () => {
  const { t } = useTranslation();
  const { control, formState } = useFormContext<RoutePostType>();
  const readOnlyFields = useFormReadOnlyFields();
  const isReadOnly = formState.disabled;

  const watched = useWatch({
    control,
    name: ['methods', 'enable_websocket', 'uri', 'uris', 'host', 'hosts', 'remote_addr', 'remote_addrs', 'vars', 'filter_func'],
  });
  const [methods, enableWebsocket, uri, uris, host, hosts, remoteAddr, remoteAddrs, vars, filterFunc] = watched;
  const priority = useWatch({ control, name: 'priority' });
  // Read-only, a priority of 0 is no setting of the route's own.
  const showPriority = !isReadOnly || !isDefaultMatch('priority', priority);

  const hasValue = (v: unknown) =>
    v !== undefined && v !== null && v !== '' && !(Array.isArray(v) && v.length === 0);

  return (
    <FormSection legend={t('form.routes.matchRules')}>
      {(!isReadOnly || hasValue(methods)) && (
        <FormItemTagsInput
          control={control}
          name="methods"
          label={<LabelWithTooltip label={t('form.routes.methods')} tooltip={t('form.routes.tooltip.methods')} />}
          data={APISIX.HttpMethod.options.map((v) => v.value)}
          searchValue=""
          disabled={readOnlyFields.includes('methods') || undefined}
        />
      )}
      {(!isReadOnly || hasValue(uri)) && (
        <FormItemTextInput
          control={control}
          name="uri"
          label={<LabelWithTooltip label={t('form.routes.uri')} tooltip={t('form.routes.tooltip.uri')} />}
          disabled={readOnlyFields.includes('uri') || undefined}
        />
      )}
      {(!isReadOnly || hasValue(host)) && (
        <FormItemTextInput
          control={control}
          name="host"
          label={<LabelWithTooltip label={t('form.routes.host')} tooltip={t('form.routes.tooltip.host')} />}
          disabled={readOnlyFields.includes('host') || undefined}
        />
      )}
      <AdvancedSection
        label={t('form.routes.advancedMatching')}
        names={ADVANCED_MATCH_FIELDS}
        isDefault={isDefaultMatch}
      >
        {(!isReadOnly || enableWebsocket) && (
          <InputWrapper label={<LabelWithTooltip label={t('form.routes.enableWebsocket')} tooltip={t('form.routes.tooltip.enableWebsocket')} />}>
            <FormItemSwitch
              control={control}
              name="enable_websocket"
              disabled={readOnlyFields.includes('enable_websocket') || undefined}
            />
          </InputWrapper>
        )}
        {(!isReadOnly || hasValue(uris)) && (
          <FormItemTagsInput
            control={control}
            name="uris"
            label={t('form.routes.uris')}
            disabled={readOnlyFields.includes('uris') || undefined}
          />
        )}
        {(!isReadOnly || hasValue(hosts)) && (
          <FormItemTagsInput
            control={control}
            name="hosts"
            label={t('form.routes.hosts')}
            disabled={readOnlyFields.includes('hosts') || undefined}
          />
        )}
        {(!isReadOnly || hasValue(remoteAddr)) && (
          <FormItemTextInput
            control={control}
            name="remote_addr"
            label={<LabelWithTooltip label={t('form.routes.remoteAddr')} tooltip={t('form.routes.tooltip.remoteAddr')} />}
            disabled={readOnlyFields.includes('remote_addr') || undefined}
          />
        )}
        {(!isReadOnly || hasValue(remoteAddrs)) && (
          <FormItemTagsInput
            control={control}
            name="remote_addrs"
            label={t('form.routes.remoteAddrs')}
            disabled={readOnlyFields.includes('remote_addrs') || undefined}
          />
        )}
        {(!isReadOnly || hasValue(vars)) && (
          <FormItemEditor
            control={control}
            name="vars"
            label={<LabelWithTooltip label={t('form.routes.vars')} tooltip={t('form.routes.tooltip.vars')} />}
            description={t('form.routes.varsDescription')}
            disabled={readOnlyFields.includes('vars') || undefined}
          />
        )}
        {(!isReadOnly || hasValue(filterFunc)) && (
          <FormItemTextarea
            control={control}
            name="filter_func"
            label={<LabelWithTooltip label={t('form.routes.filterFunc')} tooltip={t('form.routes.tooltip.filterFunc')} />}
            disabled={readOnlyFields.includes('filter_func') || undefined}
          />
        )}
        {showPriority && (
          <FormItemNumberInput
            control={control}
            name="priority"
            label={<LabelWithTooltip label={t('form.routes.priority')} tooltip={t('form.routes.tooltip.priority')} />}
            defaultValue={zGetDefault(APISIX.Route).priority!}
            disabled={readOnlyFields.includes('priority') || undefined}
          />
        )}
      </AdvancedSection>
    </FormSection>
  );
};

export const FormSectionUpstream = (
  props: {
    simplified?: boolean;
    /** A route's form: offers to save a custom upstream as a reusable one (#478). */
    offerReusable?: boolean;
  } & FormSectionProps
) => {
  const { simplified, offerReusable, legend, disabled, ...restProps } = props;
  const { t } = useTranslation();
  const { control } = useFormContext<RoutePostType>();
  const { data: upstreams } = useSuspenseQuery(
    getUpstreamListQueryOptions({ page: 1, page_size: 500 }, undefined, useListTeamId())
  );

  const upstreamId = useWatch({ control, name: 'upstream_id' });
  const serviceId = useWatch({ control, name: 'service_id' });

  const isUpstreamDisabled = useMemo(
    () => !!(serviceId && serviceId !== SERVICE_NONE),
    [serviceId]
  );

  const upstreamOptions = useMemo(
    () => [
      { value: UPSTREAM_CUSTOM, label: t('form.upstreams.custom') },
      ...(upstreams?.list?.map((v) => ({
        value: v.value.id,
        label: v.value.name || v.value.id,
      })) || []),
    ],
    [upstreams, t]
  );

  return (
    <FormSection
      legend={legend === undefined ? t('form.upstreams.title') : legend}
      disabled={isUpstreamDisabled || disabled}
      {...restProps}
    >
      <FormItemSelect
        control={control}
        name="upstream_id"
        label={t('upstreams.singular')}
        data={upstreamOptions}
        searchable
        clearable
        disabled={isUpstreamDisabled}
      />
      {upstreamId === UPSTREAM_CUSTOM && (
        <NamePrefixProvider value="upstream">
          <FormPartUpstream simplified={simplified} />
        </NamePrefixProvider>
      )}
      {offerReusable && upstreamId === UPSTREAM_CUSTOM && <ReusableUpstreamOption />}
    </FormSection>
  );
};

export type FormSectionPluginsProps = {
  /**
   * On a route's form: offers to make or reuse a Keycloak client for it in
   * the openid-connect form. Off elsewhere (services, stream routes), where
   * the backend has no route to tie a client to.
   */
  keycloakClients?: boolean;
};

export const FormSectionPlugins = ({ keycloakClients = false }: FormSectionPluginsProps) => {
  const { t } = useTranslation();
  const { control } = useFormContext<RoutePostType>();
  // The route as the form holds it, for the Keycloak client picker. The id is
  // only there once the route has been saved (the schema leaves it out), and
  // so is `__team_id`, which the proxy puts on the detail the form is reset to.
  const [id, name, host, hosts, uri, uris, teamId] = useWatch({
    control: control as unknown as Control<FieldValues>,
    name: ['id', 'name', 'host', 'hosts', 'uri', 'uris', '__team_id'],
  }) as [string?, string?, string?, string[]?, string?, string[]?, string?];
  const route = oidcRouteContext(keycloakClients, { id, name, host, hosts, uri, uris, teamId });

  // Whether this role may list plugin configs at all. The page permissions
  // mirror RolePermissions in api/internal/models/models.go, where a developer
  // has no plugin_configs entry. Asked anyway, the list came back 403, which
  // req's interceptor shows as a red "Role not permitted" over a form that had
  // done nothing wrong — on every save (#189). False while the role is still
  // loading too, so the list is never asked for on a guess.
  const mayList = usePermission().canAccessRoute('/plugin_configs');

  // Not useSuspenseQuery, unlike the service and upstream selects above: the
  // list can still fail, and suspending on it would take the whole route form
  // down rather than just this one field.
  const { data: pluginConfigs, isError } = useQuery({
    ...getPluginConfigListQueryOptions({ page: 1, page_size: 500 }),
    retry: false,
    enabled: mayList,
  });

  const pluginConfigOptions = useMemo(
    () =>
      pluginConfigs?.list?.map((v) => ({
        value: v.value.id,
        label: v.value.name || v.value.id,
      })) || [],
    [pluginConfigs]
  );

  // What each config actually bundles, so the choice can be made on something
  // more meaningful than an opaque id.
  const pluginConfigHints = useMemo(() => {
    const hints: Record<string, string> = {};
    pluginConfigs?.list?.forEach((v) => {
      const plugins = Object.keys(v.value.plugins || {});
      hints[v.value.id] = v.value.desc || plugins.join(', ');
    });
    return hints;
  }, [pluginConfigs]);

  return (
    <FormSection legend={t('form.plugins.label')}>
      {!mayList || isError ? (
        // This role may not list them, or the list could not be read. Fall
        // back to the free-text id rather than offering an empty dropdown that
        // would take away the ability to set the field at all.
        <FormItemTextInput
          control={control}
          name="plugin_config_id"
          // Typed, not picked: here it is the ID that is asked for.
          label={t('form.plugins.configIdTyped')}
        />
      ) : (
        <FormItemSelect
          control={control}
          name="plugin_config_id"
          label={t('form.plugins.configId')}
          data={pluginConfigOptions}
          searchable
          clearable
          nothingFoundMessage={t('form.plugins.noConfigs')}
          renderOption={({ option }) => (
            <div>
              <div>{option.label}</div>
              {pluginConfigHints[option.value] && (
                <Text size="xs" c="dimmed">
                  {pluginConfigHints[option.value]}
                </Text>
              )}
            </div>
          )}
        />
      )}
      <Divider my="xs" label={t('or')} />
      <FormItemPlugins name="plugins" route={route} />
    </FormSection>
  );
};

export const FormSectionService = () => {
  const { t } = useTranslation();
  const { control, setValue } = useFormContext<RoutePostType>();
  const readOnlyFields = useFormReadOnlyFields();
  const { data: services } = useSuspenseQuery(
    getServiceListQueryOptions({ page: 1, page_size: 500 }, undefined, useListTeamId())
  );

  const serviceOptions = useMemo(
    () =>
      services?.list?.map((v) => ({
        value: v.value.id,
        label: v.value.name || v.value.id,
      })) || [],
    [services]
  );

  return (
    <FormSection
      legend={t('form.routes.service')}
      disabled={readOnlyFields.includes('service_id') || undefined}
    >
      <FormItemSelect
        control={control}
        name="service_id"
        label={t('services.singular')}
        data={serviceOptions}
        searchable
        clearable={!readOnlyFields.includes('service_id')}
        onChange={(val) => {
          if (val) {
            setValue('upstream_id', undefined);
          }
        }}
      />
    </FormSection>
  );
};

export const FormPartRoute = ({ showGeneral }: { showGeneral?: boolean }) => {
  return (
    <>
      <FormPartRouteBasic showGeneral={showGeneral} />
      <FormSectionMatchRules />
      <FormSectionService />
      <FormSectionTimeout />
      <FormSectionUpstream />
      <FormSectionPlugins keycloakClients />
    </>
  );
};
export { FormSectionRequestOverride } from './FormSectionRequestOverride';
export { FormPartUpstream, FormSectionTimeout };

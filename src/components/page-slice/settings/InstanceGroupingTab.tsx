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
  Box,
  Button,
  Fieldset,
  Group,
  Loader,
  Paper,
  SegmentedControl,
  Stack,
  Text,
  TextInput,
  Title,
  Tooltip,
  UnstyledButton,
} from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useAtomValue } from 'jotai';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import {
  getGroupingRefusal,
  GROUP_NAME_MAX,
  groupIdOf,
  type GroupingMode,
  type GroupingRefusal,
  groupsOf,
  type InstanceGroup,
  type InstanceGrouping,
  instanceGroupingApi,
} from '@/apis/instance-grouping';
import { instanceGroupingQueryOptions, instancesQueryOptions } from '@/apis/queries';
import { currentUserAtom } from '@/stores/auth';
import { describeError } from '@/utils/api-error';
import IconAdd from '~icons/material-symbols/add';
import IconDelete from '~icons/material-symbols/delete-outline';
import IconDown from '~icons/material-symbols/keyboard-arrow-down';
import IconUp from '~icons/material-symbols/keyboard-arrow-up';
import IconStar from '~icons/material-symbols/star';
import IconStarOutline from '~icons/material-symbols/star-outline';

import classes from './InstanceGroupingTab.module.css';

/** A group as it is edited: one just added has no id yet, only a key. */
type DraftGroup = InstanceGroup & { key?: string };

const keyOf = (group: DraftGroup): string => group.key ?? group.id;

/** One is always the default, as the backend sees to when it saves. */
const withDefault = (groups: DraftGroup[]): DraftGroup[] =>
  groups.some((g) => g.default)
    ? groups
    : groups.map((g, i) => (i === 0 ? { ...g, default: true } : g));

const stored = ({ id, name, default: isDefault }: DraftGroup): InstanceGroup => ({
  id,
  name: name.trim(),
  default: isDefault,
});

/**
 * Why the groups were refused, in the reader's language. A code with no text
 * here, which this screen does not cause, falls back on the backend's sentence:
 * it still says what is wrong.
 */
const refusalMessage = (t: TFunction, refusal?: GroupingRefusal): string | undefined => {
  const region = refusal?.mode === 'region';
  const name = refusal?.name ?? '';
  const limit = refusal?.limit;
  switch (refusal?.code) {
    case 'group_name_required':
      return region
        ? t('settings.grouping.region.nameRequired')
        : t('settings.grouping.department.nameRequired');
    case 'group_name_too_long':
      return region
        ? t('settings.grouping.region.nameTooLong', { name, limit })
        : t('settings.grouping.department.nameTooLong', { name, limit });
    case 'group_name_duplicate':
      return region
        ? t('settings.grouping.region.nameDuplicate', { name })
        : t('settings.grouping.department.nameDuplicate', { name });
    case 'too_many_groups':
      return region
        ? t('settings.grouping.region.tooMany', { limit })
        : t('settings.grouping.department.tooMany', { limit });
    case 'group_in_use':
      return inUseMessage(t, refusal.mode, name, refusal.instances ?? []);
    default:
      return undefined;
  }
};

const inUseMessage = (
  t: TFunction,
  mode: GroupingMode | undefined,
  name: string,
  inIt: string[]
): string => {
  const instances = inIt.join(', ');
  return mode === 'region'
    ? t('settings.grouping.region.inUse', { name, instances })
    : t('settings.grouping.department.inUse', { name, instances });
};

/* The plural families are read here: i18n/no-unknown-key takes plurals for
   nested keys, where i18next reads `_one` / `_other` suffixes. */
/* eslint-disable i18n/no-unknown-key */
const instanceCount = (t: TFunction, count: number): string =>
  t('settings.grouping.instances', { count });

const unassignedMessage = (t: TFunction, mode: GroupingMode, count: number): string =>
  mode === 'region'
    ? t('settings.grouping.region.unassigned', { count })
    : t('settings.grouping.department.unassigned', { count });
/* eslint-enable i18n/no-unknown-key */

/**
 * What the instances are grouped by, and the groups (grouping spec §2.1). Both
 * lists are kept: only the one of the mode chosen is shown.
 */
export const InstanceGroupingTab = () => {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const currentUser = useAtomValue(currentUserAtom);
  const options = instanceGroupingQueryOptions(currentUser?.id);
  const { data, isError, error, isFetching, refetch } = useQuery(options);
  const {
    data: instances,
    isError: instancesFailed,
    refetch: refetchInstances,
  } = useQuery({
    ...instancesQueryOptions(currentUser?.id),
    enabled: !!currentUser,
  });
  // Null until something is changed: until then, what is read is what is shown.
  const [draft, setDraft] = useState<InstanceGrouping | null>(null);
  // The group whose deletion was refused, as it holds instances.
  const [heldKey, setHeldKey] = useState<string | null>(null);
  // The group just added, whose name is to be typed.
  const [addedKey, setAddedKey] = useState<string | null>(null);
  const added = useRef(0);

  const save = useMutation({
    mutationFn: instanceGroupingApi.update,
    onSuccess: async (saved) => {
      // A read sent before the save would put the old groups back when it answers.
      await queryClient.cancelQueries({ queryKey: options.queryKey });
      queryClient.setQueryData(options.queryKey, saved);
      setDraft(null);
      notifications.show({ message: t('settings.grouping.saved'), color: 'green' });
    },
  });

  if (!data) {
    return isError ? (
      <Alert color="red" variant="light" title={t('settings.grouping.loadFailed')}>
        <Stack gap="sm" align="flex-start">
          <Text size="sm">{describeError(error, '')}</Text>
          <Button variant="light" size="xs" loading={isFetching} onClick={() => refetch()}>
            {t('settings.grouping.reload')}
          </Button>
        </Stack>
      </Alert>
    ) : (
      <Loader size="sm" />
    );
  }

  const grouping = draft ?? data;
  const { mode } = grouping;
  const region = mode === 'region';
  const groups: DraftGroup[] = groupsOf(grouping, mode);

  /** Whatever was refused is being corrected: it is said no more. */
  const edit = (change: Partial<InstanceGrouping>) => {
    save.reset();
    setHeldKey(null);
    setDraft({ ...grouping, ...change });
  };
  const editGroups = (next: DraftGroup[]) =>
    edit(region ? { regions: next } : { departments: next });
  const discard = () => {
    save.reset();
    setHeldKey(null);
    setDraft(null);
  };
  /** What was typed goes once there is something newer to show, not before. */
  const reload = async () => {
    const { isSuccess } = await refetch();
    if (isSuccess) discard();
  };

  const add = () => {
    added.current += 1;
    const key = `new-${added.current}`;
    setAddedKey(key);
    editGroups(withDefault([...groups, { id: '', key, name: '' }]));
  };
  const rename = (key: string, name: string) =>
    editGroups(groups.map((g) => (keyOf(g) === key ? { ...g, name } : g)));
  const makeDefault = (key: string) =>
    editGroups(groups.map((g) => ({ ...g, default: keyOf(g) === key })));
  const move = (index: number, by: -1 | 1) => {
    const next = [...groups];
    [next[index], next[index + by]] = [next[index + by], next[index]];
    editGroups(next);
  };

  /** Undefined while the instances are not read: the backend then decides. */
  const instancesIn = (group: DraftGroup): string[] | undefined =>
    group.id === ''
      ? []
      : instances?.filter((i) => groupIdOf(i, mode) === group.id).map((i) => i.name);
  const remove = (group: DraftGroup) => {
    if (instancesIn(group)?.length) {
      setHeldKey(keyOf(group));
      // They may have left it since they were read.
      void refetchInstances();
      return;
    }
    editGroups(withDefault(groups.filter((g) => keyOf(g) !== keyOf(group))));
  };

  // With no group at all, there is nothing yet for an instance to be left out of.
  const left =
    mode !== data.mode && groups.length > 0
      ? (instances ?? []).filter((i) => !groups.some((g) => g.id && g.id === groupIdOf(i, mode)))
          .length
      : 0;

  const refusal = getGroupingRefusal(save.error);
  const changed =
    refusal?.code === 'grouping_changed' || (draft !== null && draft.revision !== data.revision);

  return (
    <Paper p={{ base: 'md', sm: 'xl' }} withBorder>
      <Fieldset variant="unstyled" disabled={save.isPending}>
        <Stack gap="lg">
          <Box>
            <Title order={3}>{t('settings.grouping.title')}</Title>
            <Text size="sm" c="dimmed" mt={4}>{t('settings.grouping.help')}</Text>
          </Box>

          <Group gap="sm">
            <Text size="sm" fw={500} id="grouping-mode">{t('settings.grouping.by')}</Text>
            <SegmentedControl
              classNames={{ root: 'seg', label: 'seg-label', indicator: 'seg-indicator' }}
              aria-labelledby="grouping-mode"
              value={mode}
              onChange={(value) => edit({ mode: value as GroupingMode })}
              data={[
                { value: 'department', label: t('settings.grouping.byDepartment') },
                { value: 'region', label: t('settings.grouping.byRegion') },
              ]}
            />
          </Group>
          {instancesFailed && (
            <Alert color="yellow" variant="light">{t('settings.grouping.instancesUnread')}</Alert>
          )}
          {left > 0 && (
            <Alert color="yellow" variant="light">{unassignedMessage(t, mode, left)}</Alert>
          )}

          <Box>
            <Title order={4}>
              {region ? t('settings.grouping.region.list') : t('settings.grouping.department.list')}
            </Title>
            <Text size="sm" c="dimmed" mt={4}>
              {region ? t('settings.grouping.region.hint') : t('settings.grouping.department.hint')}
            </Text>
          </Box>

          {groups.length > 0 && (
            <ul className={classes.list}>
              {groups.map((group, index) => {
                const key = keyOf(group);
                const name = group.name.trim() || t('settings.grouping.unnamed');
                const inIt = instancesIn(group);
                return (
                  <li key={key} className={classes.row}>
                    <div className={classes.order}>
                      <ActionIcon
                        variant="subtle"
                        color="gray"
                        disabled={index === 0}
                        aria-label={t('settings.grouping.moveUp', { name })}
                        onClick={() => move(index, -1)}
                      >
                        <IconUp width="18" height="18" />
                      </ActionIcon>
                      <ActionIcon
                        variant="subtle"
                        color="gray"
                        disabled={index === groups.length - 1}
                        aria-label={t('settings.grouping.moveDown', { name })}
                        onClick={() => move(index, 1)}
                      >
                        <IconDown width="18" height="18" />
                      </ActionIcon>
                    </div>
                    <TextInput
                      className={classes.name}
                      aria-label={
                        region
                          ? t('settings.grouping.region.name')
                          : t('settings.grouping.department.name')
                      }
                      maxLength={GROUP_NAME_MAX}
                      autoFocus={key === addedKey}
                      value={group.name}
                      error={heldKey === key && !!inIt?.length && inUseMessage(t, mode, name, inIt)}
                      onChange={(e) => rename(key, e.currentTarget.value)}
                    />
                    <div className={classes.default}>
                      <Tooltip label={t('settings.grouping.makeDefault', { name })} disabled={group.default}>
                        <ActionIcon
                          variant="subtle"
                          color={group.default ? 'yellow.8' : 'gray'}
                          aria-label={t('settings.grouping.makeDefault', { name })}
                          aria-pressed={!!group.default}
                          onClick={() => !group.default && makeDefault(key)}
                        >
                          {group.default ? (
                            <IconStar width="18" height="18" />
                          ) : (
                            <IconStarOutline width="18" height="18" />
                          )}
                        </ActionIcon>
                      </Tooltip>
                      {group.default && <Text size="sm">{t('settings.grouping.default')}</Text>}
                    </div>
                    <Text size="sm" c="dimmed" className={classes.count}>
                      {inIt && instanceCount(t, inIt.length)}
                    </Text>
                    <ActionIcon
                      className={classes.delete}
                      variant="subtle"
                      color="red"
                      aria-label={t('settings.grouping.remove', { name })}
                      onClick={() => remove(group)}
                    >
                      <IconDelete width="18" height="18" />
                    </ActionIcon>
                  </li>
                );
              })}
            </ul>
          )}
          <UnstyledButton className="add-row" onClick={add}>
            <IconAdd width="18" height="18" />
            {region ? t('settings.grouping.region.add') : t('settings.grouping.department.add')}
          </UnstyledButton>

          {changed ? (
            <Alert color="yellow" variant="light">
              <Stack gap="sm" align="flex-start">
                <Text size="sm">{t('settings.grouping.changed')}</Text>
                {isError && (
                  <Box>
                    <Text size="sm" fw={500} c="red">{t('settings.grouping.loadFailed')}</Text>
                    <Text size="sm">{describeError(error, '')}</Text>
                  </Box>
                )}
                <Button
                  variant="light"
                  color="yellow"
                  size="xs"
                  loading={isFetching}
                  onClick={reload}
                >
                  {t('settings.grouping.reload')}
                </Button>
              </Stack>
            </Alert>
          ) : (
            save.isError && (
              <Alert color="red" variant="light">
                {refusalMessage(t, refusal) ??
                  describeError(save.error, t('settings.grouping.saveFailed'))}
              </Alert>
            )
          )}

          <Group justify="flex-end">
            {draft && (
              <Button variant="subtle" color="gray" onClick={discard}>
                {t('settings.grouping.discard')}
              </Button>
            )}
            <Button
              disabled={!draft || changed}
              loading={save.isPending}
              onClick={() =>
                save.mutate({
                  ...grouping,
                  departments: grouping.departments.map(stored),
                  regions: grouping.regions.map(stored),
                })
              }
            >
              {t('form.btn.save')}
            </Button>
          </Group>
        </Stack>
      </Fieldset>
    </Paper>
  );
};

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

import axios from 'axios';

import { isRecord } from '@/utils/list-shape';
import { MalformedResponseError } from '@/utils/response-shape';

import { apiClient } from './client';
import type { Instance } from './instances';

const PATH = '/api/v1/settings/instance-grouping';

/** The backend's own bounds, which the fields hold to as they are typed. */
export const GROUP_NAME_MAX = 64;
export const CITY_MAX = 64;

/** What the instances are grouped by: one for the whole dashboard. */
export type GroupingMode = 'department' | 'region';

export type InstanceGroup = {
  /** Given by the backend: empty for a group it does not have yet. */
  id: string;
  name: string;
  /** The one proposed when an instance is added; one in each list. */
  default?: boolean;
};

/**
 * How the instances are grouped (grouping spec §2). Both lists are kept
 * whatever the mode, so that going back to the other loses nothing.
 */
export type InstanceGrouping = {
  mode: GroupingMode;
  /** In the order the screens show them, as the regions. */
  departments: InstanceGroup[];
  regions: InstanceGroup[];
  /** Sent back as it was read: a grouping saved since is not overwritten. */
  revision: number;
};

/** The list of a mode. */
export const groupsOf = (
  grouping: Pick<InstanceGrouping, 'departments' | 'regions'>,
  mode: GroupingMode
): InstanceGroup[] => (mode === 'region' ? grouping.regions : grouping.departments);

/** The id of the group an instance is in, in a mode. */
export const groupIdOf = (
  instance: Pick<Instance, 'department_id' | 'region_id'>,
  mode: GroupingMode
): string => (mode === 'region' ? instance.region_id : instance.department_id) ?? '';

/** Why a grouping, or the group of an instance, is refused. */
export type GroupingRefusal = {
  code?: string;
  error?: string;
  mode?: GroupingMode;
  name?: string;
  limit?: number;
  /** Those still in a group to be deleted, by name. */
  instances?: string[];
};

export const getGroupingRefusal = (error: unknown): GroupingRefusal | undefined =>
  axios.isAxiosError(error) ? (error.response?.data as GroupingRefusal | undefined) : undefined;

const isGroupList = (value: unknown): value is InstanceGroup[] =>
  Array.isArray(value) &&
  value.every((g) => isRecord(g) && typeof g.id === 'string' && typeof g.name === 'string');

const parseGrouping = (value: unknown): InstanceGrouping => {
  if (
    !isRecord(value) ||
    (value.mode !== 'department' && value.mode !== 'region') ||
    !isGroupList(value.departments) ||
    !isGroupList(value.regions) ||
    typeof value.revision !== 'number'
  ) {
    throw new MalformedResponseError('expected how the instances are grouped', PATH);
  }
  return value as InstanceGrouping;
};

export const instanceGroupingApi = {
  get: async (): Promise<InstanceGrouping> =>
    parseGrouping((await apiClient.get<unknown>(PATH)).data),
  /** Replaces both lists: a group left out is deleted. Answers what was saved. */
  update: async (grouping: InstanceGrouping): Promise<InstanceGrouping> =>
    parseGrouping((await apiClient.put<unknown>(PATH, grouping)).data),
};

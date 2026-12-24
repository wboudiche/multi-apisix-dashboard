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
import { isRecord } from '@/utils/list-shape';
import { MalformedResponseError } from '@/utils/response-shape';

import { apiClient } from './client';
import type { InstanceHealth } from './instances';

const OVERVIEW_PATH = '/api/v1/overview';

export type ResourceStats = {
  routes: number;
  services: number;
  upstreams: number;
};

export type OverviewData = {
  total_instances: number;
  active_instances: number;
  /**
   * How many gateways have at least one count missing from `global_stats`, so
   * at least one of those totals understates what the estate holds (#286). A
   * gateway counted here may still have contributed the counts that were
   * readable.
   *
   * Optional, and deliberately not asserted below: a dashboard newer than its
   * backend would otherwise refuse the whole overview over a field that only
   * adds a caveat. Absent, the page says nothing extra - which is what it did
   * before the field existed.
   */
  uncounted_instances?: number;
  global_stats: ResourceStats;
  instance_stats?: ResourceStats;
  current_instance?: InstanceHealth;
  all_instances: InstanceHealth[];
};

const isResourceStats = (value: unknown): value is ResourceStats =>
  isRecord(value) &&
  (['routes', 'services', 'upstreams'] as const).every(
    (field) => typeof value[field] === 'number'
  );

/**
 * One row of the connectivity table, with the fields that table renders.
 *
 * `status` is checked as a string and not against the union it is typed as: a
 * status this dashboard does not know carries its own name into the row, which
 * the operator can still act on. Refusing the body over it would take the whole
 * page away instead, which is worse than the defect it would be reporting.
 * Connected reads green, Unknown grey - not read is not the same as read and
 * unwell (#330) - and anything else red.
 */
const isInstanceHealth = (value: unknown): value is InstanceHealth =>
  isRecord(value) &&
  typeof value.instance_id === 'string' &&
  typeof value.name === 'string' &&
  // type is rendered in the instance-type column, so it must be a string when
  // present. Absent is allowed - an older backend sends none, and the column
  // then shows a dash - so it is not required here.
  (value.type === undefined || typeof value.type === 'string') &&
  typeof value.status === 'string' &&
  typeof value.last_check === 'string' &&
  (value.code === undefined || typeof value.code === 'string') &&
  (value.error === undefined || typeof value.error === 'string');

/**
 * An overview response as an overview, or a failure saying it was not one.
 *
 * The page reads `data.global_stats.routes` and `data.all_instances.map(...)`
 * behind `data?.`, which guards the response being absent and nothing else. A
 * body of another shape — `{"total":0}`, the misrouted answer #165 describes —
 * therefore threw during render: the route has no error component of its own,
 * so it reached the root's and replaced the page with a stack trace.
 *
 * So every field the page renders is checked, down to the values inside the
 * two lists: a number where React is handed one, a string where it is handed
 * text. A check that stopped at "it is an object" would leave the same crash
 * one property along — `{"all_instances":[null]}` reads `inst.name` — and that
 * is the failure mode this whole class of fix keeps moving rather than closing.
 */
export const parseOverview = (value: unknown): OverviewData => {
  if (!isRecord(value)) {
    throw new MalformedResponseError(
      `expected an overview, got ${Array.isArray(value) ? 'a list' : value === null ? 'null' : typeof value}`,
      OVERVIEW_PATH
    );
  }
  for (const field of ['total_instances', 'active_instances'] as const) {
    if (typeof value[field] !== 'number') {
      throw new MalformedResponseError(
        `expected an overview with a numeric ${field}`,
        OVERVIEW_PATH
      );
    }
  }
  // instance_stats and current_instance are not checked: they are the fields
  // the page never renders. The backend does not even fill instance_stats -
  // it is sent as zeroes on every overview - so a rule about it would be a
  // rule about nothing.
  // Narrow, but checked: the docblock above promises that every field the page
  // renders is, and this one is rendered. Absent is allowed - a backend older
  // than this build sends none - anything else must be the number the page
  // puts in a sentence.
  if (
    value.uncounted_instances !== undefined &&
    typeof value.uncounted_instances !== 'number'
  ) {
    throw new MalformedResponseError(
      'expected an overview whose uncounted_instances is a number',
      OVERVIEW_PATH
    );
  }
  if (!isResourceStats(value.global_stats)) {
    throw new MalformedResponseError(
      'expected an overview with global_stats counted',
      OVERVIEW_PATH
    );
  }
  if (!Array.isArray(value.all_instances) || !value.all_instances.every(isInstanceHealth)) {
    throw new MalformedResponseError(
      'expected an overview with a list of instance health records',
      OVERVIEW_PATH
    );
  }
  return value as OverviewData;
};

/**
 * The overview, read through apiClient.
 *
 * The page read it with fetch of its own: no JWT refresh on a 401, no boundary,
 * and a non-2xx left the last numbers on screen with nothing said.
 */
export const overviewApi = {
  get: async (forceRefresh = false): Promise<OverviewData> => {
    const response = await apiClient.get<OverviewData>(OVERVIEW_PATH, {
      params: forceRefresh ? { refresh: 'true' } : undefined,
    });
    return parseOverview(response.data);
  },
};

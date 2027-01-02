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
import { notifications } from '@mantine/notifications';
import type { AxiosInstance } from 'axios';

import { API_UPSTREAMS } from '@/config/constant';
import i18n from '@/config/i18n';
import type { APISIXType } from '@/types/schema/apisix';

import { SERVICE_NONE, UPSTREAM_CUSTOM } from './util';

/**
 * The route form's own fields for "also save it as a reusable upstream"
 * (#478). A custom upstream is written into the route, as APISIX keeps it:
 * it has no id and is not listed under Upstreams. Asked for, the same
 * upstream is created under /upstreams and the route refers to it instead.
 * The `__` prefix keeps them out of every body (rmDoubleUnderscoreKeys).
 */
export type ReusableUpstreamFields = {
  __save_upstream?: boolean;
  __save_upstream_name?: string;
};

type RouteValues = ReusableUpstreamFields & {
  name?: string;
  upstream_id?: string;
  service_id?: string;
};

type RouteBody = Record<string, unknown> & { upstream?: Record<string, unknown> };

/**
 * The upstream to create before the route, and the route body without it,
 * or none when the form does not ask for one: not ticked, not a custom
 * upstream, or a service that provides the upstream. `body` is the route as
 * produceRoute made it, so the upstream is in the shape the gateway takes.
 * It is named after the name given, else after the route.
 */
export const splitReusableUpstream = (
  values: RouteValues,
  body: RouteBody
): { upstream: Record<string, unknown>; route: RouteBody } | undefined => {
  if (!values.__save_upstream || values.upstream_id !== UPSTREAM_CUSTOM) return undefined;
  if (values.service_id && values.service_id !== SERVICE_NONE) return undefined;
  const { upstream, ...route } = body;
  if (!upstream) return undefined;
  const name = values.__save_upstream_name?.trim() || values.name?.trim();
  return { upstream: { ...upstream, ...(name && { name }) }, route };
};

/**
 * Writes a route, creating first the reusable upstream the form asked for.
 * `teamId` names the team the upstream is created in: the route's owner on
 * an edit ('' for none), left out on a create, where the upstream takes the
 * selected team as the route does. If the route is refused, the upstream is
 * deleted again: a failed save leaves nothing behind. `onLeftOver` is told
 * its id when that delete fails too.
 */
export const writeRouteWithUpstream = async <R>(
  req: AxiosInstance,
  values: RouteValues,
  body: RouteBody,
  write: (body: RouteBody) => Promise<R>,
  opts: { teamId?: string; onLeftOver?: (upstreamId: string) => void } = {}
): Promise<{ result: R; upstreamId?: string }> => {
  const split = splitReusableUpstream(values, body);
  if (!split) return { result: await write(body) };
  const headers = opts.teamId === undefined ? undefined : { 'X-Team-ID': opts.teamId };
  const res = await req.post<unknown, APISIXType['RespUpstreamDetail']>(
    API_UPSTREAMS,
    split.upstream,
    { headers }
  );
  const upstreamId = res.data.value.id;
  try {
    return { result: await write({ ...split.route, upstream_id: upstreamId }), upstreamId };
  } catch (err) {
    try {
      await req.delete(`${API_UPSTREAMS}/${upstreamId}`, { headers });
    } catch {
      opts.onLeftOver?.(upstreamId);
    }
    throw err;
  }
};

/** Says which upstream a refused route left behind, for writeRouteWithUpstream. */
export const notifyUpstreamLeftOver = (id: string) =>
  notifications.show({
    color: 'orange',
    autoClose: false,
    message: i18n.t('form.upstreams.saveReusableLeftOver', { id }),
  });

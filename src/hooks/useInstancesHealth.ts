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
import { useQuery } from '@tanstack/react-query';
import { useAtomValue } from 'jotai';

import { instanceApi, type InstanceHealth } from '@/apis/instances';
import { currentUserAtom } from '@/stores/auth';
import { instancesAtom } from '@/stores/instance';

/** How often every gateway the user is allowed to see is probed again. */
const HEALTH_POLL_INTERVAL_MS = 30_000;

/**
 * The health of every instance, by id. The header reads it all the time; every
 * other reader, the instances page included, shares its one request through
 * the query key: one read every 30 s, never two at once. A read that fails
 * keeps the last answer, with `isError` set.
 *
 * Health is polled rather than pushed, so it belongs to the data layer like
 * every other server read.
 */
export const useInstancesHealth = () => {
  const currentUser = useAtomValue(currentUserAtom);
  const instances = useAtomValue(instancesAtom);

  // Identity of the list rather than the array, which is a new reference on
  // every load even when nothing changed.
  const instanceIds = instances
    .map((inst) => inst.id)
    .sort()
    .join(',');

  return useQuery({
    // Scoped to the user: the endpoint answers within the caller's own
    // assignments, so a cached map must not outlive the session that read it.
    //
    // Keyed by the list too, because `enabled` only gates the first run. The
    // instances page writes the same atom this reads, so registering a gateway
    // there used to leave its dot grey on "Checking…" until the timer next came
    // round, and deleting one left the removed id in the map.
    queryKey: ['instance-health', currentUser?.id, instanceIds],
    queryFn: async () => {
      const healthData = await instanceApi.listHealth();
      return Object.fromEntries(
        healthData.map((h) => [h.instance_id, h])
      ) as Record<string, InstanceHealth>;
    },
    // Not read without an account: signing out renders the page once more,
    // outside the app shell, before the login page replaces it, and a read made
    // then went out with no token. Its 401 ended the session, and ending it
    // reloads the tab.
    enabled: !!currentUser && instances.length > 0,
    // While a new list is read, the last answer stands in for it, so the rows
    // already there keep their state and a cluster left open stays open. Never
    // the answer read for another account.
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[1] === currentUser?.id ? previous : undefined,
    refetchInterval: HEALTH_POLL_INTERVAL_MS,
    // Health is supplemental: a failed probe leaves the dots on "Checking…"
    // rather than interrupting whatever the operator is doing.
    retry: false,
  });
};

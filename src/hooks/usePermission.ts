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
import { atom, useAtomValue } from 'jotai';

import { canRoleWrite, type ResourceType } from '@/config/resource-permissions';
import { currentUserAtom, userInstancesAtom } from '@/stores/auth';
import { currentInstanceIdAtom } from '@/stores/instance';
import { ownTeamsAtom, sentTeamIdAtom } from '@/stores/team';

export type Role = 'super_admin' | 'instance_admin' | 'developer' | 'viewer';

// Resources that developer role can access (from backend RolePermissions)
// What a developer works on: their team's own objects, plus the landing page.
//
// Not plugin_metadata. The backend has never granted it to this role
// (models.RolePermissions), so listing it here put an entry in the sidebar
// that led to a page which could only refuse — and refuse with "ask an admin",
// which was the one piece of advice that was actually right there. Reaching it
// by URL still explains itself; it is no longer offered (#172).
const DEVELOPER_RESOURCES = new Set([
  '/routes', '/services', '/upstreams', '/consumers', '/consumer_groups',
  '/stream_routes', '/overview', '/nodes',
]);

// Resources that require super_admin
const SUPER_ADMIN_ONLY = new Set(['/users', '/instances', '/teams', '/instances/:id/nodes']);

// Resources an admin of the current instance reaches too: settings holds the
// OIDC clients of that instance next to what only a super admin may change.
const ADMIN_ONLY = new Set(['/settings']);

export type Permissions = {
  role: Role | undefined;
  isViewer: boolean;
  isAdmin: boolean;
  isSuperAdmin: boolean;
  canCreate: boolean;
  canEdit: boolean;
  canDelete: boolean;
  canAccessRoute: (path: string) => boolean;
  /**
   * Whether this account may write a given resource type, by the APISIX path
   * segment the backend keys on.
   *
   * canEdit answers for the account; this answers for the account and the
   * thing. They differ for any role that reads some resources and writes
   * others - a developer holds routes and services but not ssls or
   * global_rules - and a page that asks the first question about the second
   * offers an edit the proxy refuses with a 403 (#270).
   */
  canWriteResource: (resourceType: ResourceType) => boolean;
  /**
   * Whether this account may change a resource a team owns, given the
   * `__team_id` the proxy put on it: an admin any; a developer or a viewer
   * only one of the teams they are a developer in (#394). Not
   * known, or no team: no.
   */
  canWriteOwner: (teamId: string | undefined) => boolean;
};

const effectiveRoleAtom = atom<Role | undefined>((get) => {
  const user = get(currentUserAtom);

  // super_admin is a global role that should never be downgraded by instance-level assignments
  // Early return avoids subscribing to instance atoms unnecessarily
  if (user?.role === 'super_admin') return 'super_admin';

  const instanceId = get(currentInstanceIdAtom);
  const userInstances = get(userInstancesAtom);

  const instanceRole = userInstances.find(
    (ui) => ui.instance_id === instanceId
  )?.role;

  // Not yet known is not a role. Every account but a super_admin carries ''
  // as its global role, and its instance assignments only land once the
  // header has fetched them, so until then there is nothing to go on. '' made
  // canWrite true, which offered a viewer the write controls of the page they
  // had reached until that request answered (#181) — while canAccessRoute,
  // reading the same value, refused them every link. undefined fails closed
  // on both: an admin sees the controls a moment late, rather than a viewer
  // seeing them a moment early.
  return (instanceRole || user?.role || undefined) as Role | undefined;
});

export const permissionsAtom = atom<Permissions>((get) => {
  const role = get(effectiveRoleAtom);
  const isViewer = role === 'viewer';
  const isSuperAdmin = role === 'super_admin';
  const isAdmin = isSuperAdmin || role === 'instance_admin';
  const canWrite = role !== undefined && !isViewer;

  const own = get(ownTeamsAtom)[get(currentInstanceIdAtom)];
  const writable = own ? own.ids.filter((id) => own.roles[id] === 'developer') : [];
  // The team a create would go to, when one is picked: one they only view
  // takes the create button away, as the proxy would refuse it
  // (team_read_only). None picked is left as it was - a developer with
  // several developer teams is asked to choose by the proxy (#376).
  const sent = get(sentTeamIdAtom);
  const canCreate = isAdmin || (canWrite && (!sent || writable.includes(sent)));
  const canWriteOwner = (teamId: string | undefined) =>
    isAdmin || (!!teamId && writable.includes(teamId));

  const canAccessRoute = (path: string) => {
    if (!role) return false;
    if (isSuperAdmin) return true;
    if (SUPER_ADMIN_ONLY.has(path)) return false;
    if (ADMIN_ONLY.has(path)) return isAdmin;
    if (role === 'developer' && !DEVELOPER_RESOURCES.has(path)) return false;
    return true;
  };

  return {
    role,
    isViewer,
    isAdmin,
    isSuperAdmin,
    canCreate,
    canEdit: canWrite,
    canDelete: canWrite,
    canAccessRoute,
    canWriteResource: (resourceType: ResourceType) => canRoleWrite(role, resourceType),
    canWriteOwner,
  };
});

export const usePermission = (): Permissions => {
  return useAtomValue(permissionsAtom);
};

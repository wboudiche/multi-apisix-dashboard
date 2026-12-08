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
import { useAtomValue } from 'jotai';
import { useTranslation } from 'react-i18next';

import { deploymentOf } from '@/apis/instances';
import { RouteAnchor } from '@/components/Btn';
import { usePermission } from '@/hooks/usePermission';
import { instancesAtom } from '@/stores/instance';

/**
 * The way to where the nodes of a cluster are declared, for those who may
 * declare them. None for a gateway on its own, which has no nodes (clusters
 * spec §3.3).
 */
export const ManageNodesLink = ({ instanceId }: { instanceId: string }) => {
  const { t } = useTranslation();
  const { isSuperAdmin } = usePermission();
  const instance = useAtomValue(instancesAtom).find((i) => i.id === instanceId);

  if (!isSuperAdmin || !instance || deploymentOf(instance) === 'standard') return null;
  return (
    <RouteAnchor size="sm" to="/instances/$id/nodes" params={{ id: instanceId }}>
      {t('nodes.instance.manageNodes')}
    </RouteAnchor>
  );
};

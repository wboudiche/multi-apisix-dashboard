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
import type { TFunction } from 'i18next';

import type { ClusterReason } from '@/apis/cluster';

/**
 * Why a cluster is critical or degraded, in the reader's language. The
 * backend sends a code (cluster_reason); a code this build does not know
 * gives no reason rather than a guess.
 */
export const clusterReasonLabel = (
  t: TFunction,
  reason?: ClusterReason | string
): string | undefined => {
  switch (reason) {
    case 'no_traffic':
      return t('nodes.clusterReason.noTraffic');
    case 'node_down':
      return t('nodes.clusterReason.nodeDown');
    case 'drift':
      return t('nodes.clusterReason.drift');
    case 'dns_failed':
      return t('nodes.clusterReason.dnsFailed');
    case 'dns_empty':
      return t('nodes.clusterReason.dnsEmpty');
    default:
      return undefined;
  }
};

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

/** The names the Kubernetes guide (deploy/kubernetes) gives to the nodes. */
export const NODE_DNS_EXAMPLES = {
  standardCluster: 'apisix-cluster-nodes.apisix.svc.cluster.local:9090',
  decoupled: 'apisix-dp-nodes.apisix.svc.cluster.local:9090',
} as const;

/**
 * Why what was typed is not the DNS name and port nodes are found from, or null
 * when it looks like one. The backend has the last word.
 */
export const nodeDnsError = (
  t: TFunction,
  value: string,
  example: string = NODE_DNS_EXAMPLES.standardCluster
): string | null => {
  const [, host, port] = /^([a-z0-9._-]+):(\d{1,5})$/i.exec(value.trim()) ?? [];
  if (!value.trim()) return t('form.error.required');
  // An address is no name: that node is to be entered by hand.
  const valid = host && !/^[\d.]+$/.test(host) && Number(port) >= 1 && Number(port) <= 65535;
  return valid ? null : t('instances.nodeDnsInvalid', { example });
};

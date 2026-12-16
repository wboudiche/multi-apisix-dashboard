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

import { deploymentOf } from '@/apis/instances';

/**
 * What kind of deployment an instance is, in words: the same on the instance
 * list and the overview. A dash for an answer that does not say, from an older
 * backend.
 */
export const deploymentLabel = (
  t: TFunction,
  instance: Parameters<typeof deploymentOf>[0]
): string => {
  switch (deploymentOf(instance)) {
    case 'standard':
      return t('overview.typeStandard');
    case 'standardCluster':
      return t('overview.typeStandardCluster');
    case 'decoupled':
      return t('overview.typeDecoupledCluster');
    default:
      return '—';
  }
};

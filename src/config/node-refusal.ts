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

import { getNodeConflict, NODE_CONFLICT } from '@/apis/nodes';
import { describeError } from '@/utils/api-error';

/**
 * Why a node could not be saved, in the reader's language when the backend
 * names the reason by a code.
 */
export const nodeRefusal = (t: TFunction, error: unknown, fallback: string): string => {
  const conflict = getNodeConflict(error);
  switch (conflict?.code) {
    case NODE_CONFLICT.duplicateName:
      return t('nodes.conflicts.duplicateName', { name: conflict.conflicting_node });
    case NODE_CONFLICT.duplicateURL:
      return t('nodes.conflicts.duplicateUrl', { name: conflict.conflicting_node });
    case NODE_CONFLICT.adminApiInUse:
      return t('nodes.conflicts.adminApiInUse', { name: conflict.conflicting_instance });
    case NODE_CONFLICT.differentConfiguration:
      return t('nodes.conflicts.differentConfiguration');
    case NODE_CONFLICT.limitReached:
      return t('nodes.conflicts.limitReached');
    case NODE_CONFLICT.fromDNS:
      return t('nodes.conflicts.fromDns');
    default:
      return describeError(error, fallback);
  }
};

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
import { describe, expect, it } from 'vitest';

import { nodeDnsError } from './node-dns';

const t = ((key: string) => key) as unknown as TFunction;

describe('nodeDnsError', () => {
  it.each(['apisix-dp.apisix.svc.cluster.local:9090', 'dp:1', ' dp.test:65535 ', 'my_dp:9090'])(
    'takes %s',
    (value) => {
      expect(nodeDnsError(t, value)).toBeNull();
    }
  );

  it.each(['dp', 'dp:', ':9090', 'dp:0', 'dp:65536', 'http://dp:9090', 'dp:9090/v1', '10.0.0.1:9090'])(
    'refuses %s',
    (value) => {
      expect(nodeDnsError(t, value)).toBe('instances.nodeDnsInvalid');
    }
  );

  it('asks for one', () => {
    expect(nodeDnsError(t, '  ')).toBe('form.error.required');
  });
});

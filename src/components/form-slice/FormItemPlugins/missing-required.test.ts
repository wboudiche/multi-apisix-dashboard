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
import { describe, expect, it } from 'vitest';

import { missingRequired } from './missing-required';

// key-auth's consumer_schema, as the gateway serves it.
const keyAuth = { properties: { key: { type: 'string' } }, required: ['key'] };

describe('missingRequired', () => {
  it('names a required field left out or empty', () => {
    expect(missingRequired(keyAuth, {})).toEqual(['key']);
    expect(missingRequired(keyAuth, { key: '' })).toEqual(['key']);
    expect(missingRequired(keyAuth, { key: '   ' })).toEqual(['key']);
    expect(missingRequired(keyAuth, { key: null })).toEqual(['key']);
  });

  it('finds nothing missing once it is filled', () => {
    expect(missingRequired(keyAuth, { key: 'k1' })).toEqual([]);
    expect(missingRequired({ required: ['count'] }, { count: 0 })).toEqual([]);
    expect(missingRequired({ required: ['on'] }, { on: false })).toEqual([]);
  });

  it('leaves out a required field the gateway fills in by default', () => {
    const limitReq = {
      properties: { rate: {}, burst: {}, key: { default: 'remote_addr' } },
      required: ['rate', 'burst', 'key'],
    };
    expect(missingRequired(limitReq, { rate: 1 })).toEqual(['burst']);
  });

  it('asks nothing of a schema that requires nothing', () => {
    expect(missingRequired(undefined, {})).toEqual([]);
    expect(missingRequired({ properties: {} }, {})).toEqual([]);
  });
});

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
import { createStore } from 'jotai';
import { describe, expect, it } from 'vitest';

import { draftKeyOf, readDraft, saveDraft } from '@/utils/form-draft';

import { logoutActionAtom } from './auth';

describe('logoutActionAtom', () => {
  it('leaves no draft for the next account on this tab (#461)', () => {
    const key = draftKeyOf('route', 'u1', 'i1');
    saveDraft(key, { name: 'r' });
    localStorage.setItem('apisix-route-draft', '{"name":"old"}');
    createStore().set(logoutActionAtom);
    expect(readDraft(key)).toBeUndefined();
    expect(localStorage.getItem('apisix-route-draft')).toBeNull();
  });
});

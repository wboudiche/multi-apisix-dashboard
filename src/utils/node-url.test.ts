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

import { nodeUrlError, sameAddress } from './node-url';

const t = ((key: string) => key) as unknown as TFunction;

describe('nodeUrlError', () => {
  it.each([
    [undefined, null],
    ['', null],
    ['http://10.0.0.1:9180', null],
    ['https://gw1.example.com/admin', null],
    ['gw1:9180', 'form.error.invalidUrl'],
    ['not an address', 'form.error.invalidUrl'],
    ['ftp://gw1', 'form.error.invalidUrl'],
    ['http://user:secret@gw1:9180', 'nodes.form.noCredentialsInUrl'],
  ])('judges %s', (value, error) => {
    expect(nodeUrlError(t, value)).toBe(error);
  });
});

describe('sameAddress', () => {
  it('ignores case, spaces around and a trailing slash', () => {
    expect(sameAddress('http://GW1:9180/', ' http://gw1:9180')).toBe(true);
  });

  it('tells two addresses apart', () => {
    expect(sameAddress('http://gw1:9180', 'http://gw1:9181')).toBe(false);
  });

  it('does not call two missing ones the same', () => {
    expect(sameAddress(undefined, '')).toBe(false);
  });
});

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

import { RoutePutSchema } from './schema';

describe('RoutePutSchema', () => {
  const stamps = { create_time: 1, update_time: 1 };
  const route = { id: 'r1', uri: '/x', upstream_id: 'u1', ...stamps };

  it('refuses an edit that clears the name, as the add page does (#499)', () => {
    for (const name of [undefined, '']) {
      const result = RoutePutSchema.safeParse({ ...route, name });
      expect(result.success).toBe(false);
      expect(result.error?.issues.map((i) => [i.path.join('.'), i.message])).toContainEqual([
        'name',
        'form.validation.nameRequired',
      ]);
    }
  });

  it('takes a route that has a name', () => {
    expect(RoutePutSchema.safeParse({ ...route, name: 'r' }).success).toBe(true);
  });

  it('still takes a route matching on uris, or with no upstream', () => {
    expect(RoutePutSchema.safeParse({ id: 'r1', name: 'r', uris: ['/a', '/b'], ...stamps }).success).toBe(true);
  });
});

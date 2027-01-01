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
import type { Page } from '@playwright/test';

/**
 * The drafts of the add pages, as a test reads them (#461): in sessionStorage,
 * under `draft:<user>:<instance>:<name>` (draftKeyOf, src/utils/form-draft.ts).
 * A test names one by its last part - `route`, `service`, `upstream`,
 * `route:service:<id>` - whatever account and instance wrote it.
 */

/** The draft `name` the page holds, as stored, or null. */
export const storedDraft = (page: Page, name: string): Promise<string | null> =>
  page.evaluate((n) => {
    for (let i = 0; i < sessionStorage.length; i++) {
      const key = sessionStorage.key(i);
      if (key?.startsWith('draft:') && key.split(':').slice(3).join(':') === n) {
        return sessionStorage.getItem(key);
      }
    }
    return null;
  }, name);

/** Removes the draft `name`, for a page that starts from its defaults. */
export const dropDraft = (page: Page, name: string): Promise<void> =>
  page.evaluate((n) => {
    try {
      const keys = Array.from({ length: sessionStorage.length }, (_, i) => sessionStorage.key(i));
      for (const key of keys) {
        if (key?.startsWith('draft:') && key.split(':').slice(3).join(':') === n) {
          sessionStorage.removeItem(key);
        }
      }
    } catch {
      // A page with no storage yet (about:blank) holds no draft.
    }
  }, name);

/**
 * Stores `value` as the draft `name` of the account signed in on the page,
 * on the instance it has selected: where the page will look for it.
 */
export const plantDraft = (page: Page, name: string, value: string): Promise<void> =>
  page.evaluate(
    ([n, v]) => {
      const user = JSON.parse(localStorage.getItem('auth:user') ?? 'null') as { id?: string } | null;
      const instance = localStorage.getItem('instance:current_id') ?? '';
      sessionStorage.setItem(`draft:${user?.id ?? ''}:${instance}:${n}`, v);
    },
    [name, value] as const
  );

/** Whether a route draft the page holds, of any page, holds `text`. */
export const routeDraftHolds = (page: Page, text: string): Promise<boolean> =>
  page.evaluate(
    (t) =>
      Object.keys(sessionStorage).some(
        (k) =>
          k.startsWith('draft:') &&
          k.split(':').slice(3).join(':').startsWith('route') &&
          (sessionStorage.getItem(k) ?? '').includes(t)
      ),
    text
  );

/** Removes every route draft the page holds, of any page. */
export const dropRouteDrafts = (page: Page): Promise<void> =>
  page.evaluate(() =>
    Object.keys(sessionStorage)
      .filter((k) => k.startsWith('draft:') && k.split(':').slice(3).join(':').startsWith('route'))
      .forEach((k) => sessionStorage.removeItem(k))
  );

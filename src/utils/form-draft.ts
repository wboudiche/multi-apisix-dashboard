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

/**
 * Form drafts: the add pages of routes, services and upstreams keep an
 * unsaved form so that a reload does not lose it, and the quick route page
 * hands its answers to the route add page the same way (#461).
 *
 * - In sessionStorage: a draft lasts as long as the tab, not on the disk
 *   after it, and no other tab reads it.
 * - Under a key of the account and the instance (draftKeyOf): a draft one
 *   account started is never offered to another, nor on another instance.
 * - Without the secrets its values held (withoutSecrets), at any depth.
 * - All gone at sign-out (clearDrafts).
 *
 * Every read and write is wrapped: with no storage, a page simply starts
 * from its defaults.
 */

const DRAFT_PREFIX = 'draft:';

/**
 * The keys of the drafts kept before #461, in localStorage, for every
 * account and instance alike. Removed at start and at sign-out: they may
 * still hold secrets.
 */
const isLegacyDraftKey = (key: string) => key.startsWith('apisix-') && key.includes('-draft');

/** The storage key of the draft `name` of an account on an instance. */
export const draftKeyOf = (name: string, userId: string, instanceId: string): string =>
  `${DRAFT_PREFIX}${userId}:${instanceId}:${name}`;

/**
 * The fields whose value is a secret, by name: a plugin's client_secret,
 * openid-connect's session.secret and client_rsa_private_key, jwt-auth's
 * secret and private_key, hmac-auth's secret_key, basic-auth's password, an
 * upstream's tls.client_key, an Authorization or API key header...
 */
const SECRET_FIELD =
  /(secret|password|passphrase|private_key|^client_key$|^token$|_token$|api[_-]?key|^authorization$)/i;

/**
 * Where a field called `key` is a secret: a certificate's, key-auth's and
 * csrf's. Elsewhere it is not one (limit-count's `key` is what it counts by).
 */
const KEY_IS_SECRET_UNDER = new Set(['tls', 'key-auth', 'csrf']);

const isSecretField = (name: string, parent: string | undefined) =>
  SECRET_FIELD.test(name) || (name === 'key' && parent !== undefined && KEY_IS_SECRET_UNDER.has(parent));

const strip = (value: unknown, parent: string | undefined): unknown => {
  if (Array.isArray(value)) return value.map((item) => strip(item, parent));
  if (!value || typeof value !== 'object') return value;
  const kept: Record<string, unknown> = {};
  for (const [name, inner] of Object.entries(value as Record<string, unknown>)) {
    if (isSecretField(name, parent)) continue;
    kept[name] = strip(inner, name);
  }
  return kept;
};

/**
 * Form values as a draft may keep them: without any field whose name says it
 * holds a secret, at any depth. A secret filled in from Keycloak, or typed,
 * has no business outliving the page in the browser's storage: the form asks
 * for it again. The values given are not changed.
 */
export const withoutSecrets = <T extends object>(values: T): T =>
  strip(values, undefined) as T;

/** Keeps values as the draft under key, without their secrets. */
export const saveDraft = (key: string, values: object): void => {
  try {
    sessionStorage.setItem(key, JSON.stringify(withoutSecrets(values)));
  } catch {
    // No storage, or values that do not serialize: no draft.
  }
};

/** The draft under key, if there is one that reads. */
export const readDraft = <T>(key: string): T | undefined => {
  try {
    const saved = sessionStorage.getItem(key);
    return saved ? (JSON.parse(saved) as T) : undefined;
  } catch {
    return undefined;
  }
};

export const hasDraft = (key: string): boolean => {
  try {
    return Boolean(sessionStorage.getItem(key));
  } catch {
    return false;
  }
};

export const removeDraft = (key: string): void => {
  try {
    sessionStorage.removeItem(key);
  } catch {
    // No storage: nothing to remove.
  }
};

const keysOf = (storage: Storage): string[] =>
  Array.from({ length: storage.length }, (_, i) => storage.key(i)).filter(
    (key): key is string => key !== null
  );

/** Removes the drafts kept before #461, from localStorage. */
export const clearLegacyDrafts = (): void => {
  try {
    keysOf(localStorage).filter(isLegacyDraftKey).forEach((key) => localStorage.removeItem(key));
  } catch {
    // No storage: nothing to remove.
  }
};

/** Removes every draft, of every account: at sign-out. */
export const clearDrafts = (): void => {
  try {
    keysOf(sessionStorage)
      .filter((key) => key.startsWith(DRAFT_PREFIX))
      .forEach((key) => sessionStorage.removeItem(key));
  } catch {
    // No storage: nothing to remove.
  }
  clearLegacyDrafts();
};

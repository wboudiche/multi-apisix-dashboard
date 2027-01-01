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
import { beforeEach, describe, expect, it } from 'vitest';

import {
  clearDrafts,
  clearLegacyDrafts,
  draftKeyOf,
  hasDraft,
  readDraft,
  removeDraft,
  saveDraft,
  withoutSecrets,
} from './form-draft';

describe('withoutSecrets', () => {
  it('drops every secret a plugin carries, at any depth, and keeps the rest', () => {
    const values = {
      name: 'r',
      plugins: {
        'openid-connect': {
          client_id: 'a',
          client_secret: 's1',
          client_rsa_private_key: 'pk',
          session: { secret: 's2', cookie: { lifetime: 3600 } },
          discovery: 'd',
          token_endpoint_auth_method: 'client_secret_basic',
        },
        'jwt-auth': { key: 'user-key', secret: 's3', private_key: 'pk2', algorithm: 'RS256' },
        'hmac-auth': { key_id: 'k', secret_key: 's4' },
        'basic-auth': { username: 'u', password: 'p' },
        'key-auth': { key: 'k1', header: 'apikey' },
        csrf: { key: 'k2', expires: 7200 },
        'limit-count': { count: 1, time_window: 60, key: 'remote_addr' },
        'proxy-rewrite': {
          headers: { set: { Authorization: 'Bearer t', 'X-API-Key': 'k3', 'X-Other': 'v' } },
        },
      },
    };
    expect(withoutSecrets(values)).toEqual({
      name: 'r',
      plugins: {
        'openid-connect': {
          client_id: 'a',
          session: { cookie: { lifetime: 3600 } },
          discovery: 'd',
          token_endpoint_auth_method: 'client_secret_basic',
        },
        'jwt-auth': { key: 'user-key', algorithm: 'RS256' },
        'hmac-auth': { key_id: 'k' },
        'basic-auth': { username: 'u' },
        'key-auth': { header: 'apikey' },
        csrf: { expires: 7200 },
        'limit-count': { count: 1, time_window: 60, key: 'remote_addr' },
        'proxy-rewrite': { headers: { set: { 'X-Other': 'v' } } },
      },
    });
    // The form's own values are left alone.
    expect(values.plugins['openid-connect'].client_secret).toBe('s1');
  });

  it('drops the key of an upstream’s client certificate, inline or not', () => {
    const tls = { client_cert: 'cert', client_key: 'k', verify: true };
    expect(withoutSecrets({ name: 'u', tls })).toEqual({
      name: 'u',
      tls: { client_cert: 'cert', verify: true },
    });
    expect(withoutSecrets({ upstream: { nodes: [{ host: 'a', port: 80 }], tls } })).toEqual({
      upstream: { nodes: [{ host: 'a', port: 80 }], tls: { client_cert: 'cert', verify: true } },
    });
    expect(withoutSecrets({ tls: { key: 'k', cert: 'c' } })).toEqual({ tls: { cert: 'c' } });
  });

  it('goes through arrays, and leaves other values as they are', () => {
    expect(withoutSecrets({ rules: [{ password: 'p', n: 1 }, 'x', null] })).toEqual({
      rules: [{ n: 1 }, 'x', null],
    });
    expect(withoutSecrets({ name: 'r', plugins: null })).toEqual({ name: 'r', plugins: null });
  });
});

describe('drafts', () => {
  beforeEach(() => {
    sessionStorage.clear();
    localStorage.clear();
  });

  it('are kept without their secrets, in sessionStorage', () => {
    const key = draftKeyOf('route', 'u1', 'i1');
    saveDraft(key, { name: 'r', plugins: { 'basic-auth': { username: 'u', password: 'p' } } });
    expect(hasDraft(key)).toBe(true);
    expect(sessionStorage.getItem(key)).not.toContain('"p"');
    expect(readDraft(key)).toEqual({ name: 'r', plugins: { 'basic-auth': { username: 'u' } } });
    expect(localStorage.length).toBe(0);
    removeDraft(key);
    expect(hasDraft(key)).toBe(false);
  });

  it('are the account’s and the instance’s', () => {
    saveDraft(draftKeyOf('route', 'u1', 'i1'), { name: 'mine' });
    expect(readDraft(draftKeyOf('route', 'u2', 'i1'))).toBeUndefined();
    expect(readDraft(draftKeyOf('route', 'u1', 'i2'))).toBeUndefined();
  });

  it('are all gone at sign-out, those kept before #461 included', () => {
    saveDraft(draftKeyOf('route', 'u1', 'i1'), { name: 'a' });
    saveDraft(draftKeyOf('service', 'u2', 'i2'), { name: 'b' });
    sessionStorage.setItem('unrelated', 'kept');
    localStorage.setItem('apisix-route-draft', '{"plugins":{"x":{"secret":"s"}}}');
    localStorage.setItem('apisix-route-draft:service:s1', '{}');
    localStorage.setItem('auth:access_token', 'token');
    clearDrafts();
    expect(sessionStorage.length).toBe(1);
    expect(sessionStorage.getItem('unrelated')).toBe('kept');
    expect(localStorage.getItem('apisix-route-draft')).toBeNull();
    expect(localStorage.getItem('apisix-route-draft:service:s1')).toBeNull();
    expect(localStorage.getItem('auth:access_token')).toBe('token');
  });

  it('kept before #461 are removed at start', () => {
    localStorage.setItem('apisix-upstream-draft', '{}');
    localStorage.setItem('instance:current_id', 'i1');
    clearLegacyDrafts();
    expect(localStorage.getItem('apisix-upstream-draft')).toBeNull();
    expect(localStorage.getItem('instance:current_id')).toBe('i1');
  });

  it('that do not read are none', () => {
    sessionStorage.setItem(draftKeyOf('route', 'u1', 'i1'), '{not json');
    expect(readDraft(draftKeyOf('route', 'u1', 'i1'))).toBeUndefined();
  });
});

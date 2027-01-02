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
import type { AxiosInstance } from 'axios';
import { describe, expect, it, vi } from 'vitest';

import { splitReusableUpstream, writeRouteWithUpstream } from './reusable-upstream';

const upstream = { type: 'roundrobin', nodes: [{ host: '10.0.0.1', port: 80, weight: 1 }] };
const body = { name: 'orders', uri: '/orders', upstream };
const asked = { name: 'orders', upstream_id: 'custom', __save_upstream: true };

const fakeReq = (opts: { deleteFails?: boolean } = {}) => {
  const post = vi.fn().mockResolvedValue({ data: { value: { id: 'u-new' } } });
  const del = opts.deleteFails
    ? vi.fn().mockRejectedValue(new Error('down'))
    : vi.fn().mockResolvedValue({});
  return { req: { post, delete: del } as unknown as AxiosInstance, post, del };
};

describe('splitReusableUpstream', () => {
  it('takes the inline upstream out of the route, named after the route', () => {
    expect(splitReusableUpstream(asked, body)).toEqual({
      upstream: { ...upstream, name: 'orders' },
      route: { name: 'orders', uri: '/orders' },
    });
  });

  it('uses the name given for the upstream', () => {
    const split = splitReusableUpstream({ ...asked, __save_upstream_name: ' orders-backend ' }, body);
    expect(split?.upstream.name).toBe('orders-backend');
  });

  it('keeps the upstream in the route when not asked', () => {
    expect(splitReusableUpstream({ ...asked, __save_upstream: false }, body)).toBeUndefined();
    expect(splitReusableUpstream({ name: 'orders', upstream_id: 'custom' }, body)).toBeUndefined();
  });

  it('asks nothing once another upstream source is chosen', () => {
    expect(splitReusableUpstream({ ...asked, upstream_id: 'u1' }, body)).toBeUndefined();
    expect(splitReusableUpstream({ ...asked, service_id: 's1' }, body)).toBeUndefined();
  });
});

describe('writeRouteWithUpstream', () => {
  it('writes the route as it is when no upstream is asked', async () => {
    const { req, post } = fakeReq();
    const write = vi.fn().mockResolvedValue('ok');
    const out = await writeRouteWithUpstream(req, { name: 'orders' }, body, write);
    expect(out).toEqual({ result: 'ok' });
    expect(write).toHaveBeenCalledWith(body);
    expect(post).not.toHaveBeenCalled();
  });

  it('creates the upstream, then the route that refers to it', async () => {
    const { req, post } = fakeReq();
    const write = vi.fn().mockResolvedValue('ok');
    const out = await writeRouteWithUpstream(req, asked, body, write);
    expect(post).toHaveBeenCalledWith('/upstreams', { ...upstream, name: 'orders' }, { headers: undefined });
    expect(write).toHaveBeenCalledWith({ name: 'orders', uri: '/orders', upstream_id: 'u-new' });
    expect(out).toEqual({ result: 'ok', upstreamId: 'u-new' });
  });

  it("creates it in the team it is told, the route's on an edit", async () => {
    const { req, post } = fakeReq();
    await writeRouteWithUpstream(req, asked, body, vi.fn().mockResolvedValue('ok'), { teamId: 't1' });
    expect(post.mock.calls[0][2]).toEqual({ headers: { 'X-Team-ID': 't1' } });
  });

  it('deletes the upstream again when the route is refused', async () => {
    const { req, del } = fakeReq();
    const refused = new Error('403');
    const leftOver = vi.fn();
    await expect(
      writeRouteWithUpstream(req, asked, body, vi.fn().mockRejectedValue(refused), {
        teamId: 't1',
        onLeftOver: leftOver,
      })
    ).rejects.toBe(refused);
    expect(del).toHaveBeenCalledWith('/upstreams/u-new', { headers: { 'X-Team-ID': 't1' } });
    expect(leftOver).not.toHaveBeenCalled();
  });

  it('says which upstream is left when that delete fails too', async () => {
    const { req } = fakeReq({ deleteFails: true });
    const leftOver = vi.fn();
    await expect(
      writeRouteWithUpstream(req, asked, body, vi.fn().mockRejectedValue(new Error('403')), {
        onLeftOver: leftOver,
      })
    ).rejects.toThrow('403');
    expect(leftOver).toHaveBeenCalledWith('u-new');
  });

  it('writes no route when the upstream is refused', async () => {
    const { req, post } = fakeReq();
    post.mockRejectedValueOnce(new Error('400'));
    const write = vi.fn();
    await expect(writeRouteWithUpstream(req, asked, body, write)).rejects.toThrow('400');
    expect(write).not.toHaveBeenCalled();
  });
});

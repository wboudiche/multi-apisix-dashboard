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

import { SKIP_INTERCEPTOR_HEADER } from '@/config/constant';
import { req } from '@/config/req';

export type RouteTestTarget = {
  type: 'instance' | 'node' | 'all_nodes';
  node_id?: string;
};

export type RouteTestResultItem = {
  /** All nodes when none of them could be tested: a node has its own entry. */
  target: 'instance' | 'node' | 'all_nodes';
  node_id?: string;
  node_name?: string;
  // Each left out when empty, as the backend writes them (omitempty): a request
  // that got no answer has no status, and one that took 0 ms no duration.
  status?: number;
  status_text?: string;
  headers?: Record<string, string>;
  body?: string;
  duration_ms?: number;
  /** The error itself. On a node it quotes its address: the super admin's only. */
  error?: string;
  /** Why there was no answer, for every role. */
  error_code?: string;
  skipped_reason?: string;
};

export type RouteTestMultiResponse = {
  results: RouteTestResultItem[];
};

export type RouteTestRequest = {
  /**
   * The route being tested. Required by the backend: the endpoint used to take
   * any path and send it through the gateway, so a developer could aim a
   * request at a route of another team's that they cannot even see (#311).
   */
  route_id: string;
  method: string;
  path: string;
  headers?: Record<string, string>;
  body?: string;
  query?: Record<string, string>;
  target?: RouteTestTarget;
};

export type RouteTestResponse = {
  status: number;
  status_text: string;
  headers: Record<string, string[]>;
  body: string;
  duration_ms: number;
};

export const testRoute = async (data: RouteTestRequest): Promise<RouteTestResponse> => {
  const response = await req.post<RouteTestResponse>('/test-route', data, {
    baseURL: '/api/v1',
    // The drawer says a 429 in the operator's language; without this the
    // interceptor also toasts the backend's English sentence beside it (#331).
    headers: { [SKIP_INTERCEPTOR_HEADER]: ['429'] },
  });
  return response.data;
};

export const testRouteMulti = async (data: RouteTestRequest): Promise<RouteTestMultiResponse> => {
  const response = await req.post<RouteTestMultiResponse>('/test-route', data, {
    baseURL: '/api/v1',
    headers: { [SKIP_INTERCEPTOR_HEADER]: ['429'] },
  });
  return response.data;
};

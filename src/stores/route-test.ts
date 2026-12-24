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
import { atom } from 'jotai';

import type { RouteTestTarget } from '@/apis/route-test';

/**
 * A target the next route test opens on, set from elsewhere: the Nodes
 * drawer's "Test propagation" sends the operator to the route list with
 * all nodes preselected. It applies to a test on the same instance only, and
 * the route test drawer drops it when it closes, so it serves one test.
 */
export type RouteTestPreset = {
  instanceId: string;
  target: RouteTestTarget;
};

export const routeTestPresetAtom = atom<RouteTestPreset | null>(null);

/** The target a test on instanceId opens on: the preset's, if it is for it. */
export const presetTargetFor = (
  preset: RouteTestPreset | null,
  instanceId: string
): RouteTestTarget | null => (preset && preset.instanceId === instanceId ? preset.target : null);

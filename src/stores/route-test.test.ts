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

import { presetTargetFor } from './route-test';

describe('presetTargetFor', () => {
  const preset = { instanceId: 'cp-1', target: { type: 'all_nodes' as const } };

  it('opens a test on the preset instance on the preset target', () => {
    expect(presetTargetFor(preset, 'cp-1')).toEqual({ type: 'all_nodes' });
  });

  it('leaves a test on another instance, or without a preset, on the gateway', () => {
    expect(presetTargetFor(preset, 'cp-2')).toBeNull();
    expect(presetTargetFor(null, 'cp-1')).toBeNull();
  });
});

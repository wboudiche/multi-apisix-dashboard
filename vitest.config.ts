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

import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  resolve: {
    alias: {
      '@': path.resolve(__dirname, 'src'),
      '~icons/material-symbols/add': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/delete-forever-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/edit-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/network-check': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/info-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/check-circle-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/error-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/help-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/warning-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/pause-circle-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/remove': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/hourglass-empty': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/dns-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/keyboard-arrow-down': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/lan-outline': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/refresh': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
      '~icons/material-symbols/wifi-tethering': path.resolve(__dirname, 'src/__mocks__/icon.tsx'),
    },
  },
  test: {
    environment: 'happy-dom',
    setupFiles: ['./vitest.setup.ts'],
    // e2e/utils too: its helpers are plain modules, and the one that rewrites
    // the gateway config is worth testing without standing a gateway up
    // (#290). The specs themselves stay with Playwright.
    include: [
      'src/**/*.test.ts',
      'src/**/*.test.tsx',
      'e2e/utils/**/*.test.ts',
      'eslint-rules/**/*.test.ts',
    ],
  },
});

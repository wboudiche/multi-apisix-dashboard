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

import { defineConfig, devices } from '@playwright/test';

/**
 * Phase 4 E2E Test Configuration
 * Tests for Data Plane Node Supervision feature
 */
export default defineConfig({
  testDir: './',
  
  // Run tests in sequence (not parallel) to avoid DB conflicts
  fullyParallel: false,
  workers: 1,
  
  // Fail fast on CI
  forbidOnly: !!process.env.CI,
  
  // Retry failed tests once
  retries: process.env.CI ? 2 : 1,
  
  // Timeout per test
  timeout: 60 * 1000, // 60 seconds
  
  // Global timeout for entire test suite
  globalTimeout: 30 * 60 * 1000, // 30 minutes
  
  // Test reporter
  reporter: [
    ['html', { outputFolder: '../playwright-report', open: 'never' }],
    ['list'],
    ['json', { outputFile: '../test-results/results.json' }],
  ],
  
  // Shared settings for all tests
  use: {
    // Base URL for the Dashboard frontend (without /ui path)
    baseURL: process.env.DASHBOARD_FRONTEND_URL || 'http://127.0.0.1:5173',
    
    // Use saved authentication state for all tests
    storageState: '.auth/user.json',
    
    // Collect trace on first retry
    trace: 'on-first-retry',
    
    // Screenshot on failure
    screenshot: 'only-on-failure',
    
    // Video on failure
    video: 'retain-on-failure',
    
    // Browser viewport
    viewport: { width: 1920, height: 1080 },
    
    // Navigation timeout
    navigationTimeout: 30 * 1000,
    
    // Action timeout
    actionTimeout: 10 * 1000,
  },
  
  // Configure projects for different browsers
  projects: [
    {
      name: 'chromium',
      use: { 
        ...devices['Desktop Chrome'],
        // Slow down execution for visual observation (milliseconds between actions)
        launchOptions: {
          slowMo: 300, // 300ms delay between each action
        }
      },
    },
    
    // Uncomment to test on Firefox
    // {
    //   name: 'firefox',
    //   use: { ...devices['Desktop Firefox'] },
    // },
    
    // Uncomment to test on Safari
    // {
    //   name: 'webkit',
    //   use: { ...devices['Desktop Safari'] },
    // },
  ],
  
  // Global setup/teardown
  globalSetup: require.resolve('./global-setup.ts'),
  globalTeardown: undefined, // Could run docker-compose down here
  
  // Web server configuration (optional - we start it manually)
  // webServer: {
  //   command: 'pnpm dev',
  //   url: 'http://localhost:3000',
  //   reuseExistingServer: !process.env.CI,
  //   timeout: 120 * 1000,
  // },
});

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

import { chromium, type FullConfig } from '@playwright/test';
import { execSync, spawn } from 'child_process';
import * as path from 'path';

/**
 * Global setup for Playwright tests
 * 1. Cleans ALL Dashboard data from etcd
 * 2. Restarts backend to recreate admin user
 * 3. Logs in once and saves the authentication state for all tests to reuse
 */
async function globalSetup(config: FullConfig) {
  console.log('🧹 Cleaning Dashboard data from previous runs...');
  
  try {
    // Clean ALL dashboard data (backend will recreate admin on restart)
    execSync('docker exec phase4-etcd etcdctl del --prefix /apisix-dashboard/', {
      stdio: 'pipe',
      cwd: path.join(__dirname, '..'),
    });
    console.log('✅ Dashboard data cleaned');
    
  } catch {
    console.warn('⚠️  Could not clean etcd data (container may not be running)');
    console.warn('   Run: cd e2e/phase4-test-env && ./start-docker.sh');
  }
  
  // Restart backend to trigger admin user creation
  console.log('🔄 Restarting backend to recreate admin user...');
  try {
    execSync('pkill -f "go run.*cmd/main.go"', { stdio: 'ignore' });
    await new Promise(resolve => setTimeout(resolve, 1000));
  } catch {
    // Backend might not be running, ignore
  }
  
  // Start backend in background
  // This checkout's backend: tests/ -> phase4-test-env/ -> e2e/ -> repo root.
  const backendDir = path.join(__dirname, '..', '..', '..', 'api');
  spawn('bash', ['start-backend.sh'], { 
    cwd: backendDir,
    detached: true,
    stdio: 'ignore'
  }).unref();
  
  // Wait for backend to initialize and create admin user
  console.log('⏳ Waiting for backend initialization (5s)...');
  await new Promise(resolve => setTimeout(resolve, 5000));
  
  console.log('');
  
  const baseURL = config.projects[0].use.baseURL || 'http://127.0.0.1:5173';
  const storageStatePath = path.join(__dirname, '.auth', 'user.json');

  console.log('🔐 Logging in and saving authentication state...');

  const browser = await chromium.launch();
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();

  // Navigate to login page
  await page.goto('/ui/login');

  // Fill credentials
  await page.fill('input[placeholder="Enter your username"]', 'admin');
  await page.fill('input[placeholder="Enter your password"]', 'admin');

  // Click sign in
  await page.click('button:has-text("Sign in")');

  // Wait for successful navigation
  await page.waitForURL(/\/(overview|instances|dashboard)/, { timeout: 10000 });

  console.log('✅ Login successful, saving auth state...');

  // Save authentication state
  await context.storageState({ path: storageStatePath });

  await browser.close();

  console.log('✅ Authentication state saved to', storageStatePath);
}

export default globalSetup;

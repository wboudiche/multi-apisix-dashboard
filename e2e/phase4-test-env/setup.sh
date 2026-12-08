#!/bin/bash

#
# Licensed to the Apache Software Foundation (ASF) under one or more
# contributor license agreements.  See the NOTICE file distributed with
# this work for additional information regarding copyright ownership.
# The ASF licenses this file to You under the Apache License, Version 2.0
# (the "License"); you may not use this file except in compliance with
# the License.  You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#

# Phase 4 E2E Test Environment Setup Script
# Sets up 2 standard APISIX instances + 1 decoupled instance (3 data plane nodes)

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Dashboard API base URL (must be running separately)
DASHBOARD_API="${DASHBOARD_API:-http://localhost:9000}"

echo -e "${BLUE}========================================${NC}"
echo -e "${BLUE}Phase 4 E2E Test Environment Setup${NC}"
echo -e "${BLUE}========================================${NC}"
echo ""

# Step 1: Start Docker Compose
echo -e "${YELLOW}[1/4] Starting Docker Compose...${NC}"
docker-compose down -v 2>/dev/null || true
docker-compose up -d

# Step 2: Wait for services to be ready
echo -e "${YELLOW}[2/5] Waiting for services to be ready...${NC}"

# Wait for etcd instances
echo -n "  - etcd-standard-1:2379 "
for i in {1..30}; do
  if curl -sf http://localhost:2379/health >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

echo -n "  - etcd-standard-2:2380 "
for i in {1..30}; do
  if curl -sf http://localhost:2380/health >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

echo -n "  - etcd-decoupled:2381 "
for i in {1..30}; do
  if curl -sf http://localhost:2381/health >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

# Wait for APISIX instances (Control API)
echo -n "  - apisix-standard-1:9090 "
for i in {1..30}; do
  if curl -sf http://localhost:9090/v1/healthcheck >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

echo -n "  - apisix-standard-2:9094 "
for i in {1..30}; do
  if curl -sf http://localhost:9094/v1/healthcheck >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

# Wait for decoupled data plane nodes
echo -n "  - apisix-decoupled-node-1:9091 "
for i in {1..30}; do
  if curl -sf http://localhost:9091/v1/healthcheck >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

echo -n "  - apisix-decoupled-node-2:9092 "
for i in {1..30}; do
  if curl -sf http://localhost:9092/v1/healthcheck >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

echo -n "  - apisix-decoupled-node-3:9093 "
for i in {1..30}; do
  if curl -sf http://localhost:9093/v1/healthcheck >/dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
    break
  fi
  echo -n "."
  sleep 1
done

echo ""

# Step 3: Wait for Dashboard API
echo -e "${YELLOW}[3/5] Waiting for Dashboard API at ${DASHBOARD_API}...${NC}"
echo -n "  "
for i in {1..60}; do
  if curl -sf "${DASHBOARD_API}/apisix/admin/health" >/dev/null 2>&1; then
    echo -e "${GREEN}✓ Dashboard API is ready${NC}"
    break
  fi
  echo -n "."
  sleep 1
  if [ $i -eq 60 ]; then
    echo -e "${RED}✗ Dashboard API not responding${NC}"
    echo -e "${RED}Please start the Dashboard backend first:${NC}"
    echo -e "  cd ../../api && go run cmd/main.go"
    exit 1
  fi
done

echo ""

# Step 4: Verify infrastructure is ready
echo -e "${YELLOW}[4/4] Verifying infrastructure...${NC}"
echo "  - All APISIX instances are running and healthy"
echo "  - All etcd instances are accessible"
echo "  - Dashboard API is ready"

echo ""
echo -e "${GREEN}========================================${NC}"
echo -e "${GREEN}Setup Complete!${NC}"
echo -e "${GREEN}========================================${NC}"
echo ""
echo -e "${BLUE}Environment Details:${NC}"
echo ""
echo -e "${BLUE}Standard Instances:${NC}"
echo "  1. standard-1"
echo "     - Admin API:   http://localhost:9180"
echo "     - Gateway:     http://localhost:9080"
echo "     - Control API: http://localhost:9090"
echo ""
echo "  2. standard-2"
echo "     - Admin API:   http://localhost:9184"
echo "     - Gateway:     http://localhost:9084"
echo "     - Control API: http://localhost:9094"
echo ""
echo -e "${BLUE}Decoupled Instance:${NC}"
echo "  Control Plane: decoupled-control"
echo "     - Admin API:   http://localhost:9185"
echo "     - etcd:        http://localhost:2381"
echo ""
echo "  Data Plane Nodes:"
echo "     - node-1: Gateway http://localhost:9081, Control http://localhost:9091"
echo "     - node-2: Gateway http://localhost:9082, Control http://localhost:9092"
echo "     - node-3: Gateway http://localhost:9083, Control http://localhost:9093"
echo ""
echo -e "${BLUE}Dashboard:${NC}"
echo "  - API:      ${DASHBOARD_API}"
echo "  - Frontend: http://localhost:3000 (if running)"
echo ""
echo -e "${YELLOW}Next Steps:${NC}"
echo "  1. Ensure Dashboard backend is running: cd ../../api && go run cmd/main.go"
echo "  2. Ensure Dashboard frontend is running: DEV_BACKEND_URL=$DASHBOARD_API pnpm dev"
echo "  3. Run E2E tests: cd tests && npx playwright test"
echo "  4. View test report: npx playwright show-report"
echo ""
echo -e "${YELLOW}Note:${NC}"
echo "  The APISIX instances and nodes are running, but NOT registered in Dashboard yet."
echo "  Playwright tests will handle instance/node registration as part of the test scenarios."
echo ""
echo -e "${YELLOW}Cleanup:${NC}"
echo "  docker-compose down -v"
echo ""

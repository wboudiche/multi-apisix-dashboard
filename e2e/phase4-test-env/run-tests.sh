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

set -e

# Colors
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

echo "🧪 Phase 4 E2E Test Runner"
echo ""

# Check if Docker containers are running
if ! docker ps | grep -q phase4-etcd; then
    echo -e "${YELLOW}⚠️  Docker containers not running${NC}"
    echo "Starting Docker infrastructure..."
    ./start-docker.sh
fi

# Check if backend is running
if ! curl -s http://localhost:9000/health > /dev/null 2>&1; then
    echo -e "${YELLOW}⚠️  Backend is not running${NC}"
    echo "Please start the backend:"
    echo "  cd ../../api && ./start-backend.sh"
    exit 1
fi

# Check if frontend is running
if ! curl -s http://127.0.0.1:5173/ui > /dev/null 2>&1; then
    echo -e "${YELLOW}⚠️  Frontend is not running${NC}"
    echo "Please start the frontend:"
    echo "  cd ../.. && DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev"
    exit 1
fi

echo -e "${GREEN}✅ All services are running${NC}"
echo ""

# Run tests
cd tests

if [ "$1" == "--ci" ]; then
    echo "Running tests in CI mode (headless)..."
    npx playwright test --workers=1
else
    echo "Running tests in headed mode..."
    npx playwright test --headed --workers=1 "$@"
fi

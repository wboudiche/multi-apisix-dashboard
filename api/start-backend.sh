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

# Script to start the Dashboard backend with environment variables loaded

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# Load environment variables from deploy/.env
if [ -f "../deploy/.env" ]; then
    echo "Loading environment variables from deploy/.env..."
    export $(grep -v '^#' ../deploy/.env | grep -v '^$' | xargs)
    echo "✓ JWT_SECRET loaded"
    echo "✓ DASHBOARD_PORT: ${DASHBOARD_PORT:-9000}"
else
    echo "Error: deploy/.env not found!"
    exit 1
fi

# Start the backend
echo "Starting Dashboard backend..."
go run cmd/main.go

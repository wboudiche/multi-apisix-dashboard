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
cd "$(dirname "$0")"
echo "🐳 Starting simplified Phase 4 test environment..."
echo "   - 1 etcd (shared)"
echo "   - 1 standard APISIX instance"
echo "   - 1 decoupled data plane node"
echo ""
docker-compose down -v 2>/dev/null
docker-compose up -d
sleep 5
echo ""
echo "✅ Docker containers status:"
docker-compose ps

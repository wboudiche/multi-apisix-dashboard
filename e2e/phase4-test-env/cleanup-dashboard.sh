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

echo "🧹 Cleaning Dashboard data from etcd..."

# Delete Dashboard data (instances, nodes, users, etc.)
# The Dashboard stores data under /apisix-dashboard prefix in etcd
docker exec phase4-etcd etcdctl del --prefix /apisix-dashboard

echo "✅ Dashboard data cleaned"
echo ""
echo "ℹ️  APISIX instances data (routes, services, etc.) preserved in:"
echo "   - /apisix-standard-1 (standard instance)"
echo "   - /apisix-decoupled (decoupled instance)"
echo ""
echo "🔄 To fully reset, restart Docker containers:"
echo "   cd e2e/phase4-test-env && docker-compose down -v && ./start-docker.sh"

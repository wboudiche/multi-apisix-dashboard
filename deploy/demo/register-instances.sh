#!/usr/bin/env bash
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


# Registers the local demo gateways in a running dashboard: the two standard
# gateways of e2e/server/docker-compose.yml (the first as a standard cluster with
# the gw1b of docker-compose.multinode.yml), and the decoupled cluster of
# docker-compose.multinode.yml with its two data planes and a demo route.
# Safe to run again: what is already registered by name is left alone.
#
# Settings (environment):
#   API            backend API, default http://127.0.0.1:9000/api/v1
#   ADMIN_PASSWORD default: the one in deploy/.env, else "admin"
#   K8S_KEY        set by kubernetes.sh: registers its two clusters too
#
# The demo admin key is the public one of the demo configurations, but for gw1b,
# which has its own (apisix_standard_conf.yml). The
# backend must run with NODE_ALLOW_LOOPBACK=true to supervise the nodes.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
API=${API:-http://127.0.0.1:9000/api/v1}
KEY=edd1c9f034335f136f87ad84b625c8f1
GW1B_KEY=demo-gw1b-key-never-elsewhere
if [ -z "${ADMIN_PASSWORD:-}" ] && [ -f "$HERE/../.env" ]; then
  ADMIN_PASSWORD=$(sed -n 's/^ADMIN_PASSWORD=//p' "$HERE/../.env" | tail -1 | tr -d "\"'")
fi
ADMIN_PASSWORD=${ADMIN_PASSWORD:-admin}

TOKEN=$(ADMIN_PASSWORD="$ADMIN_PASSWORD" python3 -c 'import json,os;print(json.dumps({"username":"admin","password":os.environ["ADMIN_PASSWORD"]}))' \
  | curl -sf "$API/login" -H 'Content-Type: application/json' --data-binary @- \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["access_token"])') \
  || { echo "login failed on $API: is the backend running, and the password right?" >&2; exit 1; }
AUTH="Authorization: Bearer $TOKEN"
JSON='Content-Type: application/json'

# id of the entry of that name in a JSON list, empty when there is none
id_of() { curl -sf "$1" -H "$AUTH" | python3 -c 'import sys,json;print(next((i["id"] for i in json.load(sys.stdin) if i["name"]==sys.argv[1]),""))' "$2"; }

add_instance() { # name body
  if [ -n "$(id_of "$API/instances" "$1")" ]; then
    echo "$1: already registered"
  else
    curl -sf -o /dev/null -w "$1: added [%{http_code}]\n" "$API/instances" -H "$AUTH" -H "$JSON" -d "$2"
  fi
}

add_node() { # instance-id name control-url gateway-url [admin-url admin-key, on a standard cluster]
  if [ -n "$(id_of "$API/instances/$1/nodes" "$2")" ]; then
    echo "node $2: already registered"
  else
    curl -sf -o /dev/null -w "node $2: added [%{http_code}]\n" "$API/instances/$1/nodes" -H "$AUTH" -H "$JSON" \
      -d "{\"name\":\"$2\",\"control_api_url\":\"$3\",\"gateway_url\":\"$4\",\"admin_api_url\":\"${5:-}\",\"admin_key\":\"${6:-}\"}"
  fi
}

add_instance cluster-standard "{\"name\":\"cluster-standard\",\"description\":\"Standard cluster demo: gw1 (e2e stack) and gw1b\",\"admin_api_url\":\"http://127.0.0.1:9180\",\"admin_key\":\"$KEY\",\"gateway_url\":\"http://127.0.0.1:9080\",\"control_api_url\":\"http://127.0.0.1:9090\",\"type\":\"standard\",\"node_source\":\"static\"}"

# gw1 (the server registered just above) and gw1b share the etcd prefix: a
# standard cluster. Both are nodes.
if curl -sf -m3 -o /dev/null http://127.0.0.1:19093/v1/healthcheck; then
  SID=$(id_of "$API/instances" cluster-standard)
  add_node "$SID" gw1 http://127.0.0.1:9090 http://127.0.0.1:9080 http://127.0.0.1:9180 "$KEY"
  add_node "$SID" gw1b http://127.0.0.1:19093 http://127.0.0.1:19084 http://127.0.0.1:19180 "$GW1B_KEY"
else
  echo "standard cluster skipped: no second gateway on :19093 (see docker-compose.multinode.yml)"
fi

# apisix2 publishes only its Admin API: no gateway nor Control API on the host.
add_instance apisix-2 "{\"name\":\"apisix-2\",\"description\":\"Gateway 2 (e2e stack, etcd prefix /apisix2)\",\"admin_api_url\":\"http://127.0.0.1:9181\",\"admin_key\":\"$KEY\",\"type\":\"standard\"}"

if curl -sf -m3 -o /dev/null -H "X-API-KEY: $KEY" http://127.0.0.1:19181/apisix/admin/routes; then
  add_instance cluster-decoupled "{\"name\":\"cluster-decoupled\",\"description\":\"Decoupled demo: 1 control plane, 2 data planes\",\"admin_api_url\":\"http://127.0.0.1:19181\",\"admin_key\":\"$KEY\",\"gateway_url\":\"http://127.0.0.1:19082\",\"type\":\"decoupled\"}"
  CID=$(id_of "$API/instances" cluster-decoupled)
  add_node "$CID" dp1 http://127.0.0.1:19091 http://127.0.0.1:19082
  add_node "$CID" dp2 http://127.0.0.1:19092 http://127.0.0.1:19083
  # A route written on the control plane, answered by the data planes.
  curl -sf -o /dev/null -w "route /demo: [%{http_code}]\n" -X PUT http://127.0.0.1:19181/apisix/admin/routes/demo -H "X-API-KEY: $KEY" -H "$JSON" \
    -d '{"name":"demo","uri":"/demo","plugins":{"serverless-pre-function":{"phase":"access","functions":["return function() ngx.say(\"demo ok\") ngx.exit(200) end"]}}}'
else
  echo "cluster-decoupled skipped: no control plane on :19181 (see docker-compose.multinode.yml)"
fi

# The two clusters of kubernetes.sh, at the addresses of deploy/kubernetes. Their
# nodes are found by DNS: none to add.
if [ -n "${K8S_KEY:-}" ]; then
  SVC=apisix.svc.cluster.local
  CP=http://apisix-cp-admin.apisix-dashboard.svc.cluster.local:9180
  add_instance k8s-standard "{\"name\":\"k8s-standard\",\"description\":\"Standard cluster on Kubernetes, nodes found by DNS\",\"admin_api_url\":\"http://apisix-cluster-admin.$SVC:9180\",\"admin_key\":\"$K8S_KEY\",\"gateway_url\":\"http://apisix-cluster-gateway.$SVC\",\"control_api_url\":\"http://apisix-cluster-control.$SVC:9090\",\"type\":\"standard\",\"node_source\":\"dns\",\"node_dns\":\"apisix-cluster-nodes.$SVC:9090\",\"node_dns_scheme\":\"http\",\"node_dns_gateway_port\":9080}"
  add_instance k8s-decoupled "{\"name\":\"k8s-decoupled\",\"description\":\"Decoupled cluster on Kubernetes, data planes found by DNS\",\"admin_api_url\":\"$CP\",\"admin_key\":\"$K8S_KEY\",\"gateway_url\":\"http://apisix-dp-gateway.$SVC\",\"type\":\"decoupled\",\"node_source\":\"dns\",\"node_dns\":\"apisix-dp-nodes.$SVC:9090\",\"node_dns_scheme\":\"http\",\"node_dns_gateway_port\":9080}"
  # The /demo route, written by the dashboard: the host reaches no Service.
  for name in k8s-standard k8s-decoupled; do
    curl -sf -o /dev/null -w "$name route /demo: [%{http_code}]\n" -X PUT "$API/apisix/admin/routes/demo" -H "$AUTH" -H "$JSON" \
      -H "X-Instance-ID: $(id_of "$API/instances" "$name")" \
      -d '{"name":"demo","uri":"/demo","plugins":{"serverless-pre-function":{"phase":"access","functions":["return function() ngx.say(\"demo ok\") ngx.exit(200) end"]}}}'
  done
fi

curl -sf "$API/instances/health" -H "$AUTH" | python3 -c 'import sys,json;[print(h["name"],h["status"],h.get("cluster_health","")) for h in json.load(sys.stdin)]'

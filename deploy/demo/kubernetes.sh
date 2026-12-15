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

# Adds two Kubernetes clusters to the local demo: a standard cluster and a
# decoupled one, installed in k3s (a small Kubernetes, in one container) with
# the files of deploy/kubernetes, and whose nodes the dashboard finds by DNS.
#
#   kubernetes.sh up                        start, install what is missing, register
#   kubernetes.sh scale standard|decoupled N   change the number of pods
#   kubernetes.sh kubectl ...               look inside
#   kubernetes.sh down                      stop, keep everything
#   kubernetes.sh clean                     delete Kubernetes and its data
#
# Only a pod, or a process on the node, reaches the pods and their DNS. So the
# dashboard's backend runs in the network of the k3s container, published on
# 127.0.0.1:8086 where `pnpm dev` looks for it, and a forwarder gives it the
# other demo gateways at the 127.0.0.1 addresses they are registered with.
# Nothing is changed in the network of this machine.
#
# Needs: the demo stack up (e2e/server and docker-compose.multinode.yml), Go,
# deploy/.env, 3 GB of free memory. The first start downloads about 1 GB.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
K3S=demo-k3s
BACKEND=demo-backend
FORWARD=demo-forward
K3S_IMAGE=rancher/k3s:v1.36.7-k3s1
HELM_IMAGE=alpine/helm:3.19.0
SOCAT_IMAGE=alpine/socat:1.8.0.3
CHART_VERSION=3.1.0
# For this demo only: the chart refuses APISIX's public key.
KEY=demo-kubernetes-key-never-elsewhere

kubectl() { docker exec -i "$K3S" kubectl "$@"; }
running() { [ "$(docker inspect -f '{{.State.Running}}' "$1" 2>/dev/null)" = true ]; }
die() { echo "$*" >&2; exit 1; }

helm() {
  docker exec "$K3S" cat /etc/rancher/k3s/k3s.yaml | docker run --rm -i --network "container:$K3S" \
    -v "$ROOT/deploy/kubernetes:/guide:ro" --entrypoint sh "$HELM_IMAGE" \
    -c 'umask 077; cat > /tmp/kubeconfig; export KUBECONFIG=/tmp/kubeconfig; exec helm "$@"' helm "$@"
}

install() { # release namespace values-file
  if kubectl get deployment "$1" -n "$2" >/dev/null 2>&1; then return; fi
  echo "installing $1 (the first time, its images take a few minutes)"
  # One worker a pod: `auto` starts one per core.
  helm upgrade --install "$1" apisix --repo https://charts.apiseven.com --version "$CHART_VERSION" \
    -n "$2" -f "/guide/$3" --set apisix.nginx.workerProcesses=1 \
    --set "apisix.admin.credentials.admin=$KEY" --wait --timeout 20m >/dev/null
}

start_k3s() {
  local available overcommit panic again=''
  if running "$K3S"; then return; fi
  available=$(awk '/MemAvailable/{print int($2/1024)}' /proc/meminfo)
  [ "$available" -ge 3000 ] || die "only $available MB of memory available, 3000 needed: nothing started"
  # k3s sets these two for the whole machine when it starts: put them back.
  overcommit=$(cat /proc/sys/vm/overcommit_memory)
  panic=$(cat /proc/sys/kernel/panic)
  if docker inspect "$K3S" >/dev/null 2>&1; then
    again=yes
    docker start "$K3S" >/dev/null
  else
    docker run -d --name "$K3S" --hostname "$K3S" --privileged --cgroupns private \
      --memory 3g --memory-swap 3g --tmpfs /run --tmpfs /var/run \
      -v "$K3S-data:/var/lib/rancher/k3s" --network server_apisix -p 127.0.0.1:8086:8086 \
      "$K3S_IMAGE" server --disable traefik --disable metrics-server --disable servicelb \
      --kube-proxy-arg=conntrack-max-per-core=0 --write-kubeconfig-mode 600 >/dev/null
  fi
  for _ in $(seq 90); do
    if kubectl get nodes 2>/dev/null | grep -q ' Ready'; then break; fi
    sleep 2
  done
  # After a restart, Kubernetes first shows the states it had when it stopped.
  # New pods have none, and they come only once its agent really runs.
  if [ -n "$again" ]; then
    echo "restarting the pods"
    kubectl delete pods --all -A --grace-period=5 --timeout=3m >/dev/null || true
  fi
  docker exec "$K3S" sh -c "echo $overcommit > /proc/sys/vm/overcommit_memory; echo $panic > /proc/sys/kernel/panic"
  kubectl get nodes | grep -q ' Ready' || die "Kubernetes did not start: docker logs $K3S"
}

start_backend() {
  local forwards='' pair
  [ -f "$ROOT/deploy/.env" ] || die "deploy/.env is missing: it holds JWT_SECRET"
  CGO_ENABLED=0 go build -C "$ROOT/api" -o bin/api-demo ./cmd
  docker rm -f "$BACKEND" "$FORWARD" >/dev/null 2>&1 || true

  # 127.0.0.1:<port> = <service>:<port>, as the two compose files publish them.
  for pair in 2379=etcd:2379 9080=apisix:9080 9180=apisix:9180 9090=apisix:9090 9181=apisix2:9180 \
    19084=gw1b:9080 19093=gw1b:9090 19180=gw1b:9180 19181=cp:9180 \
    19082=dp1:9080 19091=dp1:9090 19083=dp2:9080 19092=dp2:9090; do
    forwards+="socat TCP-LISTEN:${pair%%=*},bind=127.0.0.1,fork,reuseaddr TCP:${pair#*=} & "
  done
  docker run -d --name "$FORWARD" --network "container:$K3S" --entrypoint sh "$SOCAT_IMAGE" \
    -c "$forwards wait" >/dev/null

  # The names of Kubernetes are asked to its own DNS.
  docker run -d --name "$BACKEND" --network "container:$K3S" \
    -v "$ROOT/api/bin/api-demo:/api:ro" -v "$ROOT/deploy/.env:/demo.env:ro" \
    -v "$HERE/kubernetes-resolv.conf:/etc/resolv.conf:ro" \
    --entrypoint sh "$SOCAT_IMAGE" \
    -c 'set -a; . /demo.env; HOST=0.0.0.0 PORT=8086 NODE_ALLOW_LOOPBACK=true; exec /api' >/dev/null
  for _ in $(seq 30); do
    if curl -s -m 2 -o /dev/null http://127.0.0.1:8086/api/v1/instances; then return; fi
    sleep 1
  done
  die "the backend does not answer on 127.0.0.1:8086: docker logs $BACKEND"
}

up() {
  docker network inspect server_apisix >/dev/null 2>&1 || die "start the demo stack first: e2e/server, then docker-compose.multinode.yml"
  if ! running "$K3S" && curl -s -m 2 -o /dev/null http://127.0.0.1:8086/; then
    die "a backend already runs on port 8086: stop it, this script starts its own"
  fi
  start_k3s
  for ns in apisix apisix-dashboard; do
    kubectl get namespace "$ns" >/dev/null 2>&1 || kubectl create namespace "$ns" >/dev/null
  done
  for file in apisix-network-policy standard-cluster/nodes-service decoupled-cluster/cp-network-policy decoupled-cluster/nodes-service; do
    kubectl apply -f - < "$ROOT/deploy/kubernetes/$file.yaml" >/dev/null
  done
  install apisix-cluster apisix standard-cluster/values.yaml
  install apisix-cp apisix-dashboard decoupled-cluster/values-cp.yaml
  install apisix-dp apisix decoupled-cluster/values-dp.yaml
  for workload in deployment/coredns:kube-system statefulset/apisix-cluster-etcd:apisix \
    statefulset/apisix-cp-etcd:apisix-dashboard deployment/apisix-cluster:apisix \
    deployment/apisix-cp:apisix-dashboard deployment/apisix-dp:apisix; do
    kubectl rollout status "${workload%%:*}" -n "${workload#*:}" --timeout 10m >/dev/null
  done
  start_backend
  API=http://127.0.0.1:8086/api/v1 K8S_KEY=$KEY "$HERE/register-instances.sh"
}

case "${1:-}" in
  up) up ;;
  scale)
    case "${2:-}" in standard) name=apisix-cluster ;; decoupled) name=apisix-dp ;; *) die "scale standard|decoupled N" ;; esac
    kubectl scale "deployment/$name" -n apisix --replicas "${3:?how many pods?}"
    ;;
  kubectl) shift; kubectl "$@" ;;
  down)
    docker rm -f "$BACKEND" "$FORWARD" >/dev/null 2>&1 || true
    docker stop -t 20 "$K3S" >/dev/null
    echo "stopped, data kept. The dashboard has no backend now: start one on the host, or run: $0 up"
    ;;
  clean)
    docker rm -f "$BACKEND" "$FORWARD" "$K3S" >/dev/null 2>&1 || true
    docker volume rm "$K3S-data" >/dev/null 2>&1 || true
    echo "deleted"
    ;;
  *) sed -n '19,28p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 1 ;;
esac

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

# Script de gestion de l'environnement de test "clean" pour la supervision
# des nœuds Data Plane (spec v3.0) — 2 instances standard, 1 CP decoupled,
# 3 Data Planes, dashboard et etcd.
#
# Usage:
#   ./restart-clean.sh            # redémarre tout (recreate, garde les données etcd)
#   ./restart-clean.sh rebuild    # rebuild l'image du dashboard puis redémarre tout
#   ./restart-clean.sh down       # arrête tout (données etcd conservées)
#   ./restart-clean.sh clean      # arrête tout et SUPPRIME le volume etcd (reset complet)
#   ./restart-clean.sh logs       # suit les logs du dashboard

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COMPOSE_FILE="${SCRIPT_DIR}/docker-compose.clean.yml"
ENV_FILE="${SCRIPT_DIR}/.env"

if [ ! -f "$ENV_FILE" ]; then
    echo "❌ Fichier .env introuvable. Ajoutez JWT_SECRET :"
    echo "   echo 'JWT_SECRET=$(openssl rand -hex 32)' >> $ENV_FILE"
    exit 1
fi

action="${1:-restart}"

case "$action" in
    rebuild)
        echo "🔨 Rebuild de l'image du dashboard (frontend + backend Go + tests)..."
        (cd "${SCRIPT_DIR}/.." && docker build -t ghcr.io/wboudiche/multi-apisix-dashboard:latest .)
        echo "🔄 Redémarrage de l'environnement..."
        docker compose -f "$COMPOSE_FILE" up -d --force-recreate
        ;;
    restart)
        echo "🔄 Redémarrage de tous les conteneurs (données etcd conservées)..."
        docker compose -f "$COMPOSE_FILE" up -d --force-recreate
        ;;
    down)
        echo "🛑 Arrêt de l'environnement (volume etcd conservé)..."
        docker compose -f "$COMPOSE_FILE" down
        ;;
    clean)
        echo "🧹 Reset complet : conteneurs + volume etcd supprimés..."
        docker compose -f "$COMPOSE_FILE" down -v
        echo "🚀 Relancement..."
        docker compose -f "$COMPOSE_FILE" up -d
        ;;
    logs)
        docker compose -f "$COMPOSE_FILE" logs -f dashboard
        ;;
    *)
        echo "Usage: $0 [rebuild|restart|down|clean|logs]"
        exit 1
        ;;
esac

echo ""
echo "✅ Terminé. État des conteneurs :"
docker compose -f "$COMPOSE_FILE" ps --format 'table {{.Name}}\t{{.Status}}'
echo ""
echo "📌 Dashboard: http://localhost:8086 (admin/admin)"

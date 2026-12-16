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

# Script pour lancer l'environnement de test pour la supervision des nœuds Data Plane
# Usage: ./start-test.sh [build|up|down|logs|clean]

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COMPOSE_FILE="${SCRIPT_DIR}/docker-compose.test.yml"
ENV_FILE="${SCRIPT_DIR}/.env"

# Vérifier que le fichier .env existe
if [ ! -f "$ENV_FILE" ]; then
    echo "❌ Fichier .env introuvable. Copiez .env.example et configurez JWT_SECRET."
    echo "   Exemple: cp .env.example .env && echo 'JWT_SECRET=$(openssl rand -hex 32)' >> .env"
    exit 1
fi

# Vérifier que JWT_SECRET est défini
if ! grep -q "^JWT_SECRET=" "$ENV_FILE" || grep -q "^JWT_SECRET=$" "$ENV_FILE"; then
    echo "❌ JWT_SECRET non défini dans .env. Ajoutez-le avec: echo 'JWT_SECRET=$(openssl rand -hex 32)' >> .env"
    exit 1
fi

case "$1" in
    build)
        echo "🔨 Construction de l'image du dashboard..."
        docker compose -f "$COMPOSE_FILE" build dashboard
        ;;
    up)
        echo "🚀 Lancement des conteneurs..."
        docker compose -f "$COMPOSE_FILE" up -d
        echo ""
        echo "✅ Environnement lancé !"
        echo ""
        echo "📌 Services disponibles:"
        echo "   - Dashboard: http://localhost:8080 (admin/admin)"
        echo "   - APISIX Standard: http://localhost:9080 (trafic) + Admin API: http://localhost:9180"
        echo "   - APISIX CP (Control Plane): Admin API: http://localhost:9181 (aucun trafic)"
        echo "   - APISIX DP1 (Data Plane 1): http://localhost:9082 (trafic) + Control API: http://localhost:9091"
        echo "   - APISIX DP2 (Data Plane 2): http://localhost:9083 (trafic) + Control API: http://localhost:9092"
        echo ""
        echo "📌 Pour tester la supervision des nœuds:"
        echo "   1. Connectez-vous au dashboard: http://localhost:8080"
        echo "   2. Ajoutez une instance de type 'Decoupled' avec:"
        echo "      - Admin API URL: http://apisix_cp:9180"
        echo "      - Type: Decoupled"
        echo "   3. Dans l'onglet 'Nodes', ajoutez les Data Planes avec:"
        echo "      - DP1: Control API URL = http://apisix_dp1:9090, Gateway URL = http://apisix_dp1:9080"
        echo "      - DP2: Control API URL = http://apisix_dp2:9090, Gateway URL = http://apisix_dp2:9080"
        echo ""
        ;;
    down)
        echo "🛑 Arrêt des conteneurs..."
        docker compose -f "$COMPOSE_FILE" down
        ;;
    logs)
        echo "📜 Affichage des logs (Ctrl+C pour arrêter)..."
        docker compose -f "$COMPOSE_FILE" logs -f
        ;;
    clean)
        echo "🧹 Nettoyage des volumes et conteneurs..."
        docker compose -f "$COMPOSE_FILE" down -v
        docker system prune -f
        ;;
    *)
        echo "❌ Commande invalide. Usage:"
        echo "   $0 build   - Construire l'image du dashboard"
        echo "   $0 up     - Lancer les conteneurs"
        echo "   $0 down   - Arrêter les conteneurs"
        echo "   $0 logs   - Afficher les logs"
        echo "   $0 clean  - Nettoyer les volumes et conteneurs"
        exit 1
        ;;
esac

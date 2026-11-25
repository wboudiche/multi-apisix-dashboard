#!/bin/bash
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

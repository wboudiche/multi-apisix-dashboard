# Phase 4 E2E Test Environment

End-to-end testing environment for the **Phase 4: Data Plane Node Supervision** feature.

## 📋 Overview

This test environment sets up:
- **2 standard APISIX instances** (all-in-one mode)
- **1 decoupled APISIX instance** (control plane + 3 data plane nodes)
- **Dashboard backend** (Go API)
- **Dashboard frontend** (React/TypeScript)

## 🏗️ Architecture

```
┌─────────────────────────────────────────────────────────┐
│ Standard Instances (Traditional Mode)                  │
├─────────────────────────────────────────────────────────┤
│ Instance 1: localhost:9180 (Admin), 9080 (Gateway)    │
│ Instance 2: localhost:9184 (Admin), 9084 (Gateway)    │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│ Decoupled Instance (Control + Data Plane)              │
├─────────────────────────────────────────────────────────┤
│ Control Plane: localhost:9185 (Admin)                  │
│ Data Plane Nodes:                                       │
│   - Node 1: localhost:9081 (Gateway), 9091 (Control)   │
│   - Node 2: localhost:9082 (Gateway), 9092 (Control)   │
│   - Node 3: localhost:9083 (Gateway), 9093 (Control)   │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│ Dashboard                                               │
├─────────────────────────────────────────────────────────┤
│ Backend API: localhost:9000                             │
│ Frontend UI: localhost:3000                             │
└─────────────────────────────────────────────────────────┘
```

## 🚀 Quick Start

### Prerequisites

- Docker & Docker Compose
- Go 1.27+ (for Dashboard backend)
- Node.js 20+ & pnpm (for Dashboard frontend)
- Playwright (installed via npm)

### Step 1: Start Infrastructure

```bash
cd e2e/phase4-test-env
./setup.sh
```

This script:
1. Starts 6 Docker containers (APISIX + etcd instances)
2. Waits for all services to be healthy
3. Verifies Dashboard backend is running

**Note:** The script does NOT register instances/nodes in the Dashboard DB. This is done by Playwright tests.

### Step 2: Start Dashboard Backend

```bash
cd ../../api
go run cmd/main.go
```

Backend will start on `http://localhost:9000`.

### Step 3: Start Dashboard Frontend

```bash
cd ../web
pnpm install  # First time only
DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev
```

Frontend will start on `http://localhost:3000`.

### Step 4: Run E2E Tests

```bash
cd ../e2e/phase4-test-env/tests
npm install  # First time only
npx playwright test
```

### Step 5: View Test Report

```bash
npx playwright show-report
```

## 📝 Test Suites

| Suite | File | Description |
|-------|------|-------------|
| Test 1 | `01-instances.spec.ts` | Add 3 instances to Dashboard |
| Test 2 | `02-nodes.spec.ts` | Add 3 data plane nodes to decoupled instance |
| Test 3 | `03-apisix-objects.spec.ts` | Create routes, services, upstreams, consumers, plugins, SSL, global rules |
| Test 4 | `04-badges.spec.ts` | Verify status badges (ClusterHealthBadge, NodeStatusBadge, ConfigSyncBadge) |
| Test 5 | `05-route-testing.spec.ts` | Test routes on data plane nodes (RouteTest feature) |
| Test 6 | `06-node-crud.spec.ts` | CRUD operations on nodes (Create, Read, Update, Delete) |
| Test 7 | `07-config-propagation.spec.ts` | Verify config propagation from Control Plane to Data Plane nodes via etcd |

## 🎯 Test Coverage

### Phase 4 Features Tested

- ✅ **Topology Discovery**: Dashboard discovers and displays data plane nodes
- ✅ **Health Monitoring**: Real-time status badges (online/offline)
- ✅ **Config Synchronization**: Verify config propagates from CP to DP via etcd
- ✅ **Route Testing**: Test routes directly on specific data plane nodes
- ✅ **Node Management**: CRUD operations on nodes
- ✅ **Multi-instance Support**: Standard and decoupled architectures

### APISIX Objects Tested

- ✅ Routes
- ✅ Services
- ✅ Upstreams (load balancers)
- ✅ Consumers (API users)
- ✅ Plugins (rate-limit, CORS, etc.)
- ✅ SSL certificates
- ✅ Global rules

## 🔧 Configuration

### Playwright Config

See `tests/playwright.config.ts` for:
- Browser settings (Chromium, Firefox, WebKit)
- Timeouts and retries
- Video/screenshot capture
- Parallelization settings

### Environment Variables

- `DASHBOARD_API`: Backend API URL (default: `http://localhost:9000`)
- `DASHBOARD_FRONTEND_URL`: Frontend URL (default: `http://localhost:3000`)

## 🧹 Cleanup

Stop all services and remove volumes:

```bash
cd e2e/phase4-test-env
docker-compose down -v
```

## 📊 Port Reference

| Service | Admin API | Gateway | Control API | etcd |
|---------|-----------|---------|-------------|------|
| standard-1 | 9180 | 9080 | 9090 | 2379 |
| standard-2 | 9184 | 9084 | 9094 | 2380 |
| decoupled-cp | 9185 | - | - | 2381 |
| decoupled-node-1 | - | 9081 | 9091 | - |
| decoupled-node-2 | - | 9082 | 9092 | - |
| decoupled-node-3 | - | 9083 | 9093 | - |

## 🐛 Troubleshooting

### Docker containers not starting

```bash
docker-compose down -v
docker-compose up -d
docker-compose logs -f
```

### Dashboard backend not responding

```bash
cd ../../api
go run cmd/main.go
# Check logs for errors
```

### Frontend not loading

```bash
cd ../web
pnpm install
DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev
# Check browser console for errors
```

### Tests failing

1. Verify all services are running:
   ```bash
   docker-compose ps
   curl http://localhost:9000/apisix/admin/health
   curl http://localhost:3000
   ```

2. Run tests with debug output:
   ```bash
   npx playwright test --debug
   ```

3. View test trace:
   ```bash
   npx playwright show-trace trace.zip
   ```

## 📚 Additional Resources

- [Playwright Documentation](https://playwright.dev/)
- [APISIX Documentation](https://apisix.apache.org/docs/)
- [Phase 4 Specification](../../docs/phase4-spec.md)
- [Test Report](../../.agents/tasks/test-report-FINAL.md)

## 📄 License

Licensed under the Apache License, Version 2.0.

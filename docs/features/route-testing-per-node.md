<!--
Licensed to the Apache Software Foundation (ASF) under one or more
contributor license agreements.  See the NOTICE file distributed with
this work for additional information regarding copyright ownership.
The ASF licenses this file to You under the Apache License, Version 2.0
(the "License"); you may not use this file except in compliance with
the License.  You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
-->

# Route Testing per Node

## Overview

Route Testing per Node is a diagnostic feature that enables operators to test how a route behaves on specific data-plane nodes. This is particularly useful in decoupled (Control Plane + Data Plane) deployments where configuration propagation issues may cause a route to work correctly on some nodes but fail on others.

Instead of only testing through the APISIX Admin API gateway (the control plane), operators can now:

- Test a route on a **specific data-plane node** to isolate failures
- Test a route on **all enabled nodes simultaneously** to compare results across the fleet
- Identify **configuration divergence** when nodes return different HTTP status codes

This feature helps quickly diagnose:

- Configuration sync delays or failures
- Node-specific networking issues
- Upstream health differences across nodes
- Plugin behavior variations

## Prerequisites

Before using this feature, ensure:

1. **Data-plane nodes are registered** in the dashboard (Instances → select instance → Nodes tab)
2. **`gateway_url` is configured** on each node you want to test
   - The `gateway_url` is the HTTP endpoint where the data-plane node serves traffic (e.g., `http://node1.example.com:9080`)
   - Nodes without a `gateway_url` will not appear in the target selector
3. **Nodes are enabled** — disabled nodes cannot be selected for testing
4. **Network connectivity** — the dashboard backend must be able to reach each node's `gateway_url`

## How to Test a Route on a Specific Node

Testing a single node is useful when you've identified that one node behaves differently and want to isolate the issue.

1. Navigate to **Routes** in the sidebar
2. Locate the route you want to test in the routes table
3. Click the **Test** button (or open the route detail and click **Test Route**)
4. In the route test drawer:
   - Enter the HTTP **method** (GET, POST, etc.)
   - Enter the **path** to test (e.g., `/api/users`)
   - Optionally add **headers**, **query parameters**, or a **request body**
5. Under **Test Target**, select **"Specific Node"**
6. Choose the node from the dropdown
7. Click **Send**

The result will show:
- HTTP status code and status text
- Response headers
- Response body preview
- Request duration in milliseconds
- Any errors encountered

## How to Test Propagation Across All Nodes

Testing all nodes simultaneously helps identify divergence — when some nodes have received the route configuration and others have not.

1. Open the route test drawer (same as above)
2. Configure the test request with method, path, headers, etc.
3. Under **Test Target**, select **"All Nodes"**
   - The UI shows how many nodes will be tested (e.g., "All Nodes (3 nodes)")
4. Click **Send**

The results table will display one row per node, showing:
- **Target**: Always "node" for per-node tests
- **Node Name**: The name of the data-plane node
- **Status**: HTTP status code with colored badge
  - Green: 2xx (success)
  - Blue: 3xx (redirect)
  - Orange: 4xx (client error)
  - Red: 5xx (server error) or network error
- **Duration**: Request time in milliseconds
- **Response Preview**: First 100 characters of the response body
- **Error**: Any error message if the test failed

### Safe Methods Only

For safety, **"All Nodes" mode only accepts safe HTTP methods**: GET, HEAD, and OPTIONS.

Unsafe methods (POST, PUT, DELETE, PATCH) are **blocked** because testing them on all nodes would execute the same mutation N times, which could:
- Create duplicate resources
- Perform the same deletion multiple times
- Cause race conditions

If you select an unsafe method, the "All Nodes" option will be **disabled** in the UI with a tooltip explanation. To test an unsafe method, use "Specific Node" mode instead.

## Understanding Divergence Detection

When you test a route on all nodes, the dashboard automatically checks if all nodes returned the same HTTP status code.

### No Divergence

If all nodes return the same status (e.g., all return `200 OK`), the results table displays normally with no warning.

### Divergence Detected

If nodes return **different status codes** (e.g., two nodes return `200 OK`, one returns `404 Not Found`), an **orange divergence banner** appears at the top of the results table:

> ⚠️ **Divergence detected**: responses differ across nodes. Check each result below.

This indicates a configuration propagation issue. Common causes:

- **Config sync delay**: The route was recently created/updated and hasn't propagated to all nodes yet
- **Etcd connectivity issue**: Some nodes lost connection to etcd and have stale configuration
- **Node restart**: A node restarted and hasn't fully synced yet
- **Upstream health**: The route's upstream is healthy on some nodes but not others

### What to Do When Divergence is Found

1. **Check node status**: Go to Instances → Nodes and review each node's status
   - Look for `config.state === 'drift'` (config version mismatch)
   - Check `sync_status` for sync errors
2. **Review recent changes**: Check if the route or its upstream was recently modified
3. **Wait and retest**: Config sync is asynchronous; wait 5-10 seconds and test again
4. **Inspect failing nodes**: Use "Specific Node" mode to test the failing node in detail
5. **Check node logs**: SSH to the failing node and review APISIX error logs

### NodeDrawer Hint

When viewing a node's details in the Nodes page, if the node's **config state is 'drift'** (indicating the node's config version differs from the control plane), the drawer displays a hint:

> To test propagation, use the route test drawer with 'All Nodes' selected.

This guides you to verify whether the config drift is causing route behavior differences.

## Troubleshooting

### Node Not Appearing in Target Selector

**Symptom**: You registered a node, but it doesn't appear in the "Specific Node" dropdown or the "All Nodes" count.

**Causes**:
- Node is **disabled**: Only enabled nodes are testable
- **`gateway_url` is not set**: The node must have a configured traffic endpoint
- Node belongs to a **different instance**: Ensure you're viewing the correct instance

**Solution**:
1. Go to Instances → select the instance → Nodes tab
2. Find the node and click to open its drawer
3. Verify **Status** is "Enabled"
4. Verify **Gateway URL** is filled (e.g., `http://node1:9080`)
5. Click **Edit** if you need to enable it or set the `gateway_url`

### 409 Error: "node_disabled"

**Symptom**: When testing a specific node, you receive HTTP 409 with error code `node_disabled`.

**Cause**: The node exists in the instance's node list, but its status is set to disabled.

**Solution**:
1. Go to the Nodes page for this instance
2. Find the node and click **Edit**
3. Set **Enabled** to true
4. Save and retry the test

### 400 Error: "unsafe_method_for_all_nodes"

**Symptom**: When testing all nodes, you receive HTTP 400 with error code `unsafe_method_for_all_nodes`.

**Cause**: You attempted to use an unsafe method (POST, PUT, DELETE, PATCH) with "All Nodes" mode.

**Solution**: This is a safety feature. Choose one of:
- Change the method to **GET**, **HEAD**, or **OPTIONS**
- Use **"Specific Node"** mode instead to test an unsafe method on one node at a time

### Divergence Banner: Nodes Have Different Status Codes

**Symptom**: The divergence banner appears, indicating some nodes succeeded while others failed.

**Root causes**:
- **Config not synced**: The route configuration hasn't propagated to all nodes
- **Network partition**: Some nodes can't reach the upstream service
- **Upstream health**: The upstream is healthy in some regions but not others
- **Node version mismatch**: Nodes running different APISIX versions may behave differently

**Investigation steps**:
1. **Check config state**: Go to Nodes and look for nodes in "drift" state
2. **Test the failing node individually**: Use "Specific Node" to inspect the exact error
3. **Review sync status**: Check if failing nodes show sync errors
4. **Check upstream health**: Verify the upstream service is reachable from all nodes
5. **Compare node configs**: If nodes have `config.hash` differences, force a sync or restart

### Skipped Node with "no_gateway_url"

**Symptom**: In the results table, a node shows as "Skipped" with reason `no_gateway_url`.

**Cause**: The node was included in the test (it's enabled), but it has no `gateway_url` configured.

**Solution**:
1. Edit the node in the Nodes page
2. Set the **Gateway URL** field to the node's traffic endpoint
3. Save and retest

### Request Timeout

**Symptom**: A node's result shows an error like "context deadline exceeded" or "request timeout".

**Cause**: The node's `gateway_url` is unreachable, or the node is overloaded and took longer than 10 seconds to respond.

**Solution**:
1. **Verify network connectivity**: Ensure the dashboard backend can reach the `gateway_url`
   - From the dashboard container, try `curl <gateway_url>`
2. **Check node health**: The node may be down or overloaded
3. **Review firewall rules**: The dashboard may be blocked from reaching the node

## API Reference

For programmatic access or integration with automation tools, the route test endpoint is:

**Endpoint**: `POST /api/v1/test-route`

**Request body**:

```json
{
  "instance_id": "instance-uuid",
  "route_id": "route-id",
  "method": "GET",
  "path": "/api/users",
  "headers": {
    "X-Custom-Header": "value"
  },
  "query": {
    "page": "1"
  },
  "body": "",
  "target": {
    "type": "node",
    "node_id": "node-uuid"
  }
}
```

**Target types**:
- `"instance"` — Test through the control plane gateway (default behavior)
- `"node"` — Test through a specific node's `gateway_url` (requires `node_id`)
- `"all_nodes"` — Test through all enabled nodes with a `gateway_url`

**Response (multi-node)**:

```json
{
  "results": [
    {
      "target": "node",
      "node_id": "node-uuid",
      "node_name": "node-1",
      "status": 200,
      "status_text": "OK",
      "headers": {
        "content-type": "application/json"
      },
      "body": "{\"users\": [...]}",
      "duration_ms": 45,
      "error": ""
    },
    {
      "target": "node",
      "node_id": "node-uuid-2",
      "node_name": "node-2",
      "status": 404,
      "status_text": "Not Found",
      "headers": {},
      "body": "{\"message\": \"route not found\"}",
      "duration_ms": 32,
      "error": ""
    }
  ]
}
```

**Backward compatibility**: If `target` is omitted or `null`, the endpoint returns the original single-result format for compatibility with older clients.

## Best Practices

1. **Test with safe methods first**: Use GET to verify propagation before testing mutations
2. **Use "All Nodes" for health checks**: Quickly verify all nodes received a new route
3. **Test after changes**: After creating or updating a route, wait a few seconds and test propagation
4. **Monitor divergence**: If divergence appears frequently, investigate etcd connectivity or config sync issues
5. **Set gateway_url on all nodes**: Without it, the node cannot be tested
6. **Check node status regularly**: Disabled or drifted nodes may indicate infrastructure issues
7. **Document node locations**: Use descriptive node names (e.g., "us-east-dp-1") to quickly identify failing regions

## Related Features

- **Node Supervision** (Phase 1-3): Register, monitor, and manage data-plane nodes
- **Config Sync Detection**: Automatically detect when a node's config version drifts from the control plane
- **Route Ownership**: Team-based ownership controls who can test routes
- **RBAC**: Route test permission is inherited from instance access roles

## Further Reading

- See `docs/CLAUDE.md` for technical architecture details
- See `.agents/tasks/phase4-plan.md` for the complete implementation plan
- See `api/internal/handlers/route_test_handler.go` for backend source code
- See `src/components/RouteTestTargetSelector.tsx` and `RouteTestResults.tsx` for frontend implementation

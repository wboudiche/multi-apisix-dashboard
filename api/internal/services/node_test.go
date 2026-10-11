// Licensed to the Apache Software Foundation (ASF) under one or more
// contributor license agreements.  See the NOTICE file distributed with
// this work for additional information regarding copyright ownership.
// The ASF licenses this file to You under the Apache License, Version 2.0
// (the "License"); you may not use this file except in compliance with
// the License.  You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// TestCreateNode_HappyPath tests successful node creation
func TestCreateNode_HappyPath(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create etcd client (or mock)
	// Create decoupled instance
	// Create node with valid data
	// Verify node is stored with correct fields
	// Verify timestamps are set
	// Verify status is "active"
}

// TestCreateNode_StandardInstanceRefused tests that nodes cannot be added to standard instances
func TestCreateNode_StandardInstanceRefused(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create standard instance (or instance with type="standard")
	// Attempt to create node
	// Verify ErrNodeOnStandardInstance is returned
}

// TestCreateNode_LimitExceeded tests node limit enforcement
func TestCreateNode_LimitExceeded(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Set NODE_MAX_PER_INSTANCE=2
	// Create decoupled instance
	// Create 2 nodes successfully
	// Attempt to create 3rd node
	// Verify ErrNodeLimitExceeded is returned
}

// TestCreateNode_DuplicateName tests name uniqueness enforcement
func TestCreateNode_DuplicateName(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create decoupled instance
	// Create node with name "Node-A"
	// Attempt to create another node with name "node-a" (case-insensitive)
	// Verify ErrDuplicateNodeName is returned
}

// TestCreateNode_DuplicateURL tests URL uniqueness enforcement
func TestCreateNode_DuplicateURL(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create decoupled instance
	// Create node with gateway_url "http://example.com:9080"
	// Attempt to create another node with "http://example.com:9080/" (trailing slash)
	// Verify ErrDuplicateNodeURL is returned (normalization makes them equal)
}

// TestCreateNode_Concurrent tests concurrent creation with uniqueness constraints
func TestCreateNode_Concurrent(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create decoupled instance
	// Launch 10 goroutines attempting to create nodes with same name
	// Verify exactly 1 succeeds
	// Verify 9 fail with ErrDuplicateNodeName
}

// TestDisableNode_SetsDisabledAt tests that disabling a node sets the disabled_at timestamp
func TestDisableNode_SetsDisabledAt(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create node (status="active", disabled_at=null)
	// Call DisableNode
	// Reload node
	// Verify status="disabled"
	// Verify disabled_at is set to current time (within tolerance)
}

// TestEnableNode_ClearsDisabledAt tests that enabling a node clears disabled_at
func TestEnableNode_ClearsDisabledAt(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create and disable node
	// Call EnableNode
	// Reload node
	// Verify status="active"
	// Verify disabled_at is null
}

// TestCascadeDelete tests that deleting an instance deletes all its nodes
func TestCascadeDelete(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create decoupled instance
	// Create 3 nodes
	// Call instance.DeleteInstance
	// Verify all node keys are removed from etcd
	// Verify nodes cannot be retrieved
}

// TestInstanceType_DefaultIsStandard tests backward compatibility for instances without type field
func TestInstanceType_DefaultIsStandard(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Store instance JSON without "type" field
	// Retrieve instance
	// Attempt to create node
	// Verify ErrNodeOnStandardInstance is returned (default type is standard)
}

// TestDecoupledToStandardRefused tests that an instance with nodes cannot be changed to standard
func TestDecoupledToStandardRefused(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create decoupled instance
	// Create 1 node
	// Attempt UpdateInstance with type="standard"
	// Verify error is returned with code "instance_has_nodes"
}

// TestTestNodeConnection_HappyPath tests successful node connection test
func TestTestNodeConnection_HappyPath(t *testing.T) {
	// Create mock HTTP server
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apisix/healthcheck" {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("healthy"))
		}
	}))
	defer ts.Close()

	cfg := &config.Config{
		Node: config.NodeConfig{
			MaxPerInstance: 50,
			AllowLoopback:  true,
			TestTimeoutSec: 10,
		},
	}

	// Mock etcd client
	etcdClient := &EtcdClient{} // Would need proper mock
	service := NewNodeService(etcdClient, cfg)

	node := &models.Node{
		ID:         "test-node-1",
		InstanceID: "test-instance",
		Name:       "Test Node",
		GatewayURL: ts.URL,
		Status:     "active",
	}

	guard := NodeGuard{
		AllowLoopback:  true,
		TestTimeoutSec: 10,
	}

	result, err := service.TestNodeConnection(context.Background(), node, guard)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if !result.Reachable {
		t.Error("Expected node to be reachable")
	}

	if result.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", result.StatusCode)
	}
}

// TestTestNodeConnection_DisabledNode tests that testing a disabled node returns error
func TestTestNodeConnection_DisabledNode(t *testing.T) {
	cfg := &config.Config{
		Node: config.NodeConfig{
			AllowLoopback:  true,
			TestTimeoutSec: 10,
		},
	}

	etcdClient := &EtcdClient{}
	service := NewNodeService(etcdClient, cfg)

	node := &models.Node{
		ID:         "test-node-1",
		InstanceID: "test-instance",
		Name:       "Test Node",
		GatewayURL: "http://example.com:9080",
		Status:     "disabled",
	}

	guard := NodeGuard{
		AllowLoopback:  true,
		TestTimeoutSec: 10,
	}

	_, err := service.TestNodeConnection(context.Background(), node, guard)
	if !errors.Is(err, ErrNodeDisabled) {
		t.Errorf("Expected ErrNodeDisabled, got: %v", err)
	}
}

// TestUpdateNode_PreservesCreatedAt tests that updating a node preserves its creation timestamp
func TestUpdateNode_PreservesCreatedAt(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create node with creation timestamp T1
	// Wait 1 second
	// Update node
	// Verify created_at is still T1
	// Verify updated_at is T2 (> T1)
}

// TestListNodes_EmptyInstance tests listing nodes from an instance with none
func TestListNodes_EmptyInstance(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create decoupled instance
	// Call ListNodes
	// Verify empty array is returned (not null)
}

// TestDeleteNode_BelongsToCheck tests that a node can only be deleted via its own instance
func TestDeleteNode_BelongsToCheck(t *testing.T) {
	t.Skip("Requires etcd - implement with embedded etcd or mock")
	// Create instance A with node N1
	// Create instance B
	// Attempt to delete N1 via instance B
	// Verify ErrNodeNotFound is returned (belongs-to check)
}

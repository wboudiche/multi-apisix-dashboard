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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// Error sentinels
var (
	ErrNodeNotFound           = errors.New("node not found")
	ErrNodeOnStandardInstance = errors.New("nodes require a decoupled instance")
	ErrNodeLimitExceeded      = errors.New("node limit exceeded")
	ErrDuplicateNodeName      = errors.New("duplicate node name")
	ErrDuplicateNodeURL       = errors.New("duplicate node URL")
	ErrNodeDisabled           = errors.New("node is disabled")
)

// NodeService manages data plane nodes
type NodeService struct {
	etcd *EtcdClient
	cfg  *config.Config
}

// NewNodeService creates a new node service
func NewNodeService(etcd *EtcdClient, cfg *config.Config) *NodeService {
	return &NodeService{
		etcd: etcd,
		cfg:  cfg,
	}
}

// nodeKey returns the etcd key for a node
func nodeKey(instanceID, nodeID string) string {
	return models.KeyPrefixNodes + instanceID + "/" + nodeID
}

// ListNodes returns all nodes for an instance
func (s *NodeService) ListNodes(ctx context.Context, instanceID string) ([]*models.Node, error) {
	kvs, err := s.etcd.List(ctx, models.KeyPrefixNodes+instanceID+"/")
	if err != nil {
		return nil, err
	}

	nodes := make([]*models.Node, 0, len(kvs))
	for _, data := range kvs {
		var node models.Node
		if err := json.Unmarshal(data, &node); err != nil {
			log.Printf("[node] failed to unmarshal node in instance %s: %v", instanceID, err)
			continue
		}
		nodes = append(nodes, &node)
	}

	return nodes, nil
}

// GetNode returns a single node by ID
func (s *NodeService) GetNode(ctx context.Context, instanceID, nodeID string) (*models.Node, error) {
	var node models.Node
	if err := s.etcd.GetJSON(ctx, nodeKey(instanceID, nodeID), &node); err != nil {
		return nil, err
	}

	if node.ID == "" {
		return nil, ErrNodeNotFound
	}

	// Verify the node belongs to the instance
	if node.InstanceID != instanceID {
		return nil, ErrNodeNotFound
	}

	return &node, nil
}

// CreateNode creates a new node
func (s *NodeService) CreateNode(ctx context.Context, instanceID string, node *models.Node) error {
	// 1. Verify instance exists and is decoupled
	instance, err := s.getInstance(ctx, instanceID)
	if err != nil {
		return err
	}

	// Default to standard if type is not set
	instanceType := instance.Type
	if instanceType == "" {
		instanceType = models.InstanceTypeStandard
	}

	if instanceType != models.InstanceTypeDecoupled {
		return ErrNodeOnStandardInstance
	}

	// 2. Check node count limit
	existing, err := s.ListNodes(ctx, instanceID)
	if err != nil {
		return err
	}

	if len(existing) >= s.cfg.Node.MaxPerInstance {
		return ErrNodeLimitExceeded
	}

	// 3. Check name uniqueness (case-insensitive)
	normalizedName := strings.ToLower(strings.TrimSpace(node.Name))
	for _, n := range existing {
		if strings.ToLower(strings.TrimSpace(n.Name)) == normalizedName {
			return ErrDuplicateNodeName
		}
	}

	// 4. Check URL uniqueness (normalized)
	normalizedURL := NormalizeAdminAPIURL(node.GatewayURL)
	for _, n := range existing {
		if NormalizeAdminAPIURL(n.GatewayURL) == normalizedURL {
			return ErrDuplicateNodeURL
		}
	}

	// 5. Initialize node fields
	node.ID = uuid.New().String()
	node.InstanceID = instanceID
	node.Status = "active"
	node.DisabledAt = nil
	now := models.NullTime(time.Now())
	node.CreatedAt = now
	node.UpdatedAt = now

	// 6. Store in etcd
	if err := s.etcd.PutJSON(ctx, nodeKey(instanceID, node.ID), node); err != nil {
		return fmt.Errorf("failed to create node: %w", err)
	}

	return nil
}

// UpdateNode updates an existing node
func (s *NodeService) UpdateNode(ctx context.Context, instanceID string, node *models.Node) error {
	// Get stored node
	stored, err := s.GetNode(ctx, instanceID, node.ID)
	if err != nil {
		return err
	}

	// Check name uniqueness (excluding self)
	existing, err := s.ListNodes(ctx, instanceID)
	if err != nil {
		return err
	}

	normalizedName := strings.ToLower(strings.TrimSpace(node.Name))
	for _, n := range existing {
		if n.ID == node.ID {
			continue
		}
		if strings.ToLower(strings.TrimSpace(n.Name)) == normalizedName {
			return ErrDuplicateNodeName
		}
	}

	// Check URL uniqueness (excluding self)
	normalizedURL := NormalizeAdminAPIURL(node.GatewayURL)
	for _, n := range existing {
		if n.ID == node.ID {
			continue
		}
		if NormalizeAdminAPIURL(n.GatewayURL) == normalizedURL {
			return ErrDuplicateNodeURL
		}
	}

	// Preserve creation date
	node.CreatedAt = stored.CreatedAt

	// Handle status transitions
	if stored.Status != node.Status {
		if node.Status == "disabled" {
			now := models.NullTime(time.Now())
			node.DisabledAt = &now
		} else if node.Status == "active" {
			node.DisabledAt = nil
		}
	} else {
		// Status unchanged, preserve DisabledAt
		node.DisabledAt = stored.DisabledAt
	}

	// Update timestamp
	node.UpdatedAt = models.NullTime(time.Now())
	node.InstanceID = instanceID

	return s.etcd.PutJSON(ctx, nodeKey(instanceID, node.ID), node)
}

// DisableNode disables a node
func (s *NodeService) DisableNode(ctx context.Context, instanceID, nodeID string) error {
	node, err := s.GetNode(ctx, instanceID, nodeID)
	if err != nil {
		return err
	}

	node.Status = "disabled"
	now := models.NullTime(time.Now())
	node.DisabledAt = &now
	node.UpdatedAt = now

	return s.etcd.PutJSON(ctx, nodeKey(instanceID, nodeID), node)
}

// EnableNode enables a node
func (s *NodeService) EnableNode(ctx context.Context, instanceID, nodeID string) error {
	node, err := s.GetNode(ctx, instanceID, nodeID)
	if err != nil {
		return err
	}

	node.Status = "active"
	node.DisabledAt = nil
	node.UpdatedAt = models.NullTime(time.Now())

	return s.etcd.PutJSON(ctx, nodeKey(instanceID, nodeID), node)
}

// DeleteNode deletes a node
func (s *NodeService) DeleteNode(ctx context.Context, instanceID, nodeID string) error {
	// Verify node exists and belongs to instance
	_, err := s.GetNode(ctx, instanceID, nodeID)
	if err != nil {
		return err
	}

	return s.etcd.Delete(ctx, nodeKey(instanceID, nodeID))
}

// CascadeDeleteNodes deletes all nodes for an instance
func (s *NodeService) CascadeDeleteNodes(ctx context.Context, instanceID string) error {
	return s.etcd.DeletePrefix(ctx, models.KeyPrefixNodes+instanceID+"/")
}

// NodeTestResult contains the result of a node connection test
type NodeTestResult struct {
	Reachable  bool   `json:"reachable"`
	StatusCode int    `json:"status_code,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// TestNodeConnection tests connectivity to a node
func (s *NodeService) TestNodeConnection(ctx context.Context, node *models.Node, guard NodeGuard) (*NodeTestResult, error) {
	if node.Status == "disabled" {
		return nil, ErrNodeDisabled
	}

	start := time.Now()

	// Build HTTP client with security guard
	client := BuildHTTPClient(guard)

	// Determine test URL - prefer healthcheck endpoint
	testURL := strings.TrimRight(node.GatewayURL, "/") + "/apisix/healthcheck"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		return &NodeTestResult{
			Reachable:  false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      fmt.Sprintf("failed to create request: %v", err),
		}, nil
	}

	resp, err := client.Do(req)
	duration := time.Since(start).Milliseconds()

	if err != nil {
		return &NodeTestResult{
			Reachable:  false,
			DurationMs: duration,
			Error:      err.Error(),
		}, nil
	}
	defer resp.Body.Close()

	// Read limited response body
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	return &NodeTestResult{
		Reachable:  true,
		StatusCode: resp.StatusCode,
		DurationMs: duration,
	}, nil
}

// getInstance is a helper to fetch an instance
func (s *NodeService) getInstance(ctx context.Context, instanceID string) (*models.Instance, error) {
	var instance models.Instance
	if err := s.etcd.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance); err != nil {
		return nil, err
	}

	if instance.ID == "" {
		return nil, fmt.Errorf("instance %s not found", instanceID)
	}

	return &instance, nil
}

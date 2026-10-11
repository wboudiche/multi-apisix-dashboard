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

package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

// Machine-readable error codes
const (
	nodeNotFoundCode           = "node_not_found"
	nodeOnStandardInstanceCode = "nodes_require_decoupled"
	nodeLimitExceededCode      = "node_limit_reached"
	duplicateNodeNameCode      = "duplicate_node_name"
	duplicateNodeURLCode       = "duplicate_node_url"
	nodeDisabledCode           = "node_disabled"
)

// NodeHandler handles node-related HTTP requests
type NodeHandler struct {
	nodeService     *services.NodeService
	instanceService *services.InstanceService
	guard           services.NodeGuard
}

// NewNodeHandler creates a new node handler
func NewNodeHandler(nodeService *services.NodeService, instanceService *services.InstanceService, cfg *config.Config) *NodeHandler {
	return &NodeHandler{
		nodeService:     nodeService,
		instanceService: instanceService,
		guard: services.NodeGuard{
			AllowLoopback:  cfg.Node.AllowLoopback,
			TestTimeoutSec: cfg.Node.TestTimeoutSec,
		},
	}
}

// getValidInstance verifies the instance exists and returns it
func (h *NodeHandler) getValidInstance(c *gin.Context) *models.Instance {
	instanceID := c.Param("id")
	instance, err := h.instanceService.GetInstance(c.Request.Context(), instanceID)
	if err != nil || instance == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found"})
		return nil
	}
	return instance
}

// ListNodes lists all nodes for an instance
func (h *NodeHandler) ListNodes(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instance := h.getValidInstance(c)
	if instance == nil {
		return
	}

	nodes, err := h.nodeService.ListNodes(c.Request.Context(), instance.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, nodes)
}

// CreateNode creates a new node
func (h *NodeHandler) CreateNode(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instance := h.getValidInstance(c)
	if instance == nil {
		return
	}

	var node models.Node
	if err := c.ShouldBindJSON(&node); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate URLs
	if err := services.ValidateNodeURL(node.GatewayURL, h.guard.AllowLoopback); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid gateway URL: " + err.Error()})
		return
	}

	if node.ControlAPIURL != "" {
		if err := services.ValidateNodeURL(node.ControlAPIURL, h.guard.AllowLoopback); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid control API URL: " + err.Error()})
			return
		}
	}

	// Create node
	if err := h.nodeService.CreateNode(c.Request.Context(), instance.ID, &node); err != nil {
		h.handleNodeError(c, err)
		return
	}

	// Test connection
	result, _ := h.nodeService.TestNodeConnection(c.Request.Context(), &node, h.guard)

	response := gin.H{"node": node}
	if result != nil && !result.Reachable {
		response["connection_warning"] = "Node created, but connection test failed: " + result.Error
	}

	c.JSON(http.StatusCreated, response)
}

// GetNode retrieves a single node
func (h *NodeHandler) GetNode(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instance := h.getValidInstance(c)
	if instance == nil {
		return
	}

	nodeID := c.Param("nodeId")
	node, err := h.nodeService.GetNode(c.Request.Context(), instance.ID, nodeID)
	if err != nil {
		h.handleNodeError(c, err)
		return
	}

	c.JSON(http.StatusOK, node)
}

// UpdateNode updates a node
func (h *NodeHandler) UpdateNode(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instance := h.getValidInstance(c)
	if instance == nil {
		return
	}

	nodeID := c.Param("nodeId")

	var node models.Node
	if err := c.ShouldBindJSON(&node); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	node.ID = nodeID

	// Validate URLs
	if err := services.ValidateNodeURL(node.GatewayURL, h.guard.AllowLoopback); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid gateway URL: " + err.Error()})
		return
	}

	if node.ControlAPIURL != "" {
		if err := services.ValidateNodeURL(node.ControlAPIURL, h.guard.AllowLoopback); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid control API URL: " + err.Error()})
			return
		}
	}

	if err := h.nodeService.UpdateNode(c.Request.Context(), instance.ID, &node); err != nil {
		h.handleNodeError(c, err)
		return
	}

	c.JSON(http.StatusOK, node)
}

// DeleteNode deletes a node
func (h *NodeHandler) DeleteNode(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instance := h.getValidInstance(c)
	if instance == nil {
		return
	}

	nodeID := c.Param("nodeId")

	if err := h.nodeService.DeleteNode(c.Request.Context(), instance.ID, nodeID); err != nil {
		h.handleNodeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Node deleted successfully"})
}

// TestNodeConnection tests connectivity to a node
func (h *NodeHandler) TestNodeConnection(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instance := h.getValidInstance(c)
	if instance == nil {
		return
	}

	nodeID := c.Param("nodeId")
	node, err := h.nodeService.GetNode(c.Request.Context(), instance.ID, nodeID)
	if err != nil {
		h.handleNodeError(c, err)
		return
	}

	result, err := h.nodeService.TestNodeConnection(c.Request.Context(), node, h.guard)
	if err != nil {
		if errors.Is(err, services.ErrNodeDisabled) {
			c.JSON(http.StatusConflict, gin.H{
				"error": err.Error(),
				"code":  nodeDisabledCode,
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, result)
}

// handleNodeError maps service errors to HTTP responses
func (h *NodeHandler) handleNodeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrNodeNotFound):
		c.JSON(http.StatusNotFound, gin.H{
			"error": err.Error(),
			"code":  nodeNotFoundCode,
		})
	case errors.Is(err, services.ErrNodeOnStandardInstance):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error": err.Error(),
			"code":  nodeOnStandardInstanceCode,
		})
	case errors.Is(err, services.ErrNodeLimitExceeded):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error": err.Error(),
			"code":  nodeLimitExceededCode,
		})
	case errors.Is(err, services.ErrDuplicateNodeName):
		c.JSON(http.StatusConflict, gin.H{
			"error": err.Error(),
			"code":  duplicateNodeNameCode,
		})
	case errors.Is(err, services.ErrDuplicateNodeURL):
		c.JSON(http.StatusConflict, gin.H{
			"error": err.Error(),
			"code":  duplicateNodeURLCode,
		})
	case errors.Is(err, services.ErrNodeDisabled):
		c.JSON(http.StatusConflict, gin.H{
			"error": err.Error(),
			"code":  nodeDisabledCode,
		})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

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
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

// Machine-readable error codes
const (
	nodeNotFoundCode      = "node_not_found"
	nodeLimitExceededCode = "node_limit_reached"
	duplicateNodeNameCode = "duplicate_node_name"
	duplicateNodeURLCode  = "duplicate_node_url"
	nodeDisabledCode      = "node_disabled"
)

// NodeHandler handles node-related HTTP requests
type NodeHandler struct {
	nodeService     *services.NodeService
	instanceService instanceGetter
	guard           services.NodeGuard
	statusCache     *cache.NodeStatusCache
	// poller triggers an immediate cycle on node create/URL change (nil in
	// some tests).
	poller services.NodeProber
}

// instanceGetter fetches one instance by ID (*services.InstanceService
// satisfies it).
type instanceGetter interface {
	GetInstance(ctx context.Context, id string) (*models.Instance, error)
}

// nodeWithStatus is the wire shape of a node: its stored record plus the
// poller's current status (spec v3.0 §5.2 — "liste + statut courant").
type nodeWithStatus struct {
	models.Node
	Status *models.NodeStatusCache `json:"status,omitempty"`
}

// withStatus attaches the cached poller status to a node, omitting it when
// no cycle has run yet.
func (h *NodeHandler) withStatus(instanceID string, node *models.Node) nodeWithStatus {
	out := nodeWithStatus{Node: *node}
	if h.statusCache != nil {
		if status, ok := services.NodeStatusOf(node, h.statusCache, instanceID); ok {
			out.Status = &status
		}
	}
	return out
}

// updatedNode is the answer to an update: the node with its status, and the
// warning when the address it was just given does not answer.
type updatedNode struct {
	nodeWithStatus
	ConnectionWarning string `json:"connection_warning,omitempty"`
}

// connectionWarning tests a node just saved and returns a warning when it does
// not answer. That does not undo the save, since a node may be declared before
// it runs, but it must never read as a clean success (as for an instance).
func (h *NodeHandler) connectionWarning(ctx context.Context, node *models.Node) string {
	result, err := h.nodeService.TestNodeConnection(ctx, node, h.guard)
	// The only error is a disabled node's: it is not tested.
	if err != nil || result.Reachable {
		return ""
	}
	return "Node saved, but its Control API could not be reached: " + result.Error
}

// upsertNodeRequest is the wire format for POST/PUT node bodies. Enabled is a
// pointer so an omitted field can default to true on create (spec v3.0 §4)
// and be preserved on update instead of silently disabling the node.
type upsertNodeRequest struct {
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	GatewayURL    string   `json:"gateway_url"`
	ControlAPIURL string   `json:"control_api_url"`
	Tags          []string `json:"tags"`
	Enabled       *bool    `json:"enabled"`
}

// instanceTypeOf returns the instance type, defaulting to standard when the
// field is absent (retro-compatibility, spec v3.0 §3.7).
func instanceTypeOf(instance *models.Instance) string {
	if instance.Type == "" {
		return models.InstanceTypeStandard
	}
	return instance.Type
}

// NewNodeHandler creates a new node handler. instanceService is taken as the
// instanceGetter seam so tests can supply a fake; poller may be nil.
func NewNodeHandler(nodeService *services.NodeService, instanceService instanceGetter, cfg *config.Config, statusCache *cache.NodeStatusCache, poller services.NodeProber) *NodeHandler {
	return &NodeHandler{
		nodeService:     nodeService,
		instanceService: instanceService,
		guard: services.NodeGuard{
			AllowLoopback:  cfg.Node.AllowLoopback,
			TestTimeoutSec: cfg.Node.TestTimeoutSec,
			BlockCGNAT:     cfg.Node.BlockCGNAT,
			BlockedCIDRs:   cfg.Node.BlockedCIDRs,
		},
		statusCache: statusCache,
		poller:      poller,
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

	out := make([]nodeWithStatus, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, h.withStatus(instance.ID, n))
	}

	c.JSON(http.StatusOK, out)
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

	var req upsertNodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Spec v3.0 §4: control_api_url is required, gateway_url is optional.
	if req.ControlAPIURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "control API URL is required"})
		return
	}

	if err := h.guard.ValidateURL(req.ControlAPIURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid control API URL: " + err.Error()})
		return
	}

	if req.GatewayURL != "" {
		if err := h.guard.ValidateURL(req.GatewayURL); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid gateway URL: " + err.Error()})
			return
		}
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	node := models.Node{
		Name:          req.Name,
		Description:   req.Description,
		GatewayURL:    req.GatewayURL,
		ControlAPIURL: req.ControlAPIURL,
		Tags:          req.Tags,
		// Resolved here: an omitted field defaults to true, an explicit false
		// is honored (spec v3.0 §3.1 — disabling is a declared act).
		Enabled: enabled,
	}

	// Create node
	if err := h.nodeService.CreateNode(c.Request.Context(), instance.ID, &node); err != nil {
		h.handleNodeError(c, err)
		return
	}

	// Spec v3.0 §5.5: a freshly created node is probed immediately.
	if h.poller != nil {
		// The probe outlives the request, whose context ends with the response.
		go h.poller.ProbeNodeNow(context.WithoutCancel(c.Request.Context()), instance.ID, &node)
	}

	response := gin.H{"node": node}
	if warning := h.connectionWarning(c.Request.Context(), &node); warning != "" {
		response["connection_warning"] = warning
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

	c.JSON(http.StatusOK, h.withStatus(instance.ID, node))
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

	var req upsertNodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	stored, err := h.nodeService.GetNode(c.Request.Context(), instance.ID, nodeID)
	if err != nil {
		h.handleNodeError(c, err)
		return
	}

	// Spec v3.0 §4: control_api_url is required, gateway_url is optional.
	if req.ControlAPIURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "control API URL is required"})
		return
	}

	if err := h.guard.ValidateURL(req.ControlAPIURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid control API URL: " + err.Error()})
		return
	}

	if req.GatewayURL != "" {
		if err := h.guard.ValidateURL(req.GatewayURL); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid gateway URL: " + err.Error()})
			return
		}
	}

	// Merge onto the stored node: enabled is only changed when explicitly
	// provided, so a partial body never disables a node by accident.
	node := *stored
	node.Name = req.Name
	node.Description = req.Description
	node.ControlAPIURL = req.ControlAPIURL
	node.GatewayURL = req.GatewayURL
	if req.Tags != nil {
		node.Tags = req.Tags
	}
	if req.Enabled != nil {
		node.Enabled = *req.Enabled
	}
	node.ID = nodeID

	// Spec v3.0 §5.2: an URL change re-tests and resets the status. A change
	// of URLs (or re-enablement) triggers an immediate cycle.
	controlURLChanged := node.ControlAPIURL != stored.ControlAPIURL
	urlsChanged := controlURLChanged || node.GatewayURL != stored.GatewayURL
	reEnabled := node.Enabled && !stored.Enabled

	if err := h.nodeService.UpdateNode(c.Request.Context(), instance.ID, &node); err != nil {
		h.handleNodeError(c, err)
		return
	}

	if h.poller != nil && (urlsChanged || reEnabled) {
		// The probe outlives the request, whose context ends with the response.
		go h.poller.ProbeNodeNow(context.WithoutCancel(c.Request.Context()), instance.ID, &node)
	}

	var warning string
	if controlURLChanged || reEnabled {
		warning = h.connectionWarning(c.Request.Context(), &node)
	}

	c.JSON(http.StatusOK, updatedNode{
		nodeWithStatus:    h.withStatus(instance.ID, &node),
		ConnectionWarning: warning,
	})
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
	case errors.Is(err, services.ErrNodeLimitExceeded):
		c.JSON(http.StatusConflict, gin.H{
			"error": err.Error(),
			"code":  nodeLimitExceededCode,
		})
	case errors.Is(err, services.ErrDuplicateNodeName), errors.Is(err, services.ErrDuplicateNodeURL):
		code := duplicateNodeNameCode
		if errors.Is(err, services.ErrDuplicateNodeURL) {
			code = duplicateNodeURLCode
		}
		response := gin.H{
			"error": err.Error(),
			"code":  code,
		}
		// The UI names the node that holds the slot when the service could
		// read it (services.NodeConflictError).
		var conflict *services.NodeConflictError
		if errors.As(err, &conflict) && conflict.NodeName != "" {
			response["conflicting_node"] = conflict.NodeName
		}
		c.JSON(http.StatusConflict, response)
	case errors.Is(err, services.ErrNodeDisabled):
		c.JSON(http.StatusConflict, gin.H{
			"error": err.Error(),
			"code":  nodeDisabledCode,
		})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

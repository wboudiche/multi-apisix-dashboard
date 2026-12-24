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
	"net/url"
	"strings"
	"sync"
	"time"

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
	// adminAPIInUseCode: the Admin API given is another instance's, or one of
	// a cluster's servers'.
	adminAPIInUseCode = "admin_api_in_use"
	// differentConfigurationCode: the Admin API given to a server does not
	// hold its cluster's configuration.
	differentConfigurationCode = "different_configuration"
	// adminKeyRequiredCode: an Admin API was given to a server without its key.
	adminKeyRequiredCode = "admin_key_required"
	// adminAPINotAllowedCode: a data plane has no Admin API.
	adminAPINotAllowedCode = "admin_api_not_allowed"
	// nodesFromDNSCode: the nodes of the instance are found by DNS, and are
	// not to be edited.
	nodesFromDNSCode = "nodes_from_dns"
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
	// admin compares the Admin API given to a server with its cluster's (nil
	// in some tests: it is then left unverified).
	admin adminComparer
	// concurrency is how many nodes are tested at once.
	concurrency int
}

// adminComparer says whether a server's Admin API holds its cluster's
// configuration (*services.ClusterAdmin).
type adminComparer interface {
	Compare(ctx context.Context, instance *models.Instance, server *models.Node) services.ConfigMatch
}

// WithClusterAdmin has the Admin API given to a server compared with its
// cluster's before it is stored.
func (h *NodeHandler) WithClusterAdmin(admin adminComparer) *NodeHandler {
	h.admin = admin
	return h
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
	out := nodeWithStatus{Node: node.WithoutSecrets()}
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
	Name          string `json:"name"`
	Description   string `json:"description"`
	GatewayURL    string `json:"gateway_url"`
	ControlAPIURL string `json:"control_api_url"`
	// AdminAPIURL is a pointer so that an update that leaves it out, from a
	// client older than it, keeps the one stored.
	AdminAPIURL *string `json:"admin_api_url"`
	// AdminKey is the key of that Admin API. Empty on an update that leaves
	// the address as it is, the key stored is kept: it is never shown, so it
	// cannot be sent back.
	AdminKey string   `json:"admin_key"`
	Tags     []string `json:"tags"`
	Enabled  *bool    `json:"enabled"`
}

// trim takes away the spaces around what was typed or pasted: an address with
// one is not valid, and a name with one is not found by it.
func (r *upsertNodeRequest) trim() {
	r.Name = strings.TrimSpace(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	r.GatewayURL = strings.TrimSpace(r.GatewayURL)
	r.ControlAPIURL = strings.TrimSpace(r.ControlAPIURL)
	r.AdminKey = strings.TrimSpace(r.AdminKey)
}

// refusesFields refuses a request with no name, or whose addresses a node may
// not have.
func (h *NodeHandler) refusesFields(c *gin.Context, req *upsertNodeRequest) bool {
	req.trim()
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return true
	}
	return h.refusesURLs(c, req)
}

// refusesURLs refuses a request whose addresses a node may not have, and reports
// whether it did. Spec v3.0 §4: control_api_url is required, gateway_url is
// optional, as is admin_api_url.
func (h *NodeHandler) refusesURLs(c *gin.Context, req *upsertNodeRequest) bool {
	if req.ControlAPIURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "control API URL is required"})
		return true
	}
	for _, address := range []struct{ name, url string }{
		{"control API", req.ControlAPIURL},
		{"gateway", req.GatewayURL},
		{"admin API", req.adminAPIURL()},
	} {
		if address.url == "" {
			continue
		}
		if err := h.guard.ValidateURL(address.url); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid " + address.name + " URL: " + err.Error()})
			return true
		}
	}
	return false
}

// adminAPIURL is the Admin API address the request gives, "" when none.
func (r *upsertNodeRequest) adminAPIURL() string {
	if r.AdminAPIURL == nil {
		return ""
	}
	return strings.TrimSpace(*r.AdminAPIURL)
}

// refusesAdminKey gives a server the admin key of a request, the one it has when
// the request gives none, and refuses an Admin API with no key or a key with no
// Admin API (clusters spec §4.1). The key it has is its present address's: one
// that moves needs its key again, or the old one would be sent to the new
// address. It reports whether it did. node still has its present address.
func (h *NodeHandler) refusesAdminKey(c *gin.Context, instance *models.Instance, node *models.Node, adminURL, key string) bool {
	if key != "" || services.NormalizeAdminAPIURL(adminURL) != services.NormalizeAdminAPIURL(node.AdminAPIURL) {
		node.AdminKey = key
	}
	switch {
	case adminURL != "" && instance.IsControlPlaneOnly():
		// Refused for its address, by refusesAdminAPI.
		return false
	case adminURL != "" && node.AdminKey == "":
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "admin_key is required: it is the key of this node's Admin API",
			"code":  adminKeyRequiredCode,
		})
		return true
	case adminURL == "" && key != "":
		c.JSON(http.StatusBadRequest, gin.H{"error": "admin_key is the key of an Admin API: give admin_api_url too"})
		return true
	}
	return false
}

// refusesAdminAPI gives a server the Admin API of a request, if the cluster may be
// configured through it (clusters spec §4.2, §4.4). It answers the refusal,
// and reports whether there was one.
func (h *NodeHandler) refusesAdminAPI(c *gin.Context, instance *models.Instance, node *models.Node, adminURL string) bool {
	node.AdminAPIURL = adminURL
	services.VerifyAdminAPI(instance, node, false)
	if adminURL == "" {
		return false
	}
	if instance.IsControlPlaneOnly() {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "a node of a decoupled cluster has no Admin API",
			"code":  adminAPINotAllowedCode,
		})
		return true
	}
	ctx := c.Request.Context()
	if err := h.nodeService.CheckAdminAPIFree(ctx, adminURL, instance.ID, node.ID); err != nil {
		h.handleNodeError(c, err)
		return true
	}
	if h.admin == nil || services.NormalizeAdminAPIURL(adminURL) == services.NormalizeAdminAPIURL(instance.AdminAPIURL) {
		return false
	}
	switch h.admin.Compare(ctx, instance, node) {
	case services.ConfigDifferent:
		c.JSON(http.StatusConflict, gin.H{
			"error": "this Admin API does not have the same configuration as the cluster",
			"code":  differentConfigurationCode,
		})
		return true
	case services.ConfigSame:
		services.VerifyAdminAPI(instance, node, true)
	}
	return false
}

// NewNodeHandler creates a new node handler. instanceService is taken as the
// instanceGetter seam so tests can supply a fake; poller may be nil.
func NewNodeHandler(nodeService *services.NodeService, instanceService instanceGetter, cfg *config.Config, statusCache *cache.NodeStatusCache, poller services.NodeProber) *NodeHandler {
	return &NodeHandler{
		nodeService:     nodeService,
		instanceService: instanceService,
		guard: services.NodeGuard{
			AllowLoopback: cfg.Node.AllowLoopback,
			Timeout:       time.Duration(cfg.Node.TestTimeoutSec) * time.Second,
			BlockCGNAT:    cfg.Node.BlockCGNAT,
			BlockedCIDRs:  cfg.Node.BlockedCIDRs,
			// Its tests are a caller's, within the dashboard's ceiling (#330).
			ProbeSlots: true,
		},
		statusCache: statusCache,
		poller:      poller,
		concurrency: max(1, cfg.Node.PollConcurrency),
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

// getEditableInstance is getValidInstance for a request that changes nodes:
// those found by DNS are not to be.
func (h *NodeHandler) getEditableInstance(c *gin.Context) *models.Instance {
	instance := h.getValidInstance(c)
	if instance.NodesFromDNS() {
		h.handleNodeError(c, services.ErrNodesFromDNS)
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

	list, err := h.nodeService.NodesOf(c.Request.Context(), instance)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	out := make([]nodeWithStatus, 0, len(list.Nodes))
	for _, n := range list.Nodes {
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

	instance := h.getEditableInstance(c)
	if instance == nil {
		return
	}

	var req upsertNodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.refusesFields(c, &req) {
		return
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

	if h.refusesAdminKey(c, instance, &node, req.adminAPIURL(), req.AdminKey) || h.refusesAdminAPI(c, instance, &node, req.adminAPIURL()) {
		return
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

	response := gin.H{"node": node.WithoutSecrets()}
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

	instance := h.getEditableInstance(c)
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

	if h.refusesFields(c, &req) {
		return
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
	adminURL := stored.AdminAPIURL
	if req.AdminAPIURL != nil {
		adminURL = req.adminAPIURL()
	}
	if h.refusesAdminKey(c, instance, &node, adminURL, req.AdminKey) {
		return
	}
	adminURLChanged := adminURL != stored.AdminAPIURL
	if adminURLChanged && h.refusesAdminAPI(c, instance, &node, adminURL) {
		return
	}

	// Spec v3.0 §5.2: an URL change re-tests and resets the status. A change
	// of URLs (or re-enablement) triggers an immediate cycle.
	controlURLChanged := node.ControlAPIURL != stored.ControlAPIURL
	urlsChanged := controlURLChanged || adminURLChanged || node.GatewayURL != stored.GatewayURL
	reEnabled := node.Enabled && !stored.Enabled

	if err := h.nodeService.UpdateNode(c.Request.Context(), instance.ID, &node); err != nil {
		h.handleNodeError(c, err)
		return
	}

	if h.poller != nil && (urlsChanged || reEnabled || node.AdminKey != stored.AdminKey) {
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

	instance := h.getEditableInstance(c)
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

// resolvedNode is an address found by DNS, and whether its Control API answers.
type resolvedNode struct {
	Address   string `json:"address"`
	Reachable bool   `json:"reachable"`
	Error     string `json:"error,omitempty"`
}

// ResolveNodes finds the nodes a DNS name would give an instance, before it is
// saved (clusters spec §5.1). A 200 whatever was found, with the problem in it
// when nothing was.
func (h *NodeHandler) ResolveNodes(c *gin.Context) {
	if middleware.GetRole(c) != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}
	var req nodeDNSFields
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	instance := &models.Instance{NodeSource: models.NodeSourceDNS}
	if err := req.applyTo(instance); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()
	list := h.nodeService.DNS().Resolve(ctx, instance)
	found := make([]resolvedNode, len(list.Nodes))
	slots := make(chan struct{}, h.concurrency)
	var wg sync.WaitGroup
	for i, node := range list.Nodes {
		if address, err := url.Parse(node.ControlAPIURL); err == nil {
			found[i].Address = address.Hostname()
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			// The only error is a disabled node's.
			result, err := h.nodeService.TestNodeConnection(ctx, node, h.guard)
			if err != nil {
				return
			}
			found[i].Reachable, found[i].Error = result.Reachable, result.Error
		})
	}
	wg.Wait()
	c.JSON(http.StatusOK, gin.H{
		"nodes":    found,
		"left_out": list.LeftOut,
		"problem":  list.Problem,
		"detail":   list.Detail,
	})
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
	case errors.Is(err, services.ErrAdminAPIInUse):
		c.JSON(http.StatusConflict, adminAPIInUseBody(err))
	case errors.Is(err, services.ErrNodesFromDNS):
		c.JSON(http.StatusConflict, gin.H{
			"error": err.Error(),
			"code":  nodesFromDNSCode,
		})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// adminAPIInUseBody is the refusal of an Admin API that is already used.
func adminAPIInUseBody(err error) gin.H {
	body := gin.H{"error": err.Error(), "code": adminAPIInUseCode}
	var inUse *services.AdminAPIInUseError
	if errors.As(err, &inUse) {
		body["conflicting_instance"] = inUse.InstanceName
	}
	return body
}

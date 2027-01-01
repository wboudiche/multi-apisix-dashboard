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
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/probe"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"

	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
)

// Machine-readable codes on 409 responses, so the UI can tell a hard rejection
// from a conflict the operator is allowed to confirm past.
const (
	duplicateInstanceNameCode   = "duplicate_instance_name"
	duplicateAdminAPIURLCode    = "duplicate_admin_api_url"
	instanceHasDependenciesCode = "instance_has_dependencies"
	instanceHasNodesCode        = "instance_has_nodes"
	// adminAPINotANodeCode: the Admin API given to a cluster is none of its
	// nodes', so its key is not known.
	adminAPINotANodeCode = "admin_api_not_a_node"
	// adminKeyOfNodeCode: a key was given to a cluster whose Admin API is a
	// node's, which has its own.
	adminKeyOfNodeCode = "admin_key_of_node"
)

type InstanceHandler struct {
	instanceService *services.InstanceService
	authService     *services.AuthService
	teamService     *services.TeamService
	nodeService     *services.NodeService
	nodeStatusCache *cache.NodeStatusCache
	idpService      *services.IdPService
	groupingService *services.InstanceGroupingService
	// healthChecks is the checks of /instances/health under way, one for each
	// instance whoever asks (connectivityOf).
	healthChecks singleflight.Group
}

func NewInstanceHandler(instanceService *services.InstanceService, authService *services.AuthService, teamService *services.TeamService, nodeService *services.NodeService, nodeStatusCache *cache.NodeStatusCache, idpService *services.IdPService, groupingService *services.InstanceGroupingService) *InstanceHandler {
	return &InstanceHandler{
		instanceService: instanceService,
		authService:     authService,
		teamService:     teamService,
		nodeService:     nodeService,
		nodeStatusCache: nodeStatusCache,
		idpService:      idpService,
		groupingService: groupingService,
	}
}

// forgetIdPClients drops the OIDC client registry entries of a deleted
// instance and unlinks it from every Keycloak connection. The instance is
// already gone: a failure is logged, not returned, as for the ownership
// records the proxy cleans up after a delete.
func (h *InstanceHandler) forgetIdPClients(c *gin.Context, instanceID string) {
	if h.idpService == nil {
		return
	}
	ctx, cancel := ownershipWriteContext(c.Request.Context())
	defer cancel()
	if _, err := h.idpService.ForgetInstance(ctx, instanceID); err != nil {
		log.Printf("[instance %s] was deleted, but its OIDC clients could not be forgotten: %v", instanceID, err)
	}
}

type CreateInstanceRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	AdminAPIURL string `json:"admin_api_url" binding:"required"`
	AdminKey    string `json:"admin_key" binding:"required"`
	GatewayURL  string `json:"gateway_url"`
	// Optional; see models.Instance.ControlAPIURL.
	ControlAPIURL string `json:"control_api_url"`
	// Deployment type, spec v3.0 §3.7: standard (default) or decoupled. The
	// dashboard cannot detect the architecture, so it is declared.
	Type string `json:"type"`
	// NodeSource is none (default), static or dns for a standard instance,
	// which the last two make a cluster; a decoupled one is always a cluster.
	NodeSource string `json:"node_source"`
	nodeDNSFields
	groupFields
	// A pointer so that an omitted is_active can be defaulted rather than read
	// as false. An inactive instance cannot be proxied to at all (see
	// ProxyRequest), so registering one without saying otherwise used to
	// produce an instance that was dead on arrival.
	IsActive *bool `json:"is_active"`
}

type UpdateInstanceRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	AdminAPIURL string `json:"admin_api_url"`
	AdminKey    string `json:"admin_key"`
	// Pointers for the same reason is_active is one, and for one more: a
	// gateway can stop exposing its control API, and a cluster lose its load
	// balancer, so an empty address has to mean "remove the one held" rather
	// than "say nothing about it". The fields above cannot be cleared at all,
	// which is a wart these do not copy (#281).
	GatewayURL    *string `json:"gateway_url"`
	ControlAPIURL *string `json:"control_api_url"`
	// A pointer so that omitting is_active leaves the stored value alone,
	// consistent with every other field in UpdateInstance. As a plain bool an
	// absent field bound to false, so a partial update meaning to change only
	// the name also disabled the instance.
	IsActive *bool `json:"is_active"`
	// Deployment type, spec v3.0 §3.7. A pointer so an omitted field leaves
	// the stored type alone. Moving decoupled → standard is refused while
	// nodes are attached (spec v3.0 §4).
	Type *string `json:"type"`
	// NodeSource, as in CreateInstanceRequest; nil leaves it alone. A cluster
	// that has nodes entered by hand is made a single instance, or one whose
	// nodes are found by DNS, only with DropStaticNodes, which deletes them.
	NodeSource      *string `json:"node_source"`
	DropStaticNodes bool    `json:"drop_static_nodes"`
	nodeDNSFields
	groupFields
}

// groupFields is where an instance is, in a request: see models.Instance. nil
// leaves what the instance has, and an empty value takes it away.
type groupFields struct {
	DepartmentID *string `json:"department_id"`
	RegionID     *string `json:"region_id"`
	City         *string `json:"city"`
}

// applyGroups writes the groups and the city of a request onto an instance. It
// answers false once it has refused them.
func (h *InstanceHandler) applyGroups(c *gin.Context, instance *models.Instance, f groupFields) bool {
	for _, group := range []struct {
		mode      string
		held, new *string
	}{
		{models.GroupingModeDepartment, &instance.DepartmentID, f.DepartmentID},
		{models.GroupingModeRegion, &instance.RegionID, f.RegionID},
	} {
		// The group held is not checked: it may be no more, which must not
		// stop an edit of something else that sends it back.
		if group.new == nil || *group.new == *group.held {
			continue
		}
		if *group.new != "" {
			if err := h.groupingService.CheckGroup(c.Request.Context(), group.mode, *group.new); err != nil {
				var refused *services.GroupingError
				if errors.As(err, &refused) {
					c.JSON(http.StatusBadRequest, groupingRefusal(refused))
				} else {
					c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load the groups"})
				}
				return false
			}
		}
		*group.held = *group.new
	}
	if f.City != nil {
		city := strings.TrimSpace(*f.City)
		if utf8.RuneCountInString(city) > services.MaxCityLength {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": fmt.Sprintf("city must be at most %d characters", services.MaxCityLength),
			})
			return false
		}
		instance.City = city
	}
	return true
}

// nodeDNSFields is how the nodes of an instance are found by DNS, in a request:
// see models.Instance. nil leaves what the instance has.
type nodeDNSFields struct {
	NodeDNS            *string `json:"node_dns"`
	NodeDNSScheme      *string `json:"node_dns_scheme"`
	NodeDNSGatewayPort *int    `json:"node_dns_gateway_port"`
}

// applyTo writes the fields onto an instance, whose node source is settled: one
// whose nodes are not found by DNS has none. An error is the caller's mistake.
func (f nodeDNSFields) applyTo(instance *models.Instance) error {
	if !instance.NodesFromDNS() {
		instance.HideNodeDNS()
		return nil
	}
	if f.NodeDNS != nil {
		instance.NodeDNS = strings.TrimSpace(*f.NodeDNS)
	}
	if f.NodeDNSScheme != nil {
		instance.NodeDNSScheme = *f.NodeDNSScheme
	}
	if f.NodeDNSGatewayPort != nil {
		instance.NodeDNSGatewayPort = *f.NodeDNSGatewayPort
	}
	if instance.NodeDNSScheme == "" {
		instance.NodeDNSScheme = models.NodeDNSSchemeHTTP
	}
	if instance.NodeDNSScheme != models.NodeDNSSchemeHTTP && instance.NodeDNSScheme != models.NodeDNSSchemeHTTPS {
		return errors.New("node_dns_scheme must be http or https")
	}
	if instance.NodeDNSGatewayPort < 0 || instance.NodeDNSGatewayPort > 65535 {
		return errors.New("node_dns_gateway_port must be a port, from 1 to 65535")
	}
	_, _, err := services.SplitNodeDNS(instance.NodeDNS)
	return err
}

// nodeSourceFor is the node source an instance of this type is given, from the
// one asked for ("" when none was). An error is the caller's mistake.
func nodeSourceFor(instanceType, asked string) (string, error) {
	switch asked {
	case "":
		if instanceType == models.InstanceTypeDecoupled {
			return models.NodeSourceStatic, nil
		}
		return models.NodeSourceNone, nil
	case models.NodeSourceNone:
		if instanceType == models.InstanceTypeDecoupled {
			return "", errors.New("a decoupled instance is always a cluster: node_source cannot be none")
		}
		return asked, nil
	case models.NodeSourceStatic, models.NodeSourceDNS:
		return asked, nil
	}
	return "", errors.New("node_source must be none, static or dns")
}

// applyAddress writes an update's optional address over the one held: the
// address when one is given, nothing when the field is absent, and an empty
// address - there is none any more - when it is given empty.
func applyAddress(held, update *string) {
	if update == nil {
		return
	}
	*held = *update
}

type SetUserInstanceRoleRequest struct {
	Role string `json:"role" binding:"required"`
	// TeamIDs are the teams the user works for on the instance (#301).
	TeamIDs []string `json:"team_ids"`
	// TeamID is what a client from before the list sends: one team.
	TeamID string `json:"team_id"`
	// TeamRoles is the role in some of the teams; the others take Role
	// (#394). A client from before it sends none, and means Role
	// in every team.
	TeamRoles map[string]string `json:"team_roles"`
}

// assignment is what the request asks to store: its teams, the role in each,
// and the role of the assignment - instance_admin, or the strongest team
// role. A team_roles entry for a team the request does not hold, or with a
// role a team cannot hold, is refused rather than dropped: it is a request
// for something else than what would be stored.
func (r SetUserInstanceRoleRequest) assignment() ([]string, map[string]string, string, error) {
	teams := r.teams()
	if r.Role == models.RoleInstanceAdmin {
		if len(r.TeamRoles) > 0 {
			return nil, nil, "", errors.New("team_roles is for developer and viewer assignments, not an instance admin")
		}
		return teams, nil, r.Role, nil
	}
	for id, role := range r.TeamRoles {
		if !slices.Contains(teams, id) {
			return nil, nil, "", fmt.Errorf("team_roles names %s, which is not one of the assignment's teams", id)
		}
		if !models.IsTeamRole(role) {
			return nil, nil, "", fmt.Errorf("team_roles: the role in %s must be developer or viewer", id)
		}
	}
	roles := models.TeamRolesFor(teams, r.TeamRoles, r.Role)
	role := r.Role
	if strongest := models.StrongestRole(roles); strongest != "" {
		role = strongest
	}
	return teams, roles, role, nil
}

// teams is the list the request asks for: team_ids, or the single team_id of a
// client that does not send a list. Where a list is sent it counts, as it does
// when a record is read.
//
// The request is taken at its word: team_id alone means that one team, and
// replaces whatever the assignment held. Guessing instead that a one-team
// client meant "and the others too" made the answer depend on what was stored
// and left no way to narrow a list to one team. A client that shows an
// assignment and saves it back has to send the list it read - the Users page
// does.
func (r SetUserInstanceRoleRequest) teams() []string {
	return models.TeamIDsFrom(r.TeamIDs, r.TeamID)
}

// roleNeedsTeam reports whether an assignment with this role is nothing
// without a team. For a developer or a viewer the teams are the whole of what
// they can see; an instance admin is not tied to one.
func roleNeedsTeam(role string) bool {
	return role == models.RoleDeveloper || role == models.RoleViewer
}

// InstanceResponse is an instance plus any non-fatal advisory about it. The
// instance fields are inlined, so existing clients see the shape they always saw.
type InstanceResponse struct {
	*models.Instance
	// ConnectionWarning is set when the instance was saved but its Admin API did
	// not answer, so the caller can say so instead of reporting a clean success.
	ConnectionWarning string `json:"connection_warning,omitempty"`
}

// isForced reports whether the caller explicitly confirmed an operation that
// would otherwise be held back by a conflict or dependency check.
func isForced(c *gin.Context) bool {
	return c.Query("force") == "true"
}

// connectionWarning probes the instance's Admin API and returns a human-readable
// warning when it cannot be reached. An unreachable gateway does not block the
// save - operators legitimately register an instance before it is running - but
// it must never be reported as a clean success.
func (h *InstanceHandler) connectionWarning(c *gin.Context, instance *models.Instance) string {
	if err := h.instanceService.TestConnection(c.Request.Context(), instance); err != nil {
		return "Instance saved, but its Admin API could not be reached: " + err.Error()
	}
	return ""
}

// CreateInstance creates a new APISIX instance (super_admin only)
func (h *InstanceHandler) CreateInstance(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	var req CreateInstanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// binding:"required" rejects "" but accepts "   ", which normalizes to empty
	// and is then exempt from every name comparison - so blank-named instances
	// would stack up as indistinguishable rows and never collide with anything.
	if services.NormalizeInstanceName(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Name must not be blank"})
		return
	}

	// A duplicate name is a hard rejection, so report it before the Admin API URL
	// warning - otherwise the operator confirms past the warning only to be
	// stopped by the name anyway. CreateInstance re-checks this authoritatively.
	nameConflict, err := h.instanceService.FindNameConflict(c.Request.Context(), req.Name, "")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if nameConflict != nil {
		c.JSON(http.StatusConflict, gin.H{
			"error": services.ErrDuplicateInstanceName.Error(),
			"code":  duplicateInstanceNameCode,
		})
		return
	}

	// Spec v3.0 §3.7: the deployment type is declared, never detected. An
	// absent field means standard (retro-compatibility with existing rows).
	instanceType := req.Type
	if instanceType == "" {
		instanceType = models.InstanceTypeStandard
	}
	if instanceType != models.InstanceTypeStandard && instanceType != models.InstanceTypeDecoupled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "type must be standard or decoupled"})
		return
	}

	nodeSource, err := nodeSourceFor(instanceType, req.NodeSource)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	instance := &models.Instance{
		Name:          req.Name,
		Description:   req.Description,
		AdminAPIURL:   req.AdminAPIURL,
		ControlAPIURL: req.ControlAPIURL,
		AdminKey:      req.AdminKey,
		GatewayURL:    req.GatewayURL,
		Type:          instanceType,
		NodeSource:    nodeSource,
		// A newly registered instance is active unless the caller says not to.
		IsActive: req.IsActive == nil || *req.IsActive,
	}
	if err := req.nodeDNSFields.applyTo(instance); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if !h.applyGroups(c, instance, req.groupFields) {
		return
	}

	// Refused outright, so reported before the warning below: confirming past
	// that one would not save it.
	if h.refusesAdminAPI(c, instance) {
		return
	}

	// Two instances may legitimately address one gateway with different admin
	// keys, so a shared Admin API URL is a warning the caller confirms, not an error.
	if !isForced(c) {
		conflict, err := h.instanceService.FindAdminAPIURLConflict(c.Request.Context(), req.AdminAPIURL, "")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if conflict != nil {
			c.JSON(http.StatusConflict, gin.H{
				"error":                "Another instance already uses this Admin API URL",
				"code":                 duplicateAdminAPIURLCode,
				"conflicting_instance": conflict.Name,
			})
			return
		}
	}

	if err := h.instanceService.CreateInstance(c.Request.Context(), instance); err != nil {
		if errors.Is(err, services.ErrDuplicateInstanceName) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": duplicateInstanceNameCode})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	warning := h.connectionWarning(c, instance)

	// Don't return admin key in response
	instance.AdminKey = ""
	c.JSON(http.StatusCreated, InstanceResponse{Instance: instance, ConnectionWarning: warning})
}

// trimInstance takes away what a role may not read of an instance: its key, for
// everyone, and where its nodes are, for anyone but a super admin.
func trimInstance(instance *models.Instance, role string) {
	instance.AdminKey = ""
	if role != models.RoleSuperAdmin {
		instance.HideNodeDNS()
	}
}

// ListInstances lists all instances
func (h *InstanceHandler) ListInstances(c *gin.Context) {
	role := middleware.GetRole(c)
	userID := middleware.GetUserID(c)

	instances, err := h.instanceService.ListInstances(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Filter instances based on role
	if role == models.RoleSuperAdmin {
		// Super admin sees all
		for _, i := range instances {
			h.resolveDeployment(c.Request.Context(), i)
			trimInstance(i, role)
		}
		c.JSON(http.StatusOK, instances)
		return
	}

	// Other users only see instances they have access to
	userInstances, err := h.authService.GetUserInstances(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	allowedIDs := make(map[string]bool)
	for _, ui := range userInstances {
		allowedIDs[ui.InstanceID] = true
	}

	filtered := make([]*models.Instance, 0)
	for _, i := range instances {
		if allowedIDs[i.ID] {
			h.resolveDeployment(c.Request.Context(), i)
			trimInstance(i, role)
			filtered = append(filtered, i)
		}
	}

	c.JSON(http.StatusOK, filtered)
}

// GetInstance gets a specific instance
func (h *InstanceHandler) GetInstance(c *gin.Context) {
	instanceID := c.Param("id")

	instance, err := h.instanceService.GetInstance(c.Request.Context(), instanceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if instance == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found"})
		return
	}

	// Check access
	if !h.hasAccess(c, instanceID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	h.resolveDeployment(c.Request.Context(), instance)
	trimInstance(instance, middleware.GetRole(c))
	c.JSON(http.StatusOK, instance)
}

// UpdateInstance updates an instance (super_admin only)
func (h *InstanceHandler) UpdateInstance(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instanceID := c.Param("id")

	instance, err := h.instanceService.GetInstance(c.Request.Context(), instanceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if instance == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found"})
		return
	}

	var req UpdateInstanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.Name != "" {
		if services.NormalizeInstanceName(req.Name) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Name must not be blank"})
			return
		}

		// Uniqueness is new, so etcd may already hold instances that collide -
		// created before this check existed, or by two admins racing. The edit
		// form resubmits the instance's own name on every save, so without this
		// exemption both of those instances become permanently un-editable:
		// changing an admin key would be refused because of a *different* row,
		// and unlike the URL check there is no force to get past it. A rename
		// that does not actually change the name cannot make things worse.
		renaming := services.NormalizeInstanceName(req.Name) !=
			services.NormalizeInstanceName(instance.Name)

		if renaming {
			nameConflict, err := h.instanceService.FindNameConflict(c.Request.Context(), req.Name, instanceID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			if nameConflict != nil {
				c.JSON(http.StatusConflict, gin.H{
					"error": services.ErrDuplicateInstanceName.Error(),
					"code":  duplicateInstanceNameCode,
				})
				return
			}
		}
	}

	// Only an edit that actually changes the URL can introduce a new collision.
	// Re-warning about an unchanged URL would block every unrelated edit to an
	// instance that already shares a gateway - a conflict already confirmed once.
	urlChanged := req.AdminAPIURL != "" &&
		services.NormalizeAdminAPIURL(req.AdminAPIURL) != services.NormalizeAdminAPIURL(instance.AdminAPIURL)

	hadServers := instance.HasDeclaredServers()

	if req.Name != "" {
		instance.Name = req.Name
	}
	if req.Description != "" {
		instance.Description = req.Description
	}
	if req.AdminAPIURL != "" {
		instance.AdminAPIURL = req.AdminAPIURL
	}
	if req.AdminKey != "" {
		instance.AdminKey = req.AdminKey
	}
	applyAddress(&instance.GatewayURL, req.GatewayURL)
	applyAddress(&instance.ControlAPIURL, req.ControlAPIURL)
	if req.IsActive != nil {
		instance.IsActive = *req.IsActive
	}
	if !h.applyGroups(c, instance, req.groupFields) {
		return
	}
	dropNodes, ok := h.applyDeployment(c, instance, &req)
	if !ok {
		return
	}

	if instance.HasDeclaredServers() && h.refusesClusterKey(c, instance, req.AdminKey, urlChanged) {
		return
	}

	// Read on the instance as it is to be saved: what it may not share depends
	// on its deployment.
	if (urlChanged || (instance.HasDeclaredServers() && !hadServers)) && h.refusesAdminAPI(c, instance) {
		return
	}
	if urlChanged && !isForced(c) {
		conflict, err := h.instanceService.FindAdminAPIURLConflict(c.Request.Context(), req.AdminAPIURL, instanceID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if conflict != nil {
			c.JSON(http.StatusConflict, gin.H{
				"error":                "Another instance already uses this Admin API URL",
				"code":                 duplicateAdminAPIURLCode,
				"conflicting_instance": conflict.Name,
			})
			return
		}
	}

	if err := h.instanceService.UpdateInstance(c.Request.Context(), instance); err != nil {
		if errors.Is(err, services.ErrDuplicateInstanceName) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": duplicateInstanceNameCode})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if err := h.settleNodes(c.Request.Context(), instanceID, dropNodes, instance.IsControlPlaneOnly()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Instance saved, but not its nodes: " + err.Error()})
		return
	}

	warning := h.connectionWarning(c, instance)

	h.resolveDeployment(c.Request.Context(), instance)
	instance.AdminKey = ""
	c.JSON(http.StatusOK, InstanceResponse{Instance: instance, ConnectionWarning: warning})
}

// refusesClusterKey gives a cluster of servers entered by hand the key of its own
// Admin API, which is the key of the server that has it: the cluster has none of
// its own (clusters spec §4.1). It refuses another key for that server, and an
// address that is no server's when its key is not given: the key held is another
// address's. It reports whether it answered.
func (h *InstanceHandler) refusesClusterKey(c *gin.Context, instance *models.Instance, givenKey string, urlChanged bool) bool {
	server, err := h.nodeService.ServerWithAdminAPI(c.Request.Context(), instance.ID, instance.AdminAPIURL)
	switch {
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return true
	case server == nil && urlChanged && givenKey == "":
		c.JSON(http.StatusConflict, gin.H{
			"error": "this Admin API is not one of the cluster's nodes'",
			"code":  adminAPINotANodeCode,
		})
		return true
	case server == nil || server.AdminKey == "":
		return false
	case givenKey != "" && givenKey != server.AdminKey:
		c.JSON(http.StatusConflict, gin.H{
			"error": "this Admin API is node " + server.Name + "'s: change the key on that node",
			"code":  adminKeyOfNodeCode,
		})
		return true
	}
	instance.AdminKey = server.AdminKey
	return false
}

// refusesAdminAPI refuses an instance an Admin API it may not share with
// another (clusters spec §4.4), and reports whether it answered.
func (h *InstanceHandler) refusesAdminAPI(c *gin.Context, instance *models.Instance) bool {
	err := h.nodeService.CheckInstanceAdminAPIFree(c.Request.Context(), instance)
	switch {
	case err == nil:
		return false
	case errors.Is(err, services.ErrAdminAPIInUse):
		c.JSON(http.StatusConflict, adminAPIInUseBody(err))
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
	return true
}

// applyDeployment writes an update's type and node source onto an instance
// (clusters spec §3.3), and says whether its nodes are to be deleted once it
// is saved. Not ok: the refusal was answered.
func (h *InstanceHandler) applyDeployment(c *gin.Context, instance *models.Instance, req *UpdateInstanceRequest) (dropNodes, ok bool) {
	if req.Type == nil && req.NodeSource == nil && req.nodeDNSFields == (nodeDNSFields{}) {
		return false, true
	}
	wasDecoupled := instance.IsControlPlaneOnly()
	instanceType := instance.DeploymentType()
	if req.Type != nil {
		instanceType = *req.Type
	}
	if instanceType != models.InstanceTypeStandard && instanceType != models.InstanceTypeDecoupled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "type must be standard or decoupled"})
		return false, false
	}

	nodes, err := h.nodeService.StoredNodes(c.Request.Context(), instance.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return false, false
	}
	hasNodes := len(nodes) > 0

	// What is not asked for stays, as long as it fits the type.
	asked := ""
	if req.NodeSource != nil {
		asked = *req.NodeSource
	} else if instanceType == instance.DeploymentType() || instance.NodesFromDNS() {
		asked = instance.Source(hasNodes)
	}
	source, err := nodeSourceFor(instanceType, asked)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return false, false
	}

	becomesStandard := wasDecoupled && instanceType == models.InstanceTypeStandard
	// The nodes entered by hand are of use to no other source.
	leavesNodes := hasNodes && source != models.NodeSourceStatic
	if hasNodes && (becomesStandard || (leavesNodes && !req.DropStaticNodes)) {
		c.JSON(http.StatusConflict, gin.H{
			"error": "instance still has nodes attached; remove them first",
			"code":  instanceHasNodesCode,
		})
		return false, false
	}

	instance.Type, instance.NodeSource = instanceType, source
	if err := req.nodeDNSFields.applyTo(instance); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return false, false
	}
	return leavesNodes, true
}

// settleNodes does what a saved instance asks of its nodes: those entered by
// hand go when it leaves them, and those of a decoupled instance have no Admin
// API. The same request made again finishes what a failure left: the nodes to
// drop are still there, and a decoupled instance's are read at each of its
// updates, not only at the one that made it so, which the next one cannot tell.
// Another Admin API asks nothing here: a server says which one it was verified
// against (services.AdminAPIVerified).
func (h *InstanceHandler) settleNodes(ctx context.Context, instanceID string, drop, decoupled bool) error {
	switch {
	case drop:
		return h.nodeService.CascadeDeleteNodes(ctx, instanceID)
	case decoupled:
		return h.nodeService.DropAdminAPIs(ctx, instanceID)
	}
	return nil
}

// resolveDeployment has an instance say its type, and where its nodes come
// from, when its record does not: one written before records did.
func (h *InstanceHandler) resolveDeployment(ctx context.Context, instance *models.Instance) {
	instance.Type = instance.DeploymentType()
	if instance.NodeSource != "" {
		return
	}
	nodes, _ := h.nodeService.StoredNodes(ctx, instance.ID)
	instance.NodeSource = instance.Source(len(nodes) > 0)
}

// GetInstanceDependencies reports what still references an instance, so the UI
// can show the blast radius before asking the operator to confirm a delete
// (super_admin only)
func (h *InstanceHandler) GetInstanceDependencies(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instance, err := h.instanceService.GetInstance(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if instance == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found"})
		return
	}

	deps, err := h.instanceService.GetInstanceDependencies(c.Request.Context(), instance)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, deps)
}

// DeleteInstance deletes an instance (super_admin only)
func (h *InstanceHandler) DeleteInstance(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	instanceID := c.Param("id")

	instance, err := h.instanceService.GetInstance(c.Request.Context(), instanceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if instance == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found"})
		return
	}

	// Report the blast radius before destroying anything. The caller retries with
	// ?force=true once the operator has seen what would be orphaned.
	if !isForced(c) {
		deps, err := h.instanceService.GetInstanceDependencies(c.Request.Context(), instance)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if deps.RequiresConfirmation() {
			c.JSON(http.StatusConflict, gin.H{
				"error":        "Instance still has attached resources",
				"code":         instanceHasDependenciesCode,
				"dependencies": deps,
			})
			return
		}
	}

	if err := h.instanceService.DeleteInstance(c.Request.Context(), instanceID); err != nil {
		// A later cleanup failed after the instance itself went: its clients
		// are forgotten all the same.
		if gone, gerr := h.instanceService.GetInstance(c.Request.Context(), instanceID); gerr == nil && gone == nil {
			h.forgetIdPClients(c, instanceID)
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	h.forgetIdPClients(c, instanceID)

	c.JSON(http.StatusOK, gin.H{"message": "Instance deleted"})
}

// TestConnection tests instance connectivity
func (h *InstanceHandler) TestConnection(c *gin.Context) {
	instanceID := c.Param("id")

	instance, err := h.instanceService.GetInstance(c.Request.Context(), instanceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if instance == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found"})
		return
	}

	// Check access
	if !h.hasAccess(c, instanceID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	err = h.instanceService.TestConnection(c.Request.Context(), instance)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Connection failed", "details": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "connected"})
}

// SetUserInstanceRole assigns a role to a user for an instance (super_admin only)
// isAssignableInstanceRole reports whether role can be held on a single
// instance.
//
// super_admin is deliberately not one of them: it is a global role read from
// the JWT and never narrowed by an instance assignment, so recording it here
// would describe something the rest of the system does not honour. The roles
// below are exactly the three the Users screen offers.
func isAssignableInstanceRole(role string) bool {
	switch role {
	case models.RoleInstanceAdmin, models.RoleDeveloper, models.RoleViewer:
		return true
	default:
		return false
	}
}

func (h *InstanceHandler) SetUserInstanceRole(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	userID := c.Param("user_id")
	instanceID := c.Param("instance_id")

	// An empty segment produces a key with a doubled separator
	// (/user_instances//<instance>), which nothing can look up again. The
	// existence checks below would catch it anyway; this reports it as the
	// malformed request it is rather than as a missing user.
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(instanceID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id and instance_id are required"})
		return
	}

	var req SetUserInstanceRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if !isAssignableInstanceRole(req.Role) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid role: expected instance_admin, developer or viewer",
		})
		return
	}

	// The team is already checked below; the user and the instance were not,
	// so a role could be recorded against ids that refer to nothing. Such a
	// record is invisible to the user it names and survives until someone
	// notices it by hand.
	if _, err := h.authService.GetUser(c.Request.Context(), userID); err != nil {
		if errors.Is(err, services.ErrUserNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	instance, err := h.instanceService.GetInstance(c.Request.Context(), instanceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if instance == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instance not found"})
		return
	}

	teamIDs, teamRoles, assignedRole, err := req.assignment()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if roleNeedsTeam(req.Role) && len(teamIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one team is required for developer and viewer roles: team_ids, or team_id for a single team"})
		return
	}
	// Every one of them: a team that does not exist would be a boundary around
	// nothing, and the assignment would look made.
	for _, teamID := range teamIDs {
		team, err := h.teamService.GetTeam(c.Request.Context(), teamID)
		if err != nil {
			// Not "not found": a read that failed says nothing about the
			// team, and an admin told it is gone would take it off the list.
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if team == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid team: " + teamID + " not found"})
			return
		}
	}

	ui := &models.UserInstance{
		UserID:     userID,
		InstanceID: instanceID,
		TeamIDs:    teamIDs,
		TeamRoles:  teamRoles,
		Role:       assignedRole,
	}

	if err := h.authService.SetUserInstanceRole(c.Request.Context(), ui); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, ui)
}

// DeleteUserInstanceRole removes a user's access to an instance (super_admin only)
func (h *InstanceHandler) DeleteUserInstanceRole(c *gin.Context) {
	role := middleware.GetRole(c)
	if role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	userID := c.Param("user_id")
	instanceID := c.Param("instance_id")

	if err := h.authService.DeleteUserInstanceRole(c.Request.Context(), userID, instanceID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Access removed"})
}

// GetUserInstances gets all instances a user has access to
func (h *InstanceHandler) GetUserInstances(c *gin.Context) {
	userID := c.Param("user_id")
	currentUserID := middleware.GetUserID(c)
	role := middleware.GetRole(c)

	// Users can only see their own assignments unless they're super_admin
	if userID != currentUserID && role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	userInstances, err := h.authService.GetUserInstances(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// With the names of the teams each assignment holds, when it is the caller
	// reading their own. The catalogue of teams is an admin's to read, so a
	// developer or a viewer with several teams learns here what to call them -
	// in the same answer as the ids and the role, for every instance at once,
	// so that what the dashboard offers them to choose between and what it
	// checks a choice against are one read (#301). A super admin reading
	// somebody else's has the catalogue, and the Users page asks this once
	// for every user.
	var names map[string]string
	if userID == currentUserID {
		teams, err := h.teamService.ListTeams(c.Request.Context())
		if err != nil {
			// The assignments are answered without them. They carry the role,
			// which is what every screen is gated on: failing the whole
			// answer for want of the names would take the dashboard away from
			// accounts that have no team to name.
			log.Printf("[access] the teams of %s could not be named: %v", userID, err)
		} else {
			names = make(map[string]string, len(teams))
			for _, team := range teams {
				names[team.ID] = team.Name
			}
		}
	}
	views := make([]assignmentView, 0, len(userInstances))
	for _, ui := range userInstances {
		views = append(views, assignmentWithTeams(ui, names))
	}

	c.JSON(http.StatusOK, views)
}

// teamName is a team as an assignment's answer names it.
type teamName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// assignmentView is an assignment as it is answered: the record, and - when
// they were read - the teams among its ids that still exist, by name.
//
// The record is embedded by value for its fields, not for its encoding: its
// own MarshalJSON would be promoted and write the record alone, so the view
// encodes itself.
type assignmentView struct {
	assignment models.UserInstance
	teams      []teamName
}

func (v assignmentView) MarshalJSON() ([]byte, error) {
	record, err := json.Marshal(v.assignment)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(record, &fields); err != nil {
		return nil, err
	}
	// Left out when the teams were not read: no names is not "no teams".
	if v.teams != nil {
		teams, err := json.Marshal(v.teams)
		if err != nil {
			return nil, err
		}
		fields["teams"] = teams
	}
	return json.Marshal(fields)
}

// assignmentWithTeams pairs an assignment with the teams it holds that still
// exist, in the assignment's order. A team that is gone - deleted before a
// delete looked at who was assigned to it (#375) - keeps its id in team_ids
// and has no entry in teams: the two together are how a reader tells.
//
// With no names at all - they were not read - the assignment is answered as it
// is, with no teams field.
func assignmentWithTeams(ui *models.UserInstance, names map[string]string) assignmentView {
	if names == nil {
		return assignmentView{assignment: *ui}
	}
	teams := make([]teamName, 0, len(ui.TeamIDs))
	for _, id := range ui.TeamIDs {
		if name, ok := names[id]; ok {
			teams = append(teams, teamName{ID: id, Name: name, Role: ui.RoleIn(id)})
		}
	}
	return assignmentView{assignment: *ui, teams: teams}
}

func (h *InstanceHandler) hasAccess(c *gin.Context, instanceID string) bool {
	role := middleware.GetRole(c)
	userID := middleware.GetUserID(c)

	if role == models.RoleSuperAdmin {
		return true
	}

	uiRole, err := h.authService.GetUserInstanceRole(c.Request.Context(), userID, instanceID)
	return err == nil && uiRole != ""
}

// ListInstancesHealth returns the health status of all accessible instances
// filterAllowedInstances keeps only the instances whose ID is in allowed.
func filterAllowedInstances(instances []*models.Instance, allowed map[string]bool) []*models.Instance {
	filtered := make([]*models.Instance, 0, len(instances))
	for _, instance := range instances {
		if instance != nil && allowed[instance.ID] {
			filtered = append(filtered, instance)
		}
	}
	return filtered
}

// healthErrorDetail renders a failed probe for the caller.
//
// The probe error quotes the URL it dialled, so handing it to everyone would
// publish each gateway's internal Admin API address. Only a super_admin — who
// can read the address off the instance record anyway — gets the full reason.
// Everyone else gets nothing here and reads the health's Code, which the
// frontend puts in their language (#340).
func healthErrorDetail(probeErr error, isSuperAdmin bool) string {
	if probeErr == nil || !isSuperAdmin {
		return ""
	}
	return probeErr.Error()
}

// healthBudget bounds the checks of one read of /instances/health, which run
// side by side. One after another, their times added up, and a cluster's moves
// on from server to server (CheckConnected fails over, 5 s an address): three
// silent servers made 15 s of one instance, on a request the header sends every
// 30 s. Within it, a cluster of three servers and an address of its own is read
// to the end: four times services.AdminCheckTimeout, and some to spare, as a
// check cut short reads Unknown and not Disconnected.
const healthBudget = 25 * time.Second

// errNotRead: the budget ran out before the check could say anything.
var errNotRead = errors.New("not checked within the budget")

// connectivityOf checks the instances side by side within budget, and answers
// for each what its check said: nil, its error, or errNotRead.
//
// Every account signed in asks for it, every 30 s, so the callers share one
// check of an instance (checks) and none takes a slot of the overview's: with a
// check each, a few silent instances and a few accounts held every slot, and
// instances that were well came back not read. A shared check runs for all who
// wait for it, so it has a budget of its own and outlives the caller who began
// it; an instance saved since is another check.
func connectivityOf(ctx context.Context, checks *singleflight.Group, instances []*models.Instance, budget time.Duration, check func(context.Context, *models.Instance) error) []error {
	shared := context.WithoutCancel(ctx)
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	results := make([]error, len(instances))
	var wg sync.WaitGroup
	for i, inst := range instances {
		wg.Go(func() {
			key := fmt.Sprintf("%s/%d", inst.ID, time.Time(inst.UpdatedAt).UnixNano())
			done := checks.DoChan(key, func() (any, error) {
				ctx, cancel := context.WithTimeout(shared, budget)
				defer cancel()
				release, err := probe.AcquireHealth(ctx)
				if err != nil {
					return nil, errNotRead
				}
				defer release()
				err = check(ctx, inst)
				if err != nil && ctx.Err() != nil {
					err = errNotRead
				}
				return nil, err
			})
			select {
			case checked := <-done:
				results[i] = checked.Err
			case <-ctx.Done():
				results[i] = errNotRead
			}
		})
	}
	wg.Wait()
	return results
}

// setConnectivity writes into a health what the check of its instance said.
func setConnectivity(health *models.InstanceHealth, checked error, isSuperAdmin bool) {
	switch {
	case checked == nil:
		health.Status = "Connected"
	case errors.Is(checked, errNotRead):
		// Nothing is known of it: Disconnected would say it was reached and
		// found unwell, the line #286 drew.
		health.Status = "Unknown"
		health.Code = models.HealthCodeNotRead
	default:
		health.Status = "Disconnected"
		health.Code = models.HealthCodeUnreachable
		health.Error = healthErrorDetail(checked, isSuperAdmin)
	}
}

// ListInstancesHealth returns the connectivity status of the instances the
// caller may see: everything for a super_admin, and otherwise only the
// instances they hold a role on — the same rule ListInstances applies. The
// header polls this for every user to badge the instance switcher, so an
// unassigned user gets an empty list rather than a 403.
func (h *InstanceHandler) ListInstancesHealth(c *gin.Context) {
	isSuperAdmin := middleware.GetRole(c) == models.RoleSuperAdmin

	instances, err := h.instanceService.ListInstances(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if !isSuperAdmin {
		userInstances, err := h.authService.GetUserInstances(c.Request.Context(), middleware.GetUserID(c))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		allowed := make(map[string]bool, len(userInstances))
		for _, ui := range userInstances {
			allowed[ui.InstanceID] = true
		}
		// Filter before probing, not after: probing an instance the caller
		// cannot see would both leak its existence through timing and spend up
		// to 5s per gateway on a request that must not report it.
		instances = filterAllowedInstances(instances, allowed)
	}

	// Connected while it can be configured, be it through another server of
	// its cluster than its own.
	checks := connectivityOf(c.Request.Context(), &h.healthChecks, instances, healthBudget, h.instanceService.CheckConnected)

	healthResults := make([]models.InstanceHealth, 0, len(instances))
	for i, inst := range instances {
		health := models.InstanceHealth{
			InstanceID: inst.ID,
			Name:       inst.Name,
			Type:       inst.DeploymentType(),
			LastCheck:  time.Now(),
		}
		setConnectivity(&health, checks[i], isSuperAdmin)

		// Cluster health: always for a decoupled instance or one whose nodes are
		// found by DNS, and for another once it carries nodes.
		list, err := h.nodeService.NodesOf(c.Request.Context(), inst)
		nodes := list.Nodes
		health.NodeSource = inst.Source(len(nodes) > 0)
		if err == nil && list.IsCluster(inst) {
			health.SetCluster(list.Summarize(h.nodeStatusCache, inst.ID))
			// Per-node states for the overview's expandable CP row
			// (spec v3.0 §6.9): read-only, no URLs, no actions.
			health.Nodes = services.BuildInstanceNodeHealths(nodes, h.nodeStatusCache, inst.ID)
			if isSuperAdmin && !inst.IsControlPlaneOnly() {
				services.AddAdminAPIs(health.Nodes, nodes, h.nodeStatusCache, inst.ID)
			}
		}

		healthResults = append(healthResults, health)
	}

	c.JSON(http.StatusOK, healthResults)
}

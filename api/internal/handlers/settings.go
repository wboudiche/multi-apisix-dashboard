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

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

type SettingsHandler struct {
	policyService   *services.PolicyService
	groupingService *services.InstanceGroupingService
}

func NewSettingsHandler(policyService *services.PolicyService, groupingService *services.InstanceGroupingService) *SettingsHandler {
	return &SettingsHandler{policyService: policyService, groupingService: groupingService}
}

// GetPasswordPolicy returns the effective password policy (any authenticated user).
func (h *SettingsHandler) GetPasswordPolicy(c *gin.Context) {
	p, err := h.policyService.LoadPolicy(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load policy"})
		return
	}
	c.JSON(http.StatusOK, p)
}

// UpdatePasswordPolicy replaces the policy (super_admin only).
func (h *SettingsHandler) UpdatePasswordPolicy(c *gin.Context) {
	if middleware.GetRole(c) != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}
	var p models.PasswordPolicy
	if err := c.ShouldBindJSON(&p); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.policyService.SavePolicy(c.Request.Context(), p); err != nil {
		// The code lets the screen say which bound in the reader's language;
		// the sentence stays for anything else reading this API (#340).
		var policyErr *services.PolicyError
		if errors.As(err, &policyErr) {
			body := gin.H{"error": err.Error(), "code": policyErr.Code}
			if policyErr.Limit != 0 {
				body["limit"] = policyErr.Limit
			}
			c.JSON(http.StatusUnprocessableEntity, body)
			return
		}
		if errors.Is(err, services.ErrInvalidPolicy) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save policy"})
		return
	}
	c.JSON(http.StatusOK, p)
}

// GetInstanceGrouping returns how the instances are grouped (any authenticated
// user: the overview groups them for everyone).
func (h *SettingsHandler) GetInstanceGrouping(c *gin.Context) {
	g, err := h.groupingService.Load(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load the groups"})
		return
	}
	c.JSON(http.StatusOK, g)
}

// UpdateInstanceGrouping replaces the mode and both lists (super_admin only).
func (h *SettingsHandler) UpdateInstanceGrouping(c *gin.Context) {
	if middleware.GetRole(c) != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}
	var g models.InstanceGrouping
	if err := c.ShouldBindJSON(&g); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// A list left out is not an empty one: read as such, it would delete every
	// group of it that has no instance.
	if g.Departments == nil || g.Regions == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "departments and regions are both required"})
		return
	}
	saved, err := h.groupingService.Save(c.Request.Context(), g)
	if err != nil {
		var refused *services.GroupingError
		if !errors.As(err, &refused) {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save the groups"})
			return
		}
		status := http.StatusUnprocessableEntity
		if refused.Code == services.GroupingCodeInUse || refused.Code == services.GroupingCodeChanged {
			status = http.StatusConflict
		}
		c.JSON(status, groupingRefusal(refused))
		return
	}
	c.JSON(http.StatusOK, saved)
}

// groupingRefusal is the body of a refused grouping: the code for the screen,
// the sentence for anything else reading this API, and what it is about.
func groupingRefusal(e *services.GroupingError) gin.H {
	body := gin.H{"error": e.Error(), "code": e.Code}
	if e.Mode != "" {
		body["mode"] = e.Mode
	}
	if e.Name != "" {
		body["name"] = e.Name
	}
	if e.Limit != 0 {
		body["limit"] = e.Limit
	}
	if len(e.Instances) > 0 {
		body["instances"] = e.Instances
	}
	return body
}

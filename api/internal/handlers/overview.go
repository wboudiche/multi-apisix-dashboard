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
	"net/http"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"

	"github.com/gin-gonic/gin"
)

type OverviewHandler struct {
	overviewService *services.OverviewService
}

func NewOverviewHandler(overviewService *services.OverviewService) *OverviewHandler {
	return &OverviewHandler{
		overviewService: overviewService,
	}
}

// GetOverview returns dashboard summary data
func (h *OverviewHandler) GetOverview(c *gin.Context) {
	forceRefresh := c.Query("refresh") == "true"

	var data *models.OverviewData
	var err error

	// The overview is the same for everyone who may see it, which is what lets
	// the reads of it collapse into one (#330).
	if forceRefresh {
		data, err = h.overviewService.ForceRefresh(c.Request.Context())
	} else {
		data, err = h.overviewService.GetOverview(c.Request.Context())
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, overviewFor(middleware.GetRole(c), data))
}

// overviewFor trims the shared overview to what a role may read. Being the
// same for every reader, it would otherwise show every instance's nodes and
// cluster state to every user, whatever instance they have a role on. Those
// read their own instance's through GET /instances/:id/cluster (spec v3.0
// §5.3, amended 2026-12-02).
func overviewFor(role string, data *models.OverviewData) *models.OverviewData {
	if role == models.RoleSuperAdmin {
		return data
	}
	return data.WithoutNodes()
}

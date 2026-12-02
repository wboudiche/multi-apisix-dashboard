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

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

// GetCluster answers GET /instances/:id/cluster: the cluster state and each
// node's states, for every role on the instance (spec v3.1 §5.2). The node
// endpoints stay super_admin only, because they carry the addresses; this one
// carries none, nor last_error.
//
// It is routed behind the rbac middleware, which checks the caller's role on
// the instance named by X-Instance-ID, not on the one in the path. So for
// anyone but a super admin the two must match, or a viewer of one instance
// could read every other one. It reads the poller's cache: no probe runs here.
func (h *NodeHandler) GetCluster(c *gin.Context) {
	instanceID := c.Param("id")
	if middleware.GetRole(c) != models.RoleSuperAdmin &&
		(instanceID == "" || instanceID != middleware.GetInstanceID(c)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "X-Instance-ID must match the instance in the path"})
		return
	}

	instance := h.getValidInstance(c)
	if instance == nil {
		return
	}

	nodes := []*models.Node{}
	// Only a decoupled instance holds nodes (services.ErrNodeOnStandardInstance);
	// a standard one answers absent without reading etcd.
	if instanceTypeOf(instance) == models.InstanceTypeDecoupled {
		listed, err := h.nodeService.ListNodes(c.Request.Context(), instance.ID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not read the nodes of this instance"})
			return
		}
		nodes = listed
	}

	statusCache := h.statusCache
	if statusCache == nil {
		statusCache = cache.NewNodeStatusCache()
	}

	c.JSON(http.StatusOK, models.InstanceCluster{
		InstanceID:     instance.ID,
		Type:           instanceTypeOf(instance),
		ClusterSummary: services.SummarizeCluster(nodes, statusCache, instance.ID),
		Nodes:          services.BuildClusterNodes(nodes, statusCache, instance.ID),
	})
}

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

package cache

import (
	"strings"
	"sync"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// NodeStatusCache maintains the runtime status of all data plane nodes
type NodeStatusCache struct {
	mu      sync.RWMutex
	entries map[string]models.NodeStatusCache
}

// NewNodeStatusCache creates a new node status cache
func NewNodeStatusCache() *NodeStatusCache {
	return &NodeStatusCache{
		entries: make(map[string]models.NodeStatusCache),
	}
}

// Set stores the status for a node
func (c *NodeStatusCache) Set(instanceID, nodeID string, status models.NodeStatusCache) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := instanceID + "/" + nodeID
	c.entries[key] = status
}

// Get retrieves the status for a node
func (c *NodeStatusCache) Get(instanceID, nodeID string) (models.NodeStatusCache, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key := instanceID + "/" + nodeID
	status, ok := c.entries[key]
	return status, ok
}

// Update applies mutate to a node's status atomically: the read-modify-write
// holds the lock, so concurrent cycles (poll, sync, schema — spec v3.0 §5.5
// runs three cadences) cannot overwrite each other's sections.
func (c *NodeStatusCache) Update(instanceID, nodeID string, mutate func(*models.NodeStatusCache)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := instanceID + "/" + nodeID
	status := c.entries[key]
	mutate(&status)
	c.entries[key] = status
}

// Delete removes the status for a node
func (c *NodeStatusCache) Delete(instanceID, nodeID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := instanceID + "/" + nodeID
	delete(c.entries, key)
}

// GetAllForInstance returns all node statuses for a given instance
func (c *NodeStatusCache) GetAllForInstance(instanceID string) map[string]models.NodeStatusCache {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make(map[string]models.NodeStatusCache)
	prefix := instanceID + "/"
	for key, status := range c.entries {
		if strings.HasPrefix(key, prefix) {
			nodeID := strings.TrimPrefix(key, prefix)
			result[nodeID] = status
		}
	}
	return result
}

// GetAll returns all cached node statuses
func (c *NodeStatusCache) GetAll() map[string]models.NodeStatusCache {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make(map[string]models.NodeStatusCache, len(c.entries))
	for k, v := range c.entries {
		result[k] = v
	}
	return result
}

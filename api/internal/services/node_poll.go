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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

var ErrTooLarge = errors.New("response too large")

// NodePoller manages periodic polling of node status
type NodePoller struct {
	etcd        *EtcdClient
	cfg         *config.Config
	cache       *cache.NodeStatusCache
	guard       NodeGuard
	sem         chan struct{}
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	driftCycles sync.Map // map[instanceID/nodeID/type]int
}

// NewNodePoller creates a new node poller
func NewNodePoller(etcd *EtcdClient, cfg *config.Config, statusCache *cache.NodeStatusCache) *NodePoller {
	pollTimeout, _ := time.ParseDuration(cfg.Node.PollTimeout)
	return &NodePoller{
		etcd:  etcd,
		cfg:   cfg,
		cache: statusCache,
		guard: NodeGuard{
			AllowLoopback:  cfg.Node.AllowLoopback,
			TestTimeoutSec: int(pollTimeout.Seconds()),
		},
		sem: make(chan struct{}, cfg.Node.PollConcurrency),
	}
}

// Start begins polling all decoupled instances
func (p *NodePoller) Start(ctx context.Context) {
	ctx, p.cancel = context.WithCancel(ctx)

	// List all instances at startup
	instances, err := p.listInstances(ctx)
	if err != nil {
		log.Printf("[poller] failed to list instances: %v", err)
		return
	}

	// Start one goroutine per decoupled instance
	for _, instance := range instances {
		if instance.Type == models.InstanceTypeDecoupled {
			p.wg.Add(1)
			go p.pollInstance(ctx, instance.ID)
		}
	}

	p.wg.Wait()
}

// Stop halts all polling goroutines
func (p *NodePoller) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
}

// pollInstance runs three independent tickers for one instance
func (p *NodePoller) pollInstance(ctx context.Context, instanceID string) {
	defer p.wg.Done()

	pollInterval, _ := time.ParseDuration(p.cfg.Node.PollInterval)
	syncInterval, _ := time.ParseDuration(p.cfg.Node.SyncInterval)
	schemaInterval, _ := time.ParseDuration(p.cfg.Node.SchemaInterval)

	pollTicker := time.NewTicker(pollInterval)
	syncTicker := time.NewTicker(syncInterval)
	schemaTicker := time.NewTicker(schemaInterval)
	defer pollTicker.Stop()
	defer syncTicker.Stop()
	defer schemaTicker.Stop()

	// Immediate first execution
	p.runPollCycle(ctx, instanceID)
	p.runSyncCycle(ctx, instanceID)
	p.runSchemaCycle(ctx, instanceID)

	for {
		select {
		case <-ctx.Done():
			return
		case <-pollTicker.C:
			p.runPollCycle(ctx, instanceID)
		case <-syncTicker.C:
			p.runSyncCycle(ctx, instanceID)
		case <-schemaTicker.C:
			p.runSchemaCycle(ctx, instanceID)
		}
	}
}

// runPollCycle checks reachability, traffic, and health for all nodes
func (p *NodePoller) runPollCycle(ctx context.Context, instanceID string) {
	nodes, err := p.listNodes(ctx, instanceID)
	if err != nil {
		log.Printf("[poller] %s: failed to list nodes: %v", instanceID, err)
		return
	}

	for _, node := range nodes {
		if node.Status == "disabled" {
			// Set cache to disabled state, do NOT probe
			status := models.NodeStatusCache{
				State:       models.NodeStateDisabled,
				LastCheckAt: time.Now(),
			}
			p.cache.Set(instanceID, node.ID, status)
			continue
		}

		// Acquire semaphore slot, probe in goroutine
		p.sem <- struct{}{}
		go func(n *models.Node) {
			defer func() { <-p.sem }()
			p.probeNode(ctx, instanceID, n)
		}(node)
	}
}

// probeNode performs all probe operations for a single node
func (p *NodePoller) probeNode(ctx context.Context, instanceID string, node *models.Node) {
	status := models.NodeStatusCache{
		LastCheckAt: time.Now(),
	}

	// Probe control API reachability
	reachable, latency, err := p.probeReachability(ctx, node)
	status.ControlAPI.Reachable = reachable
	status.ControlAPI.LatencyMs = latency
	if err != nil {
		status.LastError = err.Error()
	}

	// Probe traffic channel if configured
	if node.GatewayURL != "" {
		gwState, httpStatus, gwLatency := p.probeTraffic(ctx, node)
		status.Gateway.State = gwState
		status.Gateway.HTTPStatus = httpStatus
		status.Gateway.LatencyMs = gwLatency
	} else {
		status.Gateway.State = models.GatewayStateNotConfigured
	}

	// Probe backend health
	backendState, healthy, total, _ := p.probeHealth(ctx, node)
	status.Health.BackendsState = backendState
	status.Health.BackendsHealthy = healthy
	status.Health.BackendsTotal = total

	// Compute overall node state
	status.State = p.computeNodeState(reachable, status.Gateway.State)

	// DisabledReminder calculation
	if node.DisabledAt != nil && !node.DisabledAt.IsZero() {
		days := time.Since(node.DisabledAt.Time()).Hours() / 24
		if days >= float64(p.cfg.Node.DisableReminderDays) {
			status.DisabledReminder = true
		}
	}

	p.cache.Set(instanceID, node.ID, status)
}

// computeNodeState determines the overall node state from probe results
func (p *NodePoller) computeNodeState(controlReachable bool, gatewayState models.GatewayState) models.NodeState {
	if !controlReachable {
		if gatewayState == models.GatewayStateUp {
			return models.NodeStateDegraded // Control down, gateway up
		}
		return models.NodeStateUnreachable // Both down or only control configured and down
	}

	// Control API reachable
	if gatewayState == models.GatewayStateDown || gatewayState == models.GatewayStateTLSError {
		return models.NodeStateDegraded // Gateway problem
	}

	return models.NodeStateHealthy
}

// probeReachability checks if the Control API responds
func (p *NodePoller) probeReachability(ctx context.Context, node *models.Node) (reachable bool, latencyMs int64, err error) {
	start := time.Now()
	client := BuildHTTPClient(p.guard)

	url := strings.TrimRight(node.ControlAPIURL, "/") + "/v1/status"
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := client.Do(req)
	latencyMs = time.Since(start).Milliseconds()

	if err != nil {
		return false, latencyMs, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))

	reachable = resp.StatusCode >= 200 && resp.StatusCode < 500
	return reachable, latencyMs, nil
}

// probeTraffic checks if the gateway port is serving traffic
func (p *NodePoller) probeTraffic(ctx context.Context, node *models.Node) (state models.GatewayState, httpStatus int, latencyMs int64) {
	if node.GatewayURL == "" {
		return models.GatewayStateNotConfigured, 0, 0
	}

	start := time.Now()
	client := BuildHTTPClient(p.guard)

	req, _ := http.NewRequestWithContext(ctx, "GET", node.GatewayURL, nil)
	resp, err := client.Do(req)
	latencyMs = time.Since(start).Milliseconds()

	if err != nil {
		// Check for TLS error
		errStr := err.Error()
		if strings.Contains(errStr, "certificate") || strings.Contains(errStr, "tls") {
			return models.GatewayStateTLSError, 0, latencyMs
		}
		return models.GatewayStateDown, 0, latencyMs
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))

	return models.GatewayStateUp, resp.StatusCode, latencyMs
}

// probeHealth fetches backend health status from /v1/healthcheck
func (p *NodePoller) probeHealth(ctx context.Context, node *models.Node) (backendState models.BackendsState, healthy, total int, err error) {
	url := strings.TrimRight(node.ControlAPIURL, "/") + "/v1/healthcheck"
	client := BuildHTTPClient(p.guard)

	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return models.BackendsStateNotConfigured, 0, 0, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, p.cfg.Node.MaxBodyBytes+1))

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return models.BackendsStateNotConfigured, 0, 0, err
	}

	// Empty object = no health check configured
	if len(result) == 0 {
		return models.BackendsStateNotConfigured, 0, 0, nil
	}

	// Parse nodes field (can be object or array)
	nodesField, ok := result["nodes"]
	if !ok {
		return models.BackendsStateNotConfigured, 0, 0, nil
	}

	// Check if nodes is empty
	switch v := nodesField.(type) {
	case map[string]interface{}:
		if len(v) == 0 {
			return models.BackendsStateNotMeasured, 0, 0, nil
		}
		// Count healthy nodes (simplified - count all as total)
		total = len(v)
		healthy = 0
		for _, nodeData := range v {
			if nodeMap, ok := nodeData.(map[string]interface{}); ok {
				if status, ok := nodeMap["status"].(string); ok && status == "healthy" {
					healthy++
				}
			}
		}
		return models.BackendsStateMeasured, healthy, total, nil
	case []interface{}:
		if len(v) == 0 {
			return models.BackendsStateNotMeasured, 0, 0, nil
		}
		total = len(v)
		healthy = total // Simplified counting
		return models.BackendsStateMeasured, healthy, total, nil
	}

	return models.BackendsStateNotConfigured, 0, 0, nil
}

// runSyncCycle checks config synchronization with CP reference
func (p *NodePoller) runSyncCycle(ctx context.Context, instanceID string) {
	// Fetch CP reference fingerprints first
	instance, err := p.getInstance(ctx, instanceID)
	if err != nil {
		log.Printf("[poller] %s: failed to get instance: %v", instanceID, err)
		return
	}

	cpRoutes, cpRoutesMax, cpRoutesErr := p.fetchConfigList(ctx, instance.AdminAPIURL, "routes")
	cpServices, cpServicesMax, cpServicesErr := p.fetchConfigList(ctx, instance.AdminAPIURL, "services")
	cpUpstreams, cpUpstreamsMax, cpUpstreamsErr := p.fetchConfigList(ctx, instance.AdminAPIURL, "upstreams")

	nodes, err := p.listNodes(ctx, instanceID)
	if err != nil {
		return
	}

	for _, node := range nodes {
		if node.Status == "disabled" {
			continue
		}

		p.sem <- struct{}{}
		go func(n *models.Node) {
			defer func() { <-p.sem }()
			p.syncNodeConfig(ctx, instanceID, n, cpRoutes, cpRoutesMax, cpRoutesErr, cpServices, cpServicesMax, cpServicesErr, cpUpstreams, cpUpstreamsMax, cpUpstreamsErr)
		}(node)
	}
}

// syncNodeConfig compares node config against CP reference
func (p *NodePoller) syncNodeConfig(ctx context.Context, instanceID string, node *models.Node,
	cpRoutesFingerprint string, cpRoutesMax int64, cpRoutesErr error,
	cpServicesFingerprint string, cpServicesMax int64, cpServicesErr error,
	cpUpstreamsFingerprint string, cpUpstreamsMax int64, cpUpstreamsErr error) {

	// Fetch node fingerprints
	nodeRoutesFingerprint, nodeRoutesMax, nodeRoutesErr := p.fetchConfigList(ctx, node.ControlAPIURL, "routes")
	nodeServicesFingerprint, nodeServicesMax, nodeServicesErr := p.fetchConfigList(ctx, node.ControlAPIURL, "services")
	nodeUpstreamsFingerprint, nodeUpstreamsMax, nodeUpstreamsErr := p.fetchConfigList(ctx, node.ControlAPIURL, "upstreams")

	// Compare each type against CP reference
	routesState := p.calculateConfigSyncState(nodeRoutesFingerprint, cpRoutesFingerprint, nodeRoutesErr, cpRoutesErr, instanceID, node.ID, "routes")
	servicesState := p.calculateConfigSyncState(nodeServicesFingerprint, cpServicesFingerprint, nodeServicesErr, cpServicesErr, instanceID, node.ID, "services")
	upstreamsState := p.calculateConfigSyncState(nodeUpstreamsFingerprint, cpUpstreamsFingerprint, nodeUpstreamsErr, cpUpstreamsErr, instanceID, node.ID, "upstreams")

	// Cumulative rule: drift > drift_pending > too_large > unknown > na > in_sync
	overallState := p.cumulativeConfigState(routesState, servicesState, upstreamsState)

	// Collect drift types
	var driftTypes []string
	if routesState == models.ConfigSyncDrift {
		driftTypes = append(driftTypes, "routes")
	}
	if servicesState == models.ConfigSyncDrift {
		driftTypes = append(driftTypes, "services")
	}
	if upstreamsState == models.ConfigSyncDrift {
		driftTypes = append(driftTypes, "upstreams")
	}

	// Get current status and update config section
	status, ok := p.cache.Get(instanceID, node.ID)
	if !ok {
		status = models.NodeStatusCache{
			State:       models.NodeStateUnknown,
			LastCheckAt: time.Now(),
		}
	}

	status.Config.State = overallState
	status.Config.RoutesState = routesState
	status.Config.ServicesState = servicesState
	status.Config.UpstreamsState = upstreamsState
	status.Config.DriftTypes = driftTypes
	status.Config.MaxIndexRoutes = nodeRoutesMax
	status.Config.MaxIndexServices = nodeServicesMax
	status.Config.MaxIndexUpstreams = nodeUpstreamsMax
	status.Config.Behind = nodeRoutesMax < cpRoutesMax || nodeServicesMax < cpServicesMax || nodeUpstreamsMax < cpUpstreamsMax
	status.Config.Ahead = nodeRoutesMax > cpRoutesMax || nodeServicesMax > cpServicesMax || nodeUpstreamsMax > cpUpstreamsMax

	p.cache.Set(instanceID, node.ID, status)
}

// fetchConfigList fetches a resource list and returns its fingerprint and max index
func (p *NodePoller) fetchConfigList(ctx context.Context, adminAPIURL, resourceType string) (fingerprint string, maxIndex int64, err error) {
	url := strings.TrimRight(adminAPIURL, "/") + "/apisix/admin/" + resourceType
	client := BuildHTTPClient(p.guard)

	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	// Stream decode with limit
	limited := io.LimitReader(resp.Body, p.cfg.Node.MaxBodyBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return "", 0, err
	}

	// Check if too large
	if int64(len(body)) > p.cfg.Node.MaxBodyBytes {
		return "", 0, ErrTooLarge
	}

	// Extract id and modifiedIndex pairs
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", 0, err
	}

	list, ok := result["list"].([]interface{})
	if !ok {
		// Empty response or different format
		return "", 0, nil
	}

	var pairs []string
	for _, item := range list {
		obj, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		id := fmt.Sprintf("%v", obj["id"])
		modifiedIndex := int64(0)
		if mi, ok := obj["modifiedIndex"].(float64); ok {
			modifiedIndex = int64(mi)
		}
		pairs = append(pairs, fmt.Sprintf("%s:%d", id, modifiedIndex))
		if modifiedIndex > maxIndex {
			maxIndex = modifiedIndex
		}
	}

	sort.Strings(pairs)
	hash := sha256.Sum256([]byte(strings.Join(pairs, ",")))
	fingerprint = hex.EncodeToString(hash[:])

	return fingerprint, maxIndex, nil
}

// calculateConfigSyncState determines sync state for one resource type
func (p *NodePoller) calculateConfigSyncState(nodeFingerprint, cpFingerprint string, nodeErr, cpErr error, instanceID, nodeID, resType string) models.ConfigSyncState {
	// too_large check
	if errors.Is(nodeErr, ErrTooLarge) || errors.Is(cpErr, ErrTooLarge) {
		return models.ConfigSyncTooLarge
	}

	// na if fetch failed
	if nodeErr != nil || cpErr != nil {
		return models.ConfigSyncNA
	}

	// unknown if no fingerprint
	if nodeFingerprint == "" || cpFingerprint == "" {
		return models.ConfigSyncUnknown
	}

	// Compare
	if nodeFingerprint == cpFingerprint {
		// Reset drift cycles
		key := fmt.Sprintf("%s/%s/%s", instanceID, nodeID, resType)
		p.driftCycles.Delete(key)
		return models.ConfigSyncInSync
	}

	// Increment drift cycles
	key := fmt.Sprintf("%s/%s/%s", instanceID, nodeID, resType)
	cycles := 1
	if val, ok := p.driftCycles.Load(key); ok {
		cycles = val.(int) + 1
	}
	p.driftCycles.Store(key, cycles)

	if cycles >= p.cfg.Node.DriftConfirmations {
		return models.ConfigSyncDrift
	}
	return models.ConfigSyncDriftPending
}

// cumulativeConfigState applies precedence rule: drift > drift_pending > too_large > unknown > na > in_sync
func (p *NodePoller) cumulativeConfigState(routes, services, upstreams models.ConfigSyncState) models.ConfigSyncState {
	states := []models.ConfigSyncState{routes, services, upstreams}

	for _, s := range states {
		if s == models.ConfigSyncDrift {
			return models.ConfigSyncDrift
		}
	}
	for _, s := range states {
		if s == models.ConfigSyncDriftPending {
			return models.ConfigSyncDriftPending
		}
	}
	for _, s := range states {
		if s == models.ConfigSyncTooLarge {
			return models.ConfigSyncTooLarge
		}
	}
	for _, s := range states {
		if s == models.ConfigSyncUnknown {
			return models.ConfigSyncUnknown
		}
	}
	for _, s := range states {
		if s == models.ConfigSyncNA {
			return models.ConfigSyncNA
		}
	}
	return models.ConfigSyncInSync
}

// runSchemaCycle fetches and compares plugin schemas
func (p *NodePoller) runSchemaCycle(ctx context.Context, instanceID string) {
	nodes, _ := p.listNodes(ctx, instanceID)
	for _, node := range nodes {
		if node.Status == "disabled" {
			continue
		}
		p.sem <- struct{}{}
		go func(n *models.Node) {
			defer func() { <-p.sem }()
			p.fetchSchemaFingerprint(ctx, instanceID, n)
		}(node)
	}
}

// fetchSchemaFingerprint fetches and hashes plugin schema
func (p *NodePoller) fetchSchemaFingerprint(ctx context.Context, instanceID string, node *models.Node) {
	url := strings.TrimRight(node.ControlAPIURL, "/") + "/v1/plugins?all=true"
	client := BuildHTTPClient(p.guard)

	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, p.cfg.Node.MaxBodyBytes+1))

	// Canonicalize JSON (sort keys)
	var obj interface{}
	if err := json.Unmarshal(body, &obj); err != nil {
		return
	}
	canonical, _ := json.Marshal(canonicalizeJSON(obj))

	hash := sha256.Sum256(canonical)
	fingerprint := hex.EncodeToString(hash[:])

	status, ok := p.cache.Get(instanceID, node.ID)
	if !ok {
		status = models.NodeStatusCache{}
	}
	status.Plugins.SchemaFingerprint = fingerprint
	p.cache.Set(instanceID, node.ID, status)
}

// canonicalizeJSON recursively sorts all map keys for stable JSON representation
func canonicalizeJSON(v interface{}) interface{} {
	switch val := v.(type) {
	case map[string]interface{}:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		result := make(map[string]interface{}, len(val))
		for _, k := range keys {
			result[k] = canonicalizeJSON(val[k])
		}
		return result
	case []interface{}:
		for i := range val {
			val[i] = canonicalizeJSON(val[i])
		}
		return val
	default:
		return val
	}
}

// Helper methods for etcd access

func (p *NodePoller) listInstances(ctx context.Context) ([]*models.Instance, error) {
	kvs, err := p.etcd.List(ctx, models.KeyPrefixInstances)
	if err != nil {
		return nil, err
	}

	instances := make([]*models.Instance, 0, len(kvs))
	for _, data := range kvs {
		var instance models.Instance
		if err := json.Unmarshal(data, &instance); err != nil {
			continue
		}
		instances = append(instances, &instance)
	}
	return instances, nil
}

func (p *NodePoller) getInstance(ctx context.Context, instanceID string) (*models.Instance, error) {
	var instance models.Instance
	if err := p.etcd.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance); err != nil {
		return nil, err
	}
	return &instance, nil
}

func (p *NodePoller) listNodes(ctx context.Context, instanceID string) ([]*models.Node, error) {
	kvs, err := p.etcd.List(ctx, models.KeyPrefixNodes+instanceID+"/")
	if err != nil {
		return nil, err
	}

	nodes := make([]*models.Node, 0, len(kvs))
	for _, data := range kvs {
		var node models.Node
		if err := json.Unmarshal(data, &node); err != nil {
			continue
		}
		nodes = append(nodes, &node)
	}
	return nodes, nil
}

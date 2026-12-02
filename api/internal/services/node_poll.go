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
	store       NodeStore
	cfg         *config.Config
	cache       *cache.NodeStatusCache
	guard       NodeGuard
	sem         chan struct{}
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	driftCycles sync.Map // map[instanceID/nodeID/type]int

	// mu guards polled: the set of instances that already have a polling
	// goroutine. Instances are re-scanned periodically so one registered
	// after the backend started gets a poller too.
	mu     sync.Mutex
	polled map[string]bool
}

// NewNodePoller creates a new node poller
func NewNodePoller(etcd *EtcdClient, cfg *config.Config, statusCache *cache.NodeStatusCache) *NodePoller {
	pollTimeout, _ := time.ParseDuration(cfg.Node.PollTimeout)
	return &NodePoller{
		store: etcd,
		cfg:   cfg,
		cache: statusCache,
		guard: NodeGuard{
			AllowLoopback:  cfg.Node.AllowLoopback,
			TestTimeoutSec: int(pollTimeout.Seconds()),
			BlockCGNAT:     cfg.Node.BlockCGNAT,
			BlockedCIDRs:   cfg.Node.BlockedCIDRs,
		},
		sem:    make(chan struct{}, cfg.Node.PollConcurrency),
		polled: make(map[string]bool),
	}
}

// Start begins polling all decoupled instances. The instance list is
// re-scanned periodically so instances registered after the backend started
// (the normal path: the operator registers a CP through the UI) get a poller
// too — spec v3.0 §5.5 expects the poller to cover every decoupled instance.
func (p *NodePoller) Start(ctx context.Context) {
	ctx, p.cancel = context.WithCancel(ctx)

	// Immediate first scan, then periodic re-scan.
	p.discoverInstances(ctx)
	go func() {
		interval, err := time.ParseDuration(p.cfg.Node.PollInterval)
		if err != nil || interval <= 0 {
			interval = 30 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.discoverInstances(ctx)
			}
		}
	}()

	p.wg.Wait()
}

// discoverInstances spawns a polling goroutine for every decoupled instance
// that does not have one yet.
func (p *NodePoller) discoverInstances(ctx context.Context) {
	instances, err := p.listInstances(ctx)
	if err != nil {
		log.Printf("[poller] failed to list instances: %v", err)
		return
	}

	for _, instance := range instances {
		if instance.Type != models.InstanceTypeDecoupled {
			continue
		}
		p.mu.Lock()
		if p.polled == nil {
			p.polled = make(map[string]bool)
		}
		_, exists := p.polled[instance.ID]
		if !exists {
			p.polled[instance.ID] = true
		}
		p.mu.Unlock()
		if exists {
			continue
		}
		p.wg.Add(1)
		log.Printf("[poller] supervising decoupled instance %s (%s)", instance.ID, instance.Name)
		go p.pollInstance(ctx, instance.ID)
	}
}

// Stop halts all polling goroutines
func (p *NodePoller) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
}

// NodeProber is what the handlers use to trigger an immediate supervision of
// a node (spec v3.0 §5.5: a node creation or URL change must be probed right
// away, not on the next tick). *NodePoller implements it.
type NodeProber interface {
	ProbeNodeNow(ctx context.Context, instanceID string, node *models.Node)
}

// ProbeNodeNow runs one immediate cycle for a single node: reachability,
// traffic and health probes, plus the config and schema sections so the node
// shows complete state without waiting for the slower cadences.
func (p *NodePoller) ProbeNodeNow(ctx context.Context, instanceID string, node *models.Node) {
	if !node.Enabled {
		return
	}
	p.probeNode(ctx, instanceID, node)
	// The sync and schema cycles cover the whole instance — a small superset
	// of "this node", cheap at the node counts a cluster carries.
	p.runSyncCycle(ctx, instanceID)
	p.runSchemaCycle(ctx, instanceID)
}

// pollInstance runs three independent tickers for one instance
func (p *NodePoller) pollInstance(ctx context.Context, instanceID string) {
	defer p.wg.Done()

	pollInterval, err := time.ParseDuration(p.cfg.Node.PollInterval)
	if err != nil || pollInterval <= 0 {
		pollInterval = 30 * time.Second
	}
	syncInterval, err := time.ParseDuration(p.cfg.Node.SyncInterval)
	if err != nil || syncInterval <= 0 {
		syncInterval = 60 * time.Second
	}
	schemaInterval, err := time.ParseDuration(p.cfg.Node.SchemaInterval)
	if err != nil || schemaInterval <= 0 {
		schemaInterval = 5 * time.Minute
	}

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

// runPollCycle checks reachability, traffic, and health for all nodes. It
// returns once every node has been probed: a cycle boundary is a consistent
// cache state, which is what cluster_health reads.
func (p *NodePoller) runPollCycle(ctx context.Context, instanceID string) {
	nodes, err := p.listNodes(ctx, instanceID)
	if err != nil {
		log.Printf("[poller] %s: failed to list nodes: %v", instanceID, err)
		return
	}

	var wg sync.WaitGroup
	for _, node := range nodes {
		if !node.Enabled {
			// Stamp the disabled state without probing (spec v3.0 §3.1) — the
			// last known config/health/plugins sections stay readable, since
			// the UI shows them greyed out rather than blank. last_check_at is
			// left alone: nothing was checked, and a fresh date would make
			// those old sections look current. The reminder of a prolonged
			// deactivation is computed here, server-side: it only ever applies
			// to disabled nodes (§3.1, §12.6).
			reminder := false
			if node.DisabledAt != nil && !node.DisabledAt.IsZero() {
				days := time.Since(node.DisabledAt.Time()).Hours() / 24
				if days >= float64(p.cfg.Node.DisabledReminderDays) {
					reminder = true
				}
			}
			p.cache.Update(instanceID, node.ID, func(status *models.NodeStatusCache) {
				status.State = models.NodeStateDisabled
				status.DegradedReason = ""
				status.LastError = ""
				status.ControlAPI.Reachable = false
				status.DisabledReminder = reminder
			})
			continue
		}

		// Acquire semaphore slot, probe in goroutine
		wg.Add(1)
		p.sem <- struct{}{}
		go func(n *models.Node) {
			defer wg.Done()
			defer func() { <-p.sem }()
			p.probeNode(ctx, instanceID, n)
		}(node)
	}
	wg.Wait()
}

// probeNode performs all probe operations for a single node
func (p *NodePoller) probeNode(ctx context.Context, instanceID string, node *models.Node) {
	// Probe control API reachability
	reachable, latency, err := p.probeReachability(ctx, node)

	// Probe traffic channel if configured
	gwState := models.GatewayStateNotConfigured
	var gwHTTPStatus int
	var gwLatency int64
	if node.GatewayURL != "" {
		gwState, gwHTTPStatus, gwLatency = p.probeTraffic(ctx, node)
	}

	// Compute overall node state
	state := p.computeNodeState(reachable, gwState)

	// Atomic merge: only the poll-owned sections are written, so the config
	// and plugins sections owned by the sync/schema cycles survive.
	p.cache.Update(instanceID, node.ID, func(status *models.NodeStatusCache) {
		status.LastCheckAt = time.Now()
		status.ControlAPI.Reachable = reachable
		status.ControlAPI.LatencyMs = latency
		status.Gateway.State = gwState
		status.Gateway.HTTPStatus = gwHTTPStatus
		status.Gateway.LatencyMs = gwLatency
		status.State = state
		if err != nil {
			status.LastError = err.Error()
		} else {
			status.LastError = ""
		}
	})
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

	url, err := NodeEndpoint(node.ControlAPIURL, "/v1/healthcheck")
	if err != nil {
		return false, 0, err
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := client.Do(req)
	latencyMs = time.Since(start).Milliseconds()

	if err != nil {
		return false, latencyMs, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))

	// Spec v3.0 §3.3: reachable means the Control API answers 2xx.
	reachable = resp.StatusCode >= 200 && resp.StatusCode < 300
	return reachable, latencyMs, nil
}

// probeTraffic checks if the gateway port is serving traffic
func (p *NodePoller) probeTraffic(ctx context.Context, node *models.Node) (state models.GatewayState, httpStatus int, latencyMs int64) {
	if node.GatewayURL == "" {
		return models.GatewayStateNotConfigured, 0, 0
	}

	start := time.Now()
	client := BuildHTTPClient(p.guard)

	base, err := NodeBaseURL(node.GatewayURL)
	if err != nil {
		return models.GatewayStateDown, 0, 0
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", base, nil)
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

// runSyncCycle checks config synchronization. The CP reference (spec v3.0
// §3.5) is the primary mechanism; when it is unavailable the comparison
// falls back to the inter-node group (the largest group sharing a
// fingerprint).
func (p *NodePoller) runSyncCycle(ctx context.Context, instanceID string) {
	instance, err := p.getInstance(ctx, instanceID)
	if err != nil {
		log.Printf("[poller] %s: failed to get instance: %v", instanceID, err)
		return
	}

	resourceTypes := []string{"routes", "services", "upstreams"}

	// CP reference — the Admin API of the Control Plane, authenticated with
	// the instance's admin key.
	cpFingerprints := make(map[string]string, 3)
	cpMaxes := make(map[string]int64, 3)
	cpErrs := make(map[string]error, 3)
	for _, resourceType := range resourceTypes {
		cpFingerprints[resourceType], cpMaxes[resourceType], cpErrs[resourceType] = p.fetchAdminList(ctx, instance, resourceType)
	}
	if cpErrs["routes"] != nil {
		log.Printf("[poller] %s: CP reference unavailable, falling back to inter-node comparison: %v", instanceID, cpErrs["routes"])
	}

	nodes, err := p.listNodes(ctx, instanceID)
	if err != nil {
		return
	}
	enabled := make([]*models.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.Enabled {
			enabled = append(enabled, node)
		}
	}

	// Fetch every enabled node's fingerprints in parallel.
	results := make(map[string]*nodeFPResult, len(enabled))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, node := range enabled {
		wg.Add(1)
		p.sem <- struct{}{}
		go func(n *models.Node) {
			defer wg.Done()
			defer func() { <-p.sem }()
			res := &nodeFPResult{
				fingerprints: map[string]string{},
				maxes:        map[string]int64{},
				errs:         map[string]error{},
			}
			for _, resourceType := range resourceTypes {
				res.fingerprints[resourceType], res.maxes[resourceType], res.errs[resourceType] = p.fetchControlList(ctx, n, resourceType)
			}
			mu.Lock()
			results[n.ID] = res
			mu.Unlock()
		}(node)
	}
	wg.Wait()

	for _, resourceType := range resourceTypes {
		refFingerprint, refMax, refErr := cpFingerprints[resourceType], cpMaxes[resourceType], cpErrs[resourceType]
		referenceIsCP := refErr == nil

		// Inter-node fallback (spec v3.0 §3.5): the reference group is the
		// largest group of nodes sharing the same fingerprint. On a tie the
		// group with the highest max index wins, and the others get the
		// behind/ahead index hints as a heuristic.
		if !referenceIsCP {
			refFingerprint, refMax, refErr = interNodeReference(results, enabled, resourceType)
		}

		for _, node := range enabled {
			nodeFingerprint, nodeMax, nodeErr := "", int64(0), error(errors.New("node not probed"))
			if res := results[node.ID]; res != nil {
				nodeFingerprint, nodeMax, nodeErr = res.fingerprints[resourceType], res.maxes[resourceType], res.errs[resourceType]
			}

			var behind, ahead bool
			if referenceIsCP {
				behind = nodeMax < refMax
				ahead = nodeMax > refMax
			} else {
				outOfGroup := nodeFingerprint != refFingerprint || nodeErr != nil
				behind = outOfGroup && nodeMax < refMax
				ahead = outOfGroup && nodeMax > refMax
			}

			state := p.calculateConfigSyncState(nodeFingerprint, refFingerprint, nodeErr, refErr, instanceID, node.ID, resourceType)
			p.cache.Update(instanceID, node.ID, func(status *models.NodeStatusCache) {
				switch resourceType {
				case "routes":
					status.Config.RoutesState = state
					status.Config.MaxIndexRoutes = nodeMax
				case "services":
					status.Config.ServicesState = state
					status.Config.MaxIndexServices = nodeMax
				case "upstreams":
					status.Config.UpstreamsState = state
					status.Config.MaxIndexUpstreams = nodeMax
				}
				if behind {
					status.Config.Behind = true
				}
				if ahead {
					status.Config.Ahead = true
				}
			})
		}
	}

	// Cumulative rule (spec v3.0 §3.5): drift > drift_pending > too_large >
	// unknown > na > in_sync — the worst state of the three types surfaces,
	// and drift_types lists the types in confirmed drift.
	for _, node := range enabled {
		p.cache.Update(instanceID, node.ID, func(status *models.NodeStatusCache) {
			status.Config.State = p.cumulativeConfigState(status.Config.RoutesState, status.Config.ServicesState, status.Config.UpstreamsState)
			status.Config.DriftTypes = nil
			for resourceType, state := range map[string]models.ConfigSyncState{
				"routes":    status.Config.RoutesState,
				"services":  status.Config.ServicesState,
				"upstreams": status.Config.UpstreamsState,
			} {
				if state == models.ConfigSyncDrift {
					status.Config.DriftTypes = append(status.Config.DriftTypes, resourceType)
				}
			}
		})
	}
}

// interNodeReference computes the reference fingerprint from the nodes
// themselves: the largest group of nodes sharing the same fingerprint (ties
// broken by the highest max index). It requires at least two enabled nodes —
// a single node has nothing to be compared against, which stays na.
func interNodeReference(results map[string]*nodeFPResult, enabled []*models.Node, resourceType string) (string, int64, error) {
	if len(enabled) < 2 {
		return "", 0, errors.New("inter-node comparison needs at least two nodes")
	}

	type group struct {
		count int
		max   int64
		fps   string
	}
	groups := map[string]*group{}
	for _, node := range enabled {
		res := results[node.ID]
		if res == nil {
			continue
		}
		fp, err := res.fingerprints[resourceType], res.errs[resourceType]
		if err != nil || fp == "" {
			continue
		}
		g := groups[fp]
		if g == nil {
			g = &group{fps: fp}
			groups[fp] = g
		}
		g.count++
		if res.maxes[resourceType] > g.max {
			g.max = res.maxes[resourceType]
		}
	}
	if len(groups) == 0 {
		return "", 0, errors.New("no node fingerprint available")
	}

	var best *group
	for _, g := range groups {
		if best == nil || g.count > best.count || (g.count == best.count && g.max > best.max) {
			best = g
		}
	}
	return best.fps, best.max, nil
}

// nodeFPResult holds one node's fetched fingerprints for the sync cycle.
type nodeFPResult struct {
	fingerprints map[string]string
	maxes        map[string]int64
	errs         map[string]error
}

// instance's admin key and serves /apisix/admin/<type>.
func (p *NodePoller) fetchAdminList(ctx context.Context, instance *models.Instance, resourceType string) (fingerprint string, maxIndex int64, err error) {
	url := strings.TrimRight(instance.AdminAPIURL, "/") + "/apisix/admin/" + resourceType
	return p.fetchFingerprint(ctx, url, instance.AdminKey)
}

// fetchControlList fetches a resource list from a node's Control API, which
// is unauthenticated and serves /v1/<type> (spec v3.0 §1, §5.4: paths are
// rebuilt, never taken from user input).
func (p *NodePoller) fetchControlList(ctx context.Context, node *models.Node, resourceType string) (fingerprint string, maxIndex int64, err error) {
	url, err := NodeEndpoint(node.ControlAPIURL, "/v1/"+resourceType)
	if err != nil {
		return "", 0, err
	}
	return p.fetchFingerprint(ctx, url, "")
}

// fetchFingerprint downloads a resource list and computes its fingerprint:
// the SHA-256 of the sorted "id:modifiedIndex" pairs (spec v3.0 §3.5 — the
// JSON key order is not stable across nodes, so raw bodies are never hashed).
// Both wire shapes are accepted: an Admin API object {"total":N,"list":[...]}
// and a bare Control API array, where an empty list is {} per the spike.
func (p *NodePoller) fetchFingerprint(ctx context.Context, url, apiKey string) (fingerprint string, maxIndex int64, err error) {
	client := BuildHTTPClient(p.guard)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	if apiKey != "" {
		req.Header.Set("X-API-KEY", apiKey)
	}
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

	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	pairs, err := extractIndexPairs(body)
	if err != nil {
		return "", 0, err
	}

	for _, pair := range pairs {
		if pair.modifiedIndex > maxIndex {
			maxIndex = pair.modifiedIndex
		}
	}

	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].id != pairs[j].id {
			return pairs[i].id < pairs[j].id
		}
		return pairs[i].modifiedIndex < pairs[j].modifiedIndex
	})
	encoded := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		encoded = append(encoded, fmt.Sprintf("%s:%d", pair.id, pair.modifiedIndex))
	}
	hash := sha256.Sum256([]byte(strings.Join(encoded, ",")))
	fingerprint = hex.EncodeToString(hash[:])

	return fingerprint, maxIndex, nil
}

// indexPair is one "id:modifiedIndex" couple extracted from a list response.
type indexPair struct {
	id            string
	modifiedIndex int64
}

// extractIndexPairs pulls the (id, modifiedIndex) couples out of either wire
// shape. In both the Admin API and the Control API the resource id lives at
// item.value.id while modifiedIndex sits at the item level.
func extractIndexPairs(body []byte) ([]indexPair, error) {
	items, err := decodeListItems(body)
	if err != nil {
		return nil, err
	}

	pairs := make([]indexPair, 0, len(items))
	for _, item := range items {
		id := resourceIdOf(item)
		if id == "" {
			continue
		}
		var modifiedIndex int64
		if mi, ok := item["modifiedIndex"].(float64); ok {
			modifiedIndex = int64(mi)
		}
		pairs = append(pairs, indexPair{id: id, modifiedIndex: modifiedIndex})
	}
	return pairs, nil
}

// decodeListItems accepts a bare JSON array (Control API) or an object with a
// "list" key (Admin API). An empty {} decodes to no items.
func decodeListItems(body []byte) ([]map[string]interface{}, error) {
	var arr []interface{}
	if err := json.Unmarshal(body, &arr); err == nil {
		return toMaps(arr), nil
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, fmt.Errorf("unparseable resource list: %w", err)
	}
	if list, ok := obj["list"].([]interface{}); ok {
		return toMaps(list), nil
	}
	return nil, nil
}

func toMaps(items []interface{}) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]interface{}); ok {
			out = append(out, m)
		}
	}
	return out
}

// resourceIdOf reads the resource id: item.value.id, falling back to item.id.
func resourceIdOf(item map[string]interface{}) string {
	if value, ok := item["value"].(map[string]interface{}); ok {
		if id, ok := value["id"].(string); ok && id != "" {
			return id
		}
	}
	if id, ok := item["id"].(string); ok {
		return id
	}
	return ""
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

// runSchemaCycle fetches and compares plugin schemas. The comparison is
// informative only: a divergence (expected during a rolling upgrade) never
// degrades cluster_health (spec v3.0 §3.6).
func (p *NodePoller) runSchemaCycle(ctx context.Context, instanceID string) {
	nodes, _ := p.listNodes(ctx, instanceID)

	var mu sync.Mutex
	fingerprints := make(map[string]string, len(nodes))
	var wg sync.WaitGroup
	for _, node := range nodes {
		if !node.Enabled {
			continue
		}
		wg.Add(1)
		p.sem <- struct{}{}
		go func(n *models.Node) {
			defer wg.Done()
			defer func() { <-p.sem }()
			fp := p.fetchSchemaFingerprint(ctx, n)
			mu.Lock()
			fingerprints[n.ID] = fp
			mu.Unlock()
		}(node)
	}
	wg.Wait()

	// Compare fingerprints across the enabled nodes of the instance.
	distinct := make(map[string]bool, len(fingerprints))
	for _, fp := range fingerprints {
		distinct[fp] = true
	}
	for _, node := range nodes {
		if !node.Enabled {
			continue
		}
		fp := fingerprints[node.ID]
		p.cache.Update(instanceID, node.ID, func(status *models.NodeStatusCache) {
			if fp == "" {
				status.Plugins.State = models.PluginSyncUnknown
			} else if len(fingerprints) == 1 {
				// A single node gives nothing to compare against.
				status.Plugins.State = models.PluginSyncNA
			} else if len(distinct) == 1 {
				status.Plugins.State = models.PluginSyncSame
			} else {
				status.Plugins.State = models.PluginSyncDifferent
			}
			status.Plugins.SchemaFingerprint = fp
		})
	}
}

// fetchSchemaFingerprint fetches /v1/plugins and returns the hash of its
// canonicalized (key-sorted) JSON, or "" when the fetch or parse fails.
func (p *NodePoller) fetchSchemaFingerprint(ctx context.Context, node *models.Node) string {
	url, err := NodeEndpoint(node.ControlAPIURL, "/v1/schema")
	if err != nil {
		return ""
	}
	client := BuildHTTPClient(p.guard)

	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ""
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, p.cfg.Node.MaxBodyBytes+1))

	// Canonicalize JSON (sort keys)
	var obj interface{}
	if err := json.Unmarshal(body, &obj); err != nil {
		return ""
	}
	canonical, _ := json.Marshal(canonicalizeJSON(obj))

	hash := sha256.Sum256(canonical)
	return hex.EncodeToString(hash[:])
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
		vals := make([]interface{}, len(val))
		for i := range val {
			vals[i] = canonicalizeJSON(val[i])
		}
		// Array order is not stable between workers either (the /v1/schema
		// enum lists differ in order across nodes, spike §3.5 finding): sort
		// by canonical form so the fingerprint only reflects content.
		sort.Slice(vals, func(i, j int) bool {
			bi, _ := json.Marshal(vals[i])
			bj, _ := json.Marshal(vals[j])
			return string(bi) < string(bj)
		})
		return vals
	default:
		return val
	}
}

// Helper methods for etcd access

func (p *NodePoller) listInstances(ctx context.Context) ([]*models.Instance, error) {
	kvs, err := p.store.List(ctx, models.KeyPrefixInstances)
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
	if err := p.store.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance); err != nil {
		return nil, err
	}
	return &instance, nil
}

func (p *NodePoller) listNodes(ctx context.Context, instanceID string) ([]*models.Node, error) {
	kvs, err := p.store.List(ctx, models.KeyPrefixNodes+instanceID+"/")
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

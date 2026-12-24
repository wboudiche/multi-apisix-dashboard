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
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

var ErrTooLarge = errors.New("response too large")

// maxSchemaBytes bounds the /v1/schema read, which is parsed whole to hash
// it (a few hundred KiB in practice). The listings are streamed and take
// NODE_MAX_BODY_BYTES instead.
const maxSchemaBytes int64 = 8 << 20

// NodePoller manages periodic polling of node status
type NodePoller struct {
	store  NodeStore
	cfg    *config.Config
	cache  *cache.NodeStatusCache
	guard  NodeGuard
	sem    chan struct{}
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// driftCounts holds, per "instance/node/type", how many consecutive syncs
	// each settled key has differed (map[string]int); refPrev, per
	// "instance/type", the reference listing of the previous sync (revMap),
	// which tells a settled key from one still being written; refSeen, per
	// "instance/type" too, what was deleted at the CP (seenListing), which
	// tells a node that missed a delete from one that is ahead (aheadOf).
	driftCounts sync.Map
	refPrev     sync.Map
	refSeen     sync.Map
	// syncLocks holds, per instance, the *sync.Mutex its syncs take one at a
	// time (lockSync).
	syncLocks sync.Map

	// mu guards polled: the instances that have a polling goroutine, and what
	// stops it. Instances are re-scanned periodically so one registered after
	// the backend started gets a poller too, and one deleted loses its own.
	mu     sync.Mutex
	polled map[string]context.CancelFunc
	// stopped ends when the poller stops (Start), and with it any probe made
	// out of turn (ProbeNodeNow). Guarded by mu too.
	stopped context.Context

	// admin and nodes check the Admin APIs of the servers of a standard
	// cluster; nil until WithClusterAdmin, and nothing is checked then.
	admin *ClusterAdmin
	nodes *NodeService
	// adminDiffers counts, per "instance/node", how many syncs in a row a
	// server's Admin API gave another configuration than the cluster's.
	adminDiffers sync.Map

	// dns finds the nodes of the instances that take them from it; nil until
	// WithDNS, and every node is a stored one then.
	dns *DNSNodes
}

// WithDNS has the poller supervise the nodes found by DNS.
func (p *NodePoller) WithDNS(dns *DNSNodes) *NodePoller {
	p.dns = dns
	return p
}

// listNodes is the nodes of an instance. Those found by DNS are as they were
// last found, unless ask has them found again.
//
// A lookup that failed is an error, not a list: it says nothing of the nodes.
// Read as "no node", one DNS timeout had runPollCycle forget every node of
// the cluster, its state, its drift counters and its Admin API's with it.
// A name that answers with no address (dns_empty, a headless Service with no
// pod) does have none.
func (p *NodePoller) listNodes(ctx context.Context, instanceID string, ask bool) ([]*models.Node, error) {
	if p.dns != nil {
		instance, err := p.getInstance(ctx, instanceID)
		if err != nil {
			return nil, err
		}
		if instance.NodesFromDNS() {
			var list NodeList
			if ask {
				list = p.dns.Refresh(ctx, instance)
			} else {
				list = p.dns.Nodes(ctx, instance)
			}
			if list.Problem == models.ClusterReasonDNSFailed {
				return nil, fmt.Errorf("the DNS lookup of its nodes failed: %s", list.Detail)
			}
			return list.Nodes, nil
		}
	}
	return listStoredNodes(ctx, p.store, instanceID)
}

// adminDifferences is how many differing syncs in a row take a server out of
// use: one could be a change seen halfway.
const adminDifferences = 2

// WithClusterAdmin has the poller check the Admin APIs of the servers of the
// standard clusters, and verify them.
func (p *NodePoller) WithClusterAdmin(admin *ClusterAdmin, nodes *NodeService) *NodePoller {
	p.admin, p.nodes = admin, nodes
	return p
}

// NewNodePoller creates a new node poller
func NewNodePoller(etcd *EtcdClient, cfg *config.Config, statusCache *cache.NodeStatusCache) *NodePoller {
	pollTimeout, _ := time.ParseDuration(cfg.Node.PollTimeout)
	return &NodePoller{
		store: etcd,
		cfg:   cfg,
		cache: statusCache,
		guard: NodeGuard{
			AllowLoopback: cfg.Node.AllowLoopback,
			Timeout:       pollTimeout,
			BlockCGNAT:    cfg.Node.BlockCGNAT,
			BlockedCIDRs:  cfg.Node.BlockedCIDRs,
		},
		sem:    make(chan struct{}, cfg.Node.PollConcurrency),
		polled: make(map[string]context.CancelFunc),
	}
}

// Start begins polling every instance: any of them may carry nodes. The instance list is
// re-scanned periodically so instances registered after the backend started
// (the normal path: the operator registers a CP through the UI) get a poller
// too — spec v3.0 §5.5 expects the poller to cover every instance that has them.
func (p *NodePoller) Start(ctx context.Context) {
	ctx, p.cancel = context.WithCancel(ctx)
	p.mu.Lock()
	p.stopped = ctx
	p.mu.Unlock()

	// Immediate first scan, then periodic re-scan.
	p.discoverInstances(ctx)
	// Waited for like the pollers it starts: were it not, the last of those
	// ending with its instance would end the wait while this adds another.
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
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

// discoverInstances spawns a polling goroutine for every instance that does
// not have one yet, and stops those of the instances that were deleted.
func (p *NodePoller) discoverInstances(ctx context.Context) {
	instances, err := p.listInstances(ctx)
	if err != nil {
		log.Printf("[poller] failed to list instances: %v", err)
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.polled == nil {
		p.polled = make(map[string]context.CancelFunc)
	}

	registered := make(map[string]bool, len(instances))
	for _, instance := range instances {
		registered[instance.ID] = true
		if _, exists := p.polled[instance.ID]; exists {
			continue
		}
		instanceCtx, stop := context.WithCancel(ctx)
		p.polled[instance.ID] = stop
		p.wg.Add(1)
		log.Printf("[poller] watching instance %s (%s)", instance.ID, instance.Name)
		go func(instanceID string) {
			defer p.wg.Done()
			p.pollInstance(instanceCtx, instanceID)
			// Once its last cycle is over, which would write it back.
			if ctx.Err() == nil {
				p.forgetInstance(instanceID)
			}
		}(instance.ID)
	}

	for id, stop := range p.polled {
		if !registered[id] {
			log.Printf("[poller] instance %s was deleted, no longer watched", id)
			stop()
			delete(p.polled, id)
		}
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
	// It ends when the poller stops. The handlers run it detached from their
	// request, and a sync waiting for the lock it holds kept Stop waiting
	// until its own timeouts ran out, before the server's grace started.
	p.mu.Lock()
	stopped := p.stopped
	p.mu.Unlock()
	if stopped != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(stopped, cancel)()
	}
	// Between two syncs of the instance: one under way would count on from
	// the counters it read before they were dropped.
	unlock := p.lockSync(instanceID)
	// A node created, moved or enabled again starts its drift counters over
	// (spec v3.1 §3.7).
	p.forgetDrift(instanceID, node.ID)
	p.probeNode(ctx, instanceID, node)
	if instance := p.clusterOf(ctx, instanceID); instance != nil {
		p.probeAdminAPI(ctx, instance, node)
	}
	// Its configuration is compared at once, for the page to show it, and
	// counts for nothing: a sync counts towards a drift a sync interval after
	// the last. Counted, this one confirmed the drift of any node of the
	// instance a second after a scheduled sync had found it pending.
	p.syncConfig(ctx, instanceID, node.ID)
	unlock()
	// The schema cycle covers the whole instance — a small superset of "this
	// node", cheap at the node counts a cluster carries, and it counts nothing.
	p.runSchemaCycle(ctx, instanceID)
}

// lockSync has the syncs of an instance run one at a time: each reads and
// writes its drift counters and the reference's last listing.
func (p *NodePoller) lockSync(instanceID string) (unlock func()) {
	lock, _ := p.syncLocks.LoadOrStore(instanceID, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// pollInstance runs three independent tickers for one instance
func (p *NodePoller) pollInstance(ctx context.Context, instanceID string) {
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
	// Read before the list, so that a node missing from it was deleted: read
	// after, it could be one created and probed in between.
	gone := p.cache.GetAllForInstance(instanceID)
	nodes, err := p.listNodes(ctx, instanceID, true)
	if err != nil {
		log.Printf("[poller] %s: failed to list nodes: %v", instanceID, err)
		return
	}
	for _, node := range nodes {
		delete(gone, node.ID)
	}
	for nodeID := range gone {
		p.forgetNode(instanceID, nodeID)
	}

	var instance *models.Instance
	if slices.ContainsFunc(nodes, func(n *models.Node) bool { return n.AdminAPIURL != "" }) {
		instance = p.clusterOf(ctx, instanceID)
	}

	var wg sync.WaitGroup
	if instance != nil {
		// The cluster's own, when no server that is checked below has it: it
		// is known to answer again by being asked.
		p.sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-p.sem }()
			if !slices.ContainsFunc(nodes, func(n *models.Node) bool {
				return n.Enabled && sameAdminAPI(n.AdminAPIURL, instance.AdminAPIURL)
			}) {
				p.admin.check(ctx, instance, nil)
			}
		})
	}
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
			if instance != nil {
				p.probeAdminAPI(ctx, instance, n)
			}
		}(node)
	}
	wg.Wait()
}

// clusterOf is the instance when its servers can have an Admin API, nil when
// they cannot or it could not be read.
func (p *NodePoller) clusterOf(ctx context.Context, instanceID string) *models.Instance {
	if p.admin == nil {
		return nil
	}
	instance, err := p.getInstance(ctx, instanceID)
	if err != nil || !hasServers(instance) {
		return nil
	}
	return instance
}

// probeAdminAPI checks the Admin API of a server of a standard cluster.
func (p *NodePoller) probeAdminAPI(ctx context.Context, instance *models.Instance, node *models.Node) {
	state := models.AdminAPIStateNotConfigured
	if node.AdminAPIURL != "" {
		state = p.admin.check(ctx, instance, node)
	}
	if state == models.AdminAPIStateUp {
		state = p.usableState(instance, node, AdminAPIVerified(instance, node))
	}
	p.cache.Update(instance.ID, node.ID, func(status *models.NodeStatusCache) {
		status.AdminAPIState = state
	})
}

// usableState is the state of a server's Admin API that answers.
func (p *NodePoller) usableState(instance *models.Instance, node *models.Node, verified bool) models.AdminAPIState {
	if verified || sameAdminAPI(node.AdminAPIURL, instance.AdminAPIURL) {
		return models.AdminAPIStateUp
	}
	if n, ok := p.adminDiffers.Load(instance.ID + "/" + node.ID); ok && n.(int) >= adminDifferences {
		return models.AdminAPIStateDifferent
	}
	return models.AdminAPIStateNotVerified
}

// verifyAdminAPI compares a server's configuration with the cluster's, and
// takes it in use or out of it (clusters spec §4.2). own is the cluster's, as
// its own Admin API gives it.
func (p *NodePoller) verifyAdminAPI(ctx context.Context, instance *models.Instance, node *models.Node, own configLists) {
	if node.AdminAPIURL == "" || sameAdminAPI(node.AdminAPIURL, instance.AdminAPIURL) {
		return
	}
	key := instance.ID + "/" + node.ID
	was := AdminAPIVerified(instance, node)
	verified := was
	switch p.admin.compareOnce(ctx, instance, node, own) {
	case ConfigUnknown:
		return
	case ConfigSame:
		p.adminDiffers.Delete(key)
		verified = true
	case ConfigDifferent:
		times := 1
		if n, ok := p.adminDiffers.Load(key); ok {
			times += n.(int)
		}
		p.adminDiffers.Store(key, times)
		if times >= adminDifferences {
			verified = false
		}
	}
	// A mark left by another Admin API of the cluster goes too: the cluster may
	// be given that one back.
	if verified != was || (!verified && node.VerifiedAdminAPIURL != "") {
		if was {
			log.Printf("[poller] %s: the Admin API of node %s no longer has the cluster's configuration, and is not used any more", instance.ID, node.Name)
		}
		if err := p.nodes.SetAdminAPIVerified(ctx, instance, node.ID, node.AdminAPIURL, verified); err != nil {
			log.Printf("[poller] %s: could not record whether the Admin API of node %s is verified: %v", instance.ID, node.Name, err)
			return
		}
	}
	p.cache.Update(instance.ID, node.ID, func(status *models.NodeStatusCache) {
		// The comparison was read from it: it answers.
		status.AdminAPIState = p.usableState(instance, node, verified)
	})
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
		var gwErr error
		gwState, gwHTTPStatus, gwLatency, gwErr = p.probeTraffic(ctx, node)
		// Each names the address that failed.
		err = errors.Join(err, gwErr)
	}

	// Compute overall node state, and why it is degraded when it is
	state, reason := p.computeNodeState(reachable, gwState)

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
		status.DegradedReason = reason
		if err != nil {
			status.LastError = err.Error()
		} else {
			status.LastError = ""
		}
	})
}

// computeNodeState determines the overall node state from probe results, and
// for a degraded node the channel that fails (spec v3.0 §3.2). The reason is
// empty for any other state.
func (p *NodePoller) computeNodeState(controlReachable bool, gatewayState models.GatewayState) (models.NodeState, string) {
	if !controlReachable {
		if gatewayState == models.GatewayStateUp {
			return models.NodeStateDegraded, models.DegradedReasonControlAPIDown
		}
		return models.NodeStateUnreachable, "" // Both down or only control configured and down
	}

	// Control API reachable
	switch gatewayState {
	case models.GatewayStateDown:
		return models.NodeStateDegraded, models.DegradedReasonGatewayDown
	case models.GatewayStateTLSError:
		return models.NodeStateDegraded, models.DegradedReasonGatewayTLSError
	}

	return models.NodeStateHealthy, ""
}

// probeReachability checks if the Control API responds
func (p *NodePoller) probeReachability(ctx context.Context, node *models.Node) (reachable bool, latencyMs int64, err error) {
	start := time.Now()
	client := nodeClient(p.guard, node)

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
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Something answers there that is not a Control API, usually the
		// gateway port given in its place.
		return false, latencyMs, fmt.Errorf("%s answered HTTP %d", url, resp.StatusCode)
	}
	return true, latencyMs, nil
}

// probeTraffic checks if the gateway port is serving traffic
func (p *NodePoller) probeTraffic(ctx context.Context, node *models.Node) (state models.GatewayState, httpStatus int, latencyMs int64, err error) {
	if node.GatewayURL == "" {
		return models.GatewayStateNotConfigured, 0, 0, nil
	}

	start := time.Now()
	client := BuildHTTPClient(p.guard)

	base, err := NodeBaseURL(node.GatewayURL)
	if err != nil {
		return models.GatewayStateDown, 0, 0, err
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", base, nil)
	resp, err := client.Do(req)
	latencyMs = time.Since(start).Milliseconds()

	if err != nil {
		// Check for TLS error
		errStr := err.Error()
		if strings.Contains(errStr, "certificate") || strings.Contains(errStr, "tls") {
			return models.GatewayStateTLSError, 0, latencyMs, err
		}
		return models.GatewayStateDown, 0, latencyMs, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))

	return models.GatewayStateUp, resp.StatusCode, latencyMs, nil
}

// runSyncCycle is a scheduled sync of an instance's configuration: the only
// kind that counts towards a drift, a sync interval after the last.
func (p *NodePoller) runSyncCycle(ctx context.Context, instanceID string) {
	unlock := p.lockSync(instanceID)
	defer unlock()
	p.syncConfig(ctx, instanceID, "")
}

// syncConfig checks config synchronization. The CP reference (spec v3.0
// §3.5) is the primary mechanism; when it is unavailable the comparison
// falls back to the inter-node group (the largest group sharing a
// fingerprint). With only empty it is a sync that counts: it keeps the
// reference's listing, advances the drift counters and verifies the Admin
// APIs of the servers. With only a node's id it shows that node's state and
// keeps nothing. The caller holds lockSync.
func (p *NodePoller) syncConfig(ctx context.Context, instanceID, only string) {
	counts := only == ""
	instance, err := p.getInstance(ctx, instanceID)
	if err != nil {
		log.Printf("[poller] %s: failed to get instance: %v", instanceID, err)
		return
	}

	nodes, err := p.listNodes(ctx, instanceID, false)
	if err != nil {
		return
	}
	enabled := make([]*models.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.Enabled {
			enabled = append(enabled, node)
		}
	}
	// An instance with no node to compare costs no call to its Admin API.
	if len(enabled) == 0 {
		return
	}

	resourceTypes := syncedTypes

	// CP reference - the Admin API of the Control Plane, authenticated with
	// the instance's admin key, read once for all of the instance's nodes,
	// and first, so a node read after it can only be ahead of it.
	cpLists := make(configLists, len(resourceTypes))
	cpErrs := make(map[string]error, len(resourceTypes))
	for _, resourceType := range resourceTypes {
		cpLists[resourceType], cpErrs[resourceType] = p.fetchAdminList(ctx, instance, resourceType)
	}
	if counts {
		p.verifyAdminAPIs(ctx, instance, enabled)
	}
	if cpErrs["routes"] != nil {
		log.Printf("[poller] %s: CP reference unavailable, falling back to inter-node comparison: %v", instanceID, cpErrs["routes"])
	}

	// Read every enabled node's listings in parallel.
	type nodeLists struct {
		lists map[string]revMap
		errs  map[string]error
	}
	results := make(map[string]*nodeLists, len(enabled))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, node := range enabled {
		wg.Add(1)
		p.sem <- struct{}{}
		go func(n *models.Node) {
			defer wg.Done()
			defer func() { <-p.sem }()
			res := &nodeLists{lists: map[string]revMap{}, errs: map[string]error{}}
			for _, resourceType := range resourceTypes {
				res.lists[resourceType], res.errs[resourceType] = p.fetchControlList(ctx, n, resourceType)
			}
			mu.Lock()
			results[n.ID] = res
			mu.Unlock()
		}(node)
	}
	wg.Wait()

	type typeResult struct {
		state     models.ConfigSyncState
		max       int64
		diff      models.ConfigDiff
		cycles    int
		behind    bool
		ahead     bool
		hasDiffer bool
	}
	perNode := make(map[string]map[string]typeResult, len(enabled))
	for _, node := range enabled {
		perNode[node.ID] = map[string]typeResult{}
	}

	for _, resourceType := range resourceTypes {
		// The reference: the CP, or the largest group of nodes holding the
		// same listing when the CP cannot be read (spec v3.1 §3.7).
		ref, refErr := cpLists[resourceType], cpErrs[resourceType]
		referenceIsCP := refErr == nil
		var answered []revMap
		for _, node := range enabled {
			if res := results[node.ID]; res != nil && res.errs[resourceType] == nil {
				answered = append(answered, res.lists[resourceType])
			}
		}
		if !referenceIsCP && !errors.Is(refErr, ErrTooLarge) {
			if group, ok := groupReference(answered); ok {
				ref, refErr = group, nil
			}
		}

		refKey := instanceID + "/" + resourceType
		var prev revMap
		if refErr == nil {
			if v, ok := p.refPrev.Load(refKey); ok {
				prev = v.(revMap)
			}
			if counts {
				p.refPrev.Store(refKey, ref)
			}
		}
		refTop := ref.maxRevision()
		bound := p.aheadOf(refKey, instance, ref, answered, len(answered) == len(nodes), referenceIsCP, counts)

		for _, node := range enabled {
			if !counts && node.ID != only {
				continue
			}
			countKey := instanceID + "/" + node.ID + "/" + resourceType
			nodeList, nodeErr := revMap(nil), error(errors.New("node not read"))
			if res := results[node.ID]; res != nil {
				nodeList, nodeErr = res.lists[resourceType], res.errs[resourceType]
			}
			r := typeResult{max: nodeList.maxRevision()}

			switch {
			case errors.Is(nodeErr, ErrTooLarge) || errors.Is(refErr, ErrTooLarge):
				r.state = models.ConfigSyncTooLarge
			case nodeErr != nil || refErr != nil:
				r.state = models.ConfigSyncNA
			default:
				d := compareToReference(nodeList, ref, prev, bound)
				var prevCounts map[string]int
				if v, ok := p.driftCounts.Load(countKey); ok {
					prevCounts = v.(map[string]int)
				}
				state, keyCounts, top := confirmDrift(prevCounts, d, p.cfg.Node.DriftConfirmations)
				if counts && len(keyCounts) == 0 {
					p.driftCounts.Delete(countKey)
				} else if counts {
					p.driftCounts.Store(countKey, keyCounts)
				}
				r.state, r.cycles = state, top
				r.hasDiffer = len(d.differing) > 0
				if r.hasDiffer {
					r.diff = diffSummary(d, ref)
					// Hints for the drawer: a node that differs while holding
					// older revisions is behind, one holding newer ones ahead. One
					// that missed a delete is neither: it is not ahead for holding
					// what was deleted.
					r.behind = r.max < refTop
					r.ahead = bound.anyAhead(nodeList)
				}
			}
			perNode[node.ID][resourceType] = r
		}
	}

	// One update per node: the per-type states, their rollup (spec v3.0
	// §3.5: drift > drift_pending > too_large > unknown > na > in_sync), the
	// types in confirmed drift and the differing ids.
	for _, node := range enabled {
		if !counts && node.ID != only {
			continue
		}
		types := perNode[node.ID]
		p.cache.Update(instanceID, node.ID, func(status *models.NodeStatusCache) {
			status.Config.RoutesState = types["routes"].state
			status.Config.ServicesState = types["services"].state
			status.Config.UpstreamsState = types["upstreams"].state
			status.Config.MaxIndexRoutes = types["routes"].max
			status.Config.MaxIndexServices = types["services"].max
			status.Config.MaxIndexUpstreams = types["upstreams"].max
			status.Config.State = p.cumulativeConfigState(status.Config.RoutesState, status.Config.ServicesState, status.Config.UpstreamsState)
			status.Config.DriftTypes = nil
			status.Config.Diff = nil
			status.Config.DriftCycles = 0
			status.Config.Behind, status.Config.Ahead = false, false
			for _, resourceType := range resourceTypes {
				r := types[resourceType]
				if r.state == models.ConfigSyncDrift {
					status.Config.DriftTypes = append(status.Config.DriftTypes, resourceType)
				}
				if r.hasDiffer {
					if status.Config.Diff == nil {
						status.Config.Diff = map[string]models.ConfigDiff{}
					}
					status.Config.Diff[resourceType] = r.diff
				}
				if r.cycles > status.Config.DriftCycles {
					status.Config.DriftCycles = r.cycles
				}
				status.Config.Behind = status.Config.Behind || r.behind
				status.Config.Ahead = status.Config.Ahead || r.ahead
			}
		})
	}
}

// verifyAdminAPIs verifies the servers of a standard cluster. Against the
// cluster's own Admin API, read again for it: the reference above may have
// come from one of the servers.
func (p *NodePoller) verifyAdminAPIs(ctx context.Context, instance *models.Instance, enabled []*models.Node) {
	if p.admin == nil || !hasServers(instance) || !slices.ContainsFunc(enabled, func(n *models.Node) bool {
		return n.AdminAPIURL != "" && !sameAdminAPI(n.AdminAPIURL, instance.AdminAPIURL)
	}) {
		return
	}
	own, err := p.admin.readLists(ctx, instance, nil)
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, node := range enabled {
		p.sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-p.sem }()
			p.verifyAdminAPI(ctx, instance, node, own)
		})
	}
	wg.Wait()
}

// seenListing is what is remembered of one instance and type from the last sync
// that read the CP.
type seenListing struct {
	adminURL string
	// last is what the CP listed, and gone the highest revision of the
	// resources that left its listings.
	last revMap
	gone int64
	// held is what the nodes had that the CP did not list, or listed at a
	// lower revision: written since, or deleted. The next read of the CP tells.
	// What was already known to be deleted stays while a node is not read.
	held revMap
	// deleted are those of the previous held that the CP still did not list:
	// known to be deleted.
	deleted revMap
}

// aheadOf is what tells a resource that was written after the reference was
// read from one that a node kept for having missed its delete, when the
// reference lists neither. Not the top of the current listing alone: a delete
// takes its resource out of the listing, so that top can fall below a resource
// a node still holds, and below everything once the last resource of a type is
// deleted. So what was deleted counts too, known in two ways:
//
//   - the CP listed it, and no longer does;
//   - a node held it, and the CP, read again since, does not list it. That is
//     how a resource changed or created and then deleted between two reads of
//     the CP is known, and one deleted before the backend started.
//
// Those only, not all the CP ever listed: with the CP down the reference is
// the largest group of nodes, and when that group is the one behind, a node
// that has what the CP listed last is ahead of it. And those of one etcd only:
// the revisions of a cluster given another Admin API start over. Kept in
// memory by the syncs that count.
func (p *NodePoller) aheadOf(refKey string, instance *models.Instance, ref revMap, nodes []revMap, allRead, isCP, counts bool) aheadBound {
	adminURL := NormalizeAdminAPIURL(instance.AdminAPIURL)
	var seen seenListing
	if v, ok := p.refSeen.Load(refKey); ok && v.(seenListing).adminURL == adminURL {
		seen = v.(seenListing)
	}
	if isCP {
		for id, revision := range seen.last {
			if _, listed := ref[id]; !listed {
				seen.gone = max(seen.gone, revision)
			}
		}
		// Replaced, not changed: what is stored is another sync's to read.
		seen.deleted = revMap{}
		for id, revision := range seen.held {
			if _, listed := ref[id]; !listed {
				seen.deleted[id] = revision
			}
		}
		if counts {
			held := revMap{}
			if !allRead {
				// A node that did not answer, or is disabled, may still hold what
				// was deleted: forgotten, it would read as ahead when the node is
				// back.
				maps.Copy(held, seen.deleted)
			}
			for _, node := range nodes {
				for id, revision := range node {
					if revision > ref[id] {
						held[id] = max(held[id], revision)
					}
				}
			}
			p.refSeen.Store(refKey, seenListing{adminURL: adminURL, last: ref, gone: seen.gone, held: held, deleted: seen.deleted})
		}
	}
	return aheadBound{top: max(ref.maxRevision(), seen.gone), deleted: seen.deleted}
}

// forgetNode drops what is remembered of a deleted node.
func (p *NodePoller) forgetNode(instanceID, nodeID string) {
	p.cache.Delete(instanceID, nodeID)
	p.forgetDrift(instanceID, nodeID)
}

// forgetInstance drops what is remembered of a deleted instance.
func (p *NodePoller) forgetInstance(instanceID string) {
	for nodeID := range p.cache.GetAllForInstance(instanceID) {
		p.forgetNode(instanceID, nodeID)
	}
	for _, resourceType := range syncedTypes {
		p.refPrev.Delete(instanceID + "/" + resourceType)
		p.refSeen.Delete(instanceID + "/" + resourceType)
	}
	p.syncLocks.Delete(instanceID)
	if p.admin != nil {
		p.admin.forget(instanceID)
	}
	if p.dns != nil {
		p.dns.forget(instanceID)
	}
}

// forgetDrift drops a node's drift counters, for every type, and its Admin
// API's.
func (p *NodePoller) forgetDrift(instanceID, nodeID string) {
	p.adminDiffers.Delete(instanceID + "/" + nodeID)
	for _, resourceType := range syncedTypes {
		p.driftCounts.Delete(instanceID + "/" + nodeID + "/" + resourceType)
	}
}

// fetchAdminList fetches a resource list from the instance's Admin API, the
// reference its nodes are compared to. Not through the node guard, which is
// for the addresses of nodes: this one the whole dashboard calls, on loopback
// too. A redirect is not followed, as it would take the admin key along.
func (p *NodePoller) fetchAdminList(ctx context.Context, instance *models.Instance, resourceType string) (revMap, error) {
	client := &http.Client{
		Timeout:       p.guard.Timeout,
		CheckRedirect: noRedirect,
	}
	resp, err := CallAdminAPI(ctx, client, instance, AdminCall{Path: "/" + resourceType})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return readRevMap(resp, p.cfg.Node.MaxBodyBytes)
}

// fetchControlList fetches a resource list from a node's Control API, which
// is unauthenticated and serves /v1/<type> (spec v3.0 §1, §5.4: paths are
// rebuilt, never taken from user input).
func (p *NodePoller) fetchControlList(ctx context.Context, node *models.Node, resourceType string) (revMap, error) {
	url, err := NodeEndpoint(node.ControlAPIURL, "/v1/"+resourceType)
	if err != nil {
		return nil, err
	}
	return p.fetchRevMap(ctx, node, url)
}

// fetchRevMap downloads a resource listing from a node.
func (p *NodePoller) fetchRevMap(ctx context.Context, node *models.Node, url string) (revMap, error) {
	client := nodeClient(p.guard, node)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return readRevMap(resp, p.cfg.Node.MaxBodyBytes)
}

// readRevMap reads a resource listing and keeps each resource's id and
// revision (spec v3.1 §3.7). Both wire shapes are accepted: an Admin API
// object {"total":N,"list":[...]} and a bare Control API array, where an empty
// listing is {} per the spike.
func readRevMap(resp *http.Response, limit int64) (revMap, error) {
	// The size is a guard against an endless or absurd body, not a memory
	// budget: the listing is decoded one entry at a time and only each
	// entry's id and revision is kept, so memory follows the number of
	// resources, not the size of the body. A declared length past the limit
	// is refused before reading a byte; a chunked body is counted as it is
	// read.
	if resp.ContentLength > limit {
		return nil, ErrTooLarge
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	pairs, err := streamIndexPairs(&capReader{r: resp.Body, left: limit})
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return nil, ErrTooLarge
		}
		return nil, err
	}
	list := make(revMap, len(pairs))
	for _, pair := range pairs {
		list[pair.id] = pair.modifiedIndex
	}
	return list, nil
}

// indexPair is one "id:modifiedIndex" couple extracted from a list response.
type indexPair struct {
	id            string
	modifiedIndex int64
}

// capReader passes at most left bytes, then answers ErrTooLarge if the body
// goes on: a body that ends exactly at the limit is accepted.
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		var one [1]byte
		for {
			n, err := c.r.Read(one[:])
			if n > 0 {
				return 0, ErrTooLarge
			}
			if err != nil {
				return 0, err
			}
		}
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

// listEntry is what is kept of one listing entry. In both the Admin API and
// the Control API the resource id lives at value.id, with id as a fallback,
// and modifiedIndex sits at the entry level. Every other field is skipped by
// the decoder without being kept.
type listEntry struct {
	ID    json.RawMessage `json:"id"`
	Value struct {
		ID json.RawMessage `json:"id"`
	} `json:"value"`
	ModifiedIndex json.RawMessage `json:"modifiedIndex"`
	// OrigModifiedIndex is the revision of the route as written, which the
	// Control API gives beside the one of the route it uses; the merged one
	// may differ from the Admin API's for a route that uses a service, so
	// this one is preferred when present (spec v3.1 §3.7). APISIX 3.16 gives
	// both equal on its listings.
	OrigModifiedIndex json.RawMessage `json:"orig_modifiedIndex"`
}

// streamIndexPairs reads a resource listing one entry at a time and keeps
// only the (id, modifiedIndex) couples, so a listing of any size costs the
// memory of its couples plus one entry. It takes both wire shapes: a bare
// array (Control API, where an empty listing is {}) and an object whose
// "list" holds the entries (Admin API, {"total":N,"list":[...]}). An entry
// that is not an object, or has no string id, is skipped, as before.
func streamIndexPairs(r io.Reader) ([]indexPair, error) {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("unparseable resource list: %w", err)
	}
	switch tok {
	case json.Delim('['):
		return readEntries(dec)
	case json.Delim('{'):
		var pairs []indexPair
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("unparseable resource list: %w", err)
			}
			if key, _ := keyTok.(string); key != "list" {
				if err := skipValue(dec); err != nil {
					return nil, err
				}
				continue
			}
			valTok, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("unparseable resource list: %w", err)
			}
			if valTok == json.Delim('[') {
				if pairs, err = readEntries(dec); err != nil {
					return nil, err
				}
				continue
			}
			// A "list" that is not an array ({} or null) holds no entry.
			if d, ok := valTok.(json.Delim); ok {
				if err := skipRest(dec, d); err != nil {
					return nil, err
				}
			}
		}
		if _, err := dec.Token(); err != nil {
			return nil, fmt.Errorf("unparseable resource list: %w", err)
		}
		return pairs, nil
	default:
		return nil, fmt.Errorf("unparseable resource list: unexpected %v", tok)
	}
}

// readEntries reads the entries of an array whose '[' was consumed, through
// its ']'.
func readEntries(dec *json.Decoder) ([]indexPair, error) {
	var pairs []indexPair
	for dec.More() {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("unparseable resource list: %w", err)
		}
		raw = bytes.TrimLeft(raw, " \t\r\n")
		if len(raw) == 0 || raw[0] != '{' {
			continue
		}
		var entry listEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			continue
		}
		id := jsonString(entry.Value.ID)
		if id == "" {
			id = jsonString(entry.ID)
		}
		if id == "" {
			continue
		}
		var modifiedIndex float64
		if len(entry.OrigModifiedIndex) == 0 || json.Unmarshal(entry.OrigModifiedIndex, &modifiedIndex) != nil {
			modifiedIndex = 0
			_ = json.Unmarshal(entry.ModifiedIndex, &modifiedIndex)
		}
		pairs = append(pairs, indexPair{id: id, modifiedIndex: int64(modifiedIndex)})
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("unparseable resource list: %w", err)
	}
	return pairs, nil
}

// jsonString is the string a raw JSON value holds, or "" for anything else.
func jsonString(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// skipValue reads past the next value without keeping it.
func skipValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("unparseable resource list: %w", err)
	}
	if d, ok := tok.(json.Delim); ok {
		return skipRest(dec, d)
	}
	return nil
}

// skipRest reads past the rest of an array or object whose opening delimiter
// was consumed.
func skipRest(dec *json.Decoder, open json.Delim) error {
	if open != '[' && open != '{' {
		return nil
	}
	for depth := 1; depth > 0; {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("unparseable resource list: %w", err)
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '[', '{':
				depth++
			case ']', '}':
				depth--
			}
		}
	}
	return nil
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
	nodes, _ := p.listNodes(ctx, instanceID, false)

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

	// Compare fingerprints across the enabled nodes of the instance that
	// answered. One that did not has no fingerprint to compare: counted as
	// one, a single node silent for a moment showed every other as different.
	distinct := make(map[string]bool, len(fingerprints))
	answered := 0
	for _, fp := range fingerprints {
		if fp != "" {
			distinct[fp] = true
			answered++
		}
	}
	for _, node := range nodes {
		if !node.Enabled {
			continue
		}
		fp := fingerprints[node.ID]
		p.cache.Update(instanceID, node.ID, func(status *models.NodeStatusCache) {
			if fp == "" {
				status.Plugins.State = models.PluginSyncUnknown
			} else if answered == 1 {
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
	client := nodeClient(p.guard, node)

	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ""
	}

	// The schema is hashed whole, keys sorted, so it is read whole: unlike
	// the listings, its size is its memory, and it keeps a bound of its own
	// whatever NODE_MAX_BODY_BYTES allows them.
	limit := p.cfg.Node.MaxBodyBytes
	if limit > maxSchemaBytes {
		limit = maxSchemaBytes
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(body)) > limit {
		return ""
	}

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

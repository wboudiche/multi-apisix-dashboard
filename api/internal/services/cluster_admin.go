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
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// ClusterAdmin is how the dashboard reaches the Admin APIs of the servers of a
// standard cluster: which to use and in what order, whether each answers, and
// whether it holds the cluster's configuration (clusters spec §4).
type ClusterAdmin struct {
	store NodeStore
	// transport goes through the node guard, unlike a call to an instance's
	// own Admin API: these addresses are nodes'.
	transport    *http.Transport
	checkTimeout time.Duration
	maxBodyBytes int64

	mu sync.Mutex
	// failing are the addresses that did not answer the last time, by
	// instance. They are tried last.
	failing map[string]map[string]bool
}

// NewClusterAdmin creates a ClusterAdmin reading the nodes from store.
func NewClusterAdmin(store NodeStore, cfg *config.Config) *ClusterAdmin {
	// Validated by config.Load.
	timeout, _ := time.ParseDuration(cfg.Node.PollTimeout)
	guard := NodeGuard{
		AllowLoopback: cfg.Node.AllowLoopback,
		// How long connecting to a server may take. A call that has another
		// to turn to gives up sooner.
		Timeout:      time.Duration(cfg.Node.TestTimeoutSec) * time.Second,
		BlockCGNAT:   cfg.Node.BlockCGNAT,
		BlockedCIDRs: cfg.Node.BlockedCIDRs,
	}
	return &ClusterAdmin{
		store:        store,
		transport:    guardedTransport(guard),
		checkTimeout: timeout,
		maxBodyBytes: cfg.Node.MaxBodyBytes,
		failing:      map[string]map[string]bool{},
	}
}

// hasServers says an instance may have other servers to be configured through:
// the data planes of a decoupled one have no Admin API, and the admin key is
// never sent to an address found by DNS.
func hasServers(instance *models.Instance) bool {
	return instance.ID != "" && !instance.IsControlPlaneOnly() && !instance.NodesFromDNS() && instance.NodeSource != models.NodeSourceNone
}

// sameAdminAPI says two addresses are those of one Admin API.
func sameAdminAPI(a, b string) bool {
	return NormalizeAdminAPIURL(a) == NormalizeAdminAPIURL(b)
}

// AdminAPIVerified says a cluster may be configured through a server: it was
// seen holding the cluster's configuration, at the address it has now, and
// compared with the Admin API the cluster has now. A cluster given another one
// so has all its servers verified again, whatever was being compared or
// written when it was.
func AdminAPIVerified(instance *models.Instance, node *models.Node) bool {
	return node.AdminAPIURL != "" && node.VerifiedAdminAPIURL == node.AdminAPIURL &&
		node.VerifiedAgainst != "" && node.VerifiedAgainst == NormalizeAdminAPIURL(instance.AdminAPIURL)
}

// VerifyAdminAPI marks a server's Admin API as holding the configuration of
// its cluster, or as not known to.
func VerifyAdminAPI(instance *models.Instance, node *models.Node, verified bool) {
	node.VerifiedAdminAPIURL, node.VerifiedAgainst = "", ""
	if verified {
		node.VerifiedAdminAPIURL, node.VerifiedAgainst = node.AdminAPIURL, NormalizeAdminAPIURL(instance.AdminAPIURL)
	}
}

// targets are the addresses an instance can be configured through, in the
// order they are tried (clusters spec §4.3): its own, then those of its
// enabled and verified servers, in the order these were added. Its own comes
// after them when it is a disabled server's, and one that is failing after
// those that are not.
func (a *ClusterAdmin) targets(ctx context.Context, client *http.Client, instance *models.Instance) []adminTarget {
	own := ownAdminAPI(instance, client)
	if !hasServers(instance) {
		return []adminTarget{own}
	}
	// Not read is the same as none: its own can be tried whatever happens.
	nodes, _ := listStoredNodes(ctx, a.store, instance.ID)
	targets := make([]adminTarget, 0, len(nodes)+1)
	ownIsDisabled := false
	for _, node := range slices.Backward(nodes) {
		switch {
		case sameAdminAPI(node.AdminAPIURL, instance.AdminAPIURL):
			ownIsDisabled = ownIsDisabled || !node.Enabled
		case node.Enabled && AdminAPIVerified(instance, node) && node.AdminKey != "":
			targets = append(targets, adminTarget{url: node.AdminAPIURL, key: node.AdminKey, client: a.serverClient(client.Timeout)})
		}
	}
	if ownIsDisabled {
		targets = append(targets, own)
	} else {
		targets = slices.Insert(targets, 0, own)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	failing := a.failing[instance.ID]
	slices.SortStableFunc(targets, func(x, y adminTarget) int {
		fx, fy := failing[NormalizeAdminAPIURL(x.url)], failing[NormalizeAdminAPIURL(y.url)]
		switch {
		case fx == fy:
			return 0
		case fy:
			return -1
		}
		return 1
	})
	return targets
}

// serverClient calls the Admin API of a server: through the node guard, and
// following no redirect, which would take the admin key along.
func (a *ClusterAdmin) serverClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: a.transport, CheckRedirect: noRedirect}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// setFailing records whether an address answered.
func (a *ClusterAdmin) setFailing(instanceID, adminURL string, failing bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !failing {
		delete(a.failing[instanceID], NormalizeAdminAPIURL(adminURL))
		return
	}
	if a.failing[instanceID] == nil {
		a.failing[instanceID] = map[string]bool{}
	}
	a.failing[instanceID][NormalizeAdminAPIURL(adminURL)] = true
}

// forget drops what is remembered of a deleted instance.
func (a *ClusterAdmin) forget(instanceID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.failing, instanceID)
}

// target is the Admin API of a server of a cluster as it is checked rather
// than used: the cluster's own when server is nil, or has that one.
func (a *ClusterAdmin) target(instance *models.Instance, server *models.Node) adminTarget {
	if server == nil || sameAdminAPI(server.AdminAPIURL, instance.AdminAPIURL) {
		own := ownAdminAPI(instance, &http.Client{Timeout: a.checkTimeout, CheckRedirect: noRedirect})
		if server != nil && server.AdminKey != "" {
			// The server's, which the instance is given once it is stored.
			own.key = server.AdminKey
		}
		return own
	}
	return adminTarget{url: server.AdminAPIURL, key: server.AdminKey, client: a.serverClient(a.checkTimeout)}
}

// check says whether the Admin API of a server of a cluster, or the cluster's
// own when server is nil, answers: up, down or key_refused.
func (a *ClusterAdmin) check(ctx context.Context, instance *models.Instance, server *models.Node) models.AdminAPIState {
	target := a.target(instance, server)
	resp, _, err := sendAdminCall(ctx, target, AdminCall{Path: adminProbePath}, 0)
	if ctx.Err() == nil {
		a.setFailing(instance.ID, target.url, err != nil || gatewayFailure(resp.StatusCode))
	}
	if err != nil {
		return models.AdminAPIStateDown
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return models.AdminAPIStateKeyRefused
	}
	if readAdminProbe(resp, target.url) != nil {
		return models.AdminAPIStateDown
	}
	return models.AdminAPIStateUp
}

// ConfigMatch is how the configuration a server gives compares with the
// cluster's.
type ConfigMatch int

const (
	// ConfigUnknown: one of them could not be read, or there is nothing to
	// compare.
	ConfigUnknown ConfigMatch = iota
	ConfigSame
	ConfigDifferent
)

// configLists is an Admin API's routes, services and upstreams: type -> id ->
// revision.
type configLists map[string]revMap

// syncedTypes are the resource types two gateways are compared on.
var syncedTypes = []string{"routes", "services", "upstreams"}

func (l configLists) equal(o configLists) bool {
	for _, t := range syncedTypes {
		if !l[t].equal(o[t]) {
			return false
		}
	}
	return true
}

func (l configLists) empty() bool {
	for _, t := range syncedTypes {
		if len(l[t]) > 0 {
			return false
		}
	}
	return true
}

// matchConfig compares a server's lists, read between two readings of the
// cluster's. What was being written meanwhile is left out: only what stood
// still can be told apart.
func matchConfig(before, server, after configLists) ConfigMatch {
	compared := false
	for _, t := range syncedTypes {
		for id, rev := range before[t] {
			if after[t][id] != rev {
				continue
			}
			if server[t][id] != rev {
				return ConfigDifferent
			}
			compared = true
		}
		for id := range server[t] {
			_, was := before[t][id]
			_, is := after[t][id]
			if !was && !is {
				return ConfigDifferent
			}
		}
	}
	if !compared {
		return ConfigUnknown
	}
	return ConfigSame
}

// Compare says whether a server's Admin API, asked with that server's key,
// gives the cluster's configuration: the same ids at the same revisions, which
// only gateways on one etcd do. It only reads.
func (a *ClusterAdmin) Compare(ctx context.Context, instance *models.Instance, server *models.Node) ConfigMatch {
	match := a.compareOnce(ctx, instance, server, nil)
	if match == ConfigDifferent {
		// Read again before it is said, as a refusal hangs on it.
		match = a.compareOnce(ctx, instance, server, nil)
	}
	return match
}

// compareOnce is Compare without the second reading. own is the cluster's
// lists when the caller has just read them.
func (a *ClusterAdmin) compareOnce(ctx context.Context, instance *models.Instance, node *models.Node, own configLists) ConfigMatch {
	var err error
	if own == nil {
		if own, err = a.readLists(ctx, instance, nil); err != nil {
			return ConfigUnknown
		}
	}
	server, err := a.readLists(ctx, instance, node)
	if err != nil {
		return ConfigUnknown
	}
	if own.equal(server) {
		if own.empty() {
			return ConfigUnknown
		}
		return ConfigSame
	}
	after, err := a.readLists(ctx, instance, nil)
	if err != nil {
		return ConfigUnknown
	}
	return matchConfig(own, server, after)
}

// readLists reads the routes, services and upstreams a server of a cluster
// gives, or the cluster's own Admin API when server is nil.
func (a *ClusterAdmin) readLists(ctx context.Context, instance *models.Instance, server *models.Node) (configLists, error) {
	lists := make(configLists, len(syncedTypes))
	for _, resourceType := range syncedTypes {
		resp, _, err := sendAdminCall(ctx, a.target(instance, server), AdminCall{Path: "/" + resourceType}, 0)
		if err != nil {
			return nil, err
		}
		list, err := readRevMap(resp, a.maxBodyBytes)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		lists[resourceType] = list
	}
	return lists, nil
}

// ErrAdminAPIInUse: an Admin API is one instance's, or one server's.
var ErrAdminAPIInUse = errors.New("this Admin API is already used")

// AdminAPIInUseError names the instance an Admin API already belongs to.
type AdminAPIInUseError struct{ InstanceName string }

func (e *AdminAPIInUseError) Error() string {
	return fmt.Sprintf("%v by %s", ErrAdminAPIInUse, e.InstanceName)
}
func (e *AdminAPIInUseError) Unwrap() error { return ErrAdminAPIInUse }

// serverHolding is the instance one of whose servers has this Admin API, nil
// if none does. skip leaves servers out.
func serverHolding(instances []*models.Instance, nodes []*models.Node, adminURL string, skip func(*models.Node) bool) *models.Instance {
	for _, node := range nodes {
		if node.AdminAPIURL == "" || skip(node) || !sameAdminAPI(node.AdminAPIURL, adminURL) {
			continue
		}
		if holder := FindInstanceByID(instances, node.InstanceID); holder != nil {
			return holder
		}
	}
	return nil
}

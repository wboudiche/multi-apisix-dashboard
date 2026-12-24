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
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// Nodes found by DNS (clusters spec §5): the addresses of one name, that of a
// Kubernetes headless Service, are the nodes of an instance. Nothing of them is
// stored.

// dnsTimeout bounds the reading of a name.
const dnsTimeout = 5 * time.Second

// ErrNodesFromDNS refuses a node entered by hand on an instance whose nodes are
// found by DNS.
var ErrNodesFromDNS = errors.New("the nodes of this instance are found by DNS: they cannot be edited")

// NodeList is an instance's nodes.
type NodeList struct {
	Nodes []*models.Node
	// Problem is why DNS gave no node, empty when it did or was not asked.
	Problem models.ClusterReason
	// Detail is the problem in the resolver's words, which name the server
	// asked: for the super admin alone.
	Detail string
	// LeftOut is how many more addresses the name has than an instance may
	// have nodes. They are not supervised.
	LeftOut int
}

// Summarize is SummarizeCluster, and critical when DNS gave no node.
func (l NodeList) Summarize(statusCache *cache.NodeStatusCache, instanceID string) models.ClusterSummary {
	summary := SummarizeCluster(l.Nodes, statusCache, instanceID)
	summary.NodesLeftOut = l.LeftOut
	if l.Problem != "" {
		summary.ClusterHealth, summary.ClusterReason = models.ClusterHealthCritical, l.Problem
	}
	return summary
}

// IsCluster says whether an instance with these nodes has a cluster line.
func (l NodeList) IsCluster(instance *models.Instance) bool {
	return len(l.Nodes) > 0 || instance.IsControlPlaneOnly() || instance.NodesFromDNS()
}

// hostName is a DNS name, as a Service's or a server's. Underscores are not
// legal in one and are met all the same.
var hostName = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*\.?$`)

// SplitNodeDNS reads the name and the port of node_dns. An error is the
// caller's mistake.
func SplitNodeDNS(nodeDNS string) (host, port string, err error) {
	host, port, err = net.SplitHostPort(nodeDNS)
	if err != nil {
		return "", "", errors.New("node_dns must be a name and a port, as in apisix-dp.apisix.svc.cluster.local:9090")
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return "", "", errors.New("node_dns must end with a port, from 1 to 65535")
	}
	host = strings.ToLower(host)
	if _, err := netip.ParseAddr(host); err == nil {
		return "", "", errors.New("node_dns must be a name, not an address: enter that node by hand")
	}
	if len(host) > 253 || !hostName.MatchString(host) {
		return "", "", errors.New("node_dns is not a valid name")
	}
	return host, port, nil
}

// dnsSource is what an instance's nodes are found from.
type dnsSource struct {
	dns, scheme string
	gatewayPort int
}

func dnsSourceOf(instance *models.Instance) dnsSource {
	return dnsSource{instance.NodeDNS, instance.NodeDNSScheme, instance.NodeDNSGatewayPort}
}

// DNSNodes finds nodes by DNS, and keeps what it last found for the readers:
// the poller asks again at each cycle.
type DNSNodes struct {
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	secret []byte
	max    int
	// staleAfter is how long what was found is good for, when nothing asks
	// again: like a node's state.
	staleAfter time.Duration

	mu    sync.Mutex
	found map[string]dnsFound
}

type dnsFound struct {
	source dnsSource
	at     time.Time
	list   NodeList
}

// NewDNSNodes creates a DNSNodes asking the system's DNS.
func NewDNSNodes(cfg *config.Config) *DNSNodes {
	interval, err := time.ParseDuration(cfg.Node.PollInterval)
	if err != nil || interval <= 0 {
		interval = 30 * time.Second
	}
	return &DNSNodes{
		lookup:     lookupAddresses,
		secret:     []byte(cfg.JWT.Secret),
		max:        cfg.Node.MaxPerInstance,
		staleAfter: 3 * interval,
		found:      map[string]dnsFound{},
	}
}

// WithLookup replaces how the addresses of a name are read: the seam of tests.
func (d *DNSNodes) WithLookup(lookup func(ctx context.Context, host string) ([]netip.Addr, error)) *DNSNodes {
	d.lookup = lookup
	return d
}

// Nodes is what was last found of an instance's nodes, asked for now when
// nothing was, or not lately, or from another name.
func (d *DNSNodes) Nodes(ctx context.Context, instance *models.Instance) NodeList {
	d.mu.Lock()
	found, ok := d.found[instance.ID]
	d.mu.Unlock()
	if ok && found.source == dnsSourceOf(instance) && time.Since(found.at) < d.staleAfter {
		return found.list.copy()
	}
	return d.Refresh(ctx, instance)
}

// Refresh asks for an instance's nodes.
func (d *DNSNodes) Refresh(ctx context.Context, instance *models.Instance) NodeList {
	list := d.Resolve(ctx, instance)
	// A question the caller gave up on says nothing of the name.
	if ctx.Err() == nil {
		d.mu.Lock()
		d.found[instance.ID] = dnsFound{dnsSourceOf(instance), time.Now(), list}
		d.mu.Unlock()
	}
	return list.copy()
}

// copy is the list with nodes of its own, for its reader to change.
func (l NodeList) copy() NodeList {
	nodes := make([]*models.Node, len(l.Nodes))
	for i, node := range l.Nodes {
		n := *node
		nodes[i] = &n
	}
	l.Nodes = nodes
	return l
}

// forget drops what was found of a deleted instance's nodes.
func (d *DNSNodes) forget(instanceID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.found, instanceID)
}

// Resolve asks for an instance's nodes, and keeps no trace of it.
func (d *DNSNodes) Resolve(ctx context.Context, instance *models.Instance) NodeList {
	host, port, err := SplitNodeDNS(instance.NodeDNS)
	if err != nil {
		return NodeList{Problem: models.ClusterReasonDNSFailed, Detail: err.Error()}
	}
	lookupCtx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	addresses, err := d.lookup(lookupCtx, host)
	switch {
	case errors.Is(err, errNameEmpty) || (err == nil && len(addresses) == 0):
		return NodeList{Problem: models.ClusterReasonDNSEmpty}
	case err != nil:
		return NodeList{Problem: models.ClusterReasonDNSFailed, Detail: err.Error()}
	}

	for i := range addresses {
		addresses[i] = addresses[i].Unmap()
	}
	slices.SortFunc(addresses, netip.Addr.Compare)
	addresses = slices.Compact(addresses)
	var list NodeList
	if d.max > 0 && len(addresses) > d.max {
		list.LeftOut = len(addresses) - d.max
		addresses = addresses[:d.max]
	}

	names := d.names(instance.ID, addresses)
	for i, address := range addresses {
		node := &models.Node{
			ID:            names[i],
			InstanceID:    instance.ID,
			Name:          names[i],
			ControlAPIURL: fmt.Sprintf("%s://%s", dnsScheme(instance), net.JoinHostPort(address.String(), port)),
			Enabled:       true,
		}
		if dnsScheme(instance) == models.NodeDNSSchemeHTTPS {
			node.TLSName = strings.TrimSuffix(host, ".")
		}
		if instance.NodeDNSGatewayPort != 0 {
			node.GatewayURL = "http://" + net.JoinHostPort(address.String(), strconv.Itoa(instance.NodeDNSGatewayPort))
		}
		list.Nodes = append(list.Nodes, node)
	}
	// By the name everyone sees: the order of the addresses is theirs to keep.
	slices.SortFunc(list.Nodes, func(a, b *models.Node) int { return strings.Compare(a.Name, b.Name) })
	return list
}

func dnsScheme(instance *models.Instance) string {
	if instance.NodeDNSScheme == "" {
		return models.NodeDNSSchemeHTTP
	}
	return instance.NodeDNSScheme
}

// names gives each address the name of its node, which is also its id: the
// same as long as the address is, and which does not give it away (clusters
// spec §5.4). Made from the secret of the tokens, so that a node keeps its
// name when the backend restarts.
func (d *DNSNodes) names(instanceID string, addresses []netip.Addr) []string {
	digests := make([]string, len(addresses))
	for i, address := range addresses {
		mac := hmac.New(sha256.New, d.secret)
		mac.Write([]byte("node\x00" + instanceID + "\x00" + address.String()))
		digests[i] = hex.EncodeToString(mac.Sum(nil))
	}
	names := make([]string, len(digests))
	for i, digest := range digests {
		length := 6
		for length < len(digest) && slices.ContainsFunc(digests, func(other string) bool {
			return other != digest && other[:length] == digest[:length]
		}) {
			length++
		}
		names[i] = "node-" + digest[:length]
	}
	return names
}

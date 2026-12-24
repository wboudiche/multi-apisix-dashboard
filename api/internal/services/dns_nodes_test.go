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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// fakeDNS is the addresses of any name, or why there are none.
type fakeDNS struct {
	addresses []string
	err       error
	asked     int
}

func (f *fakeDNS) lookup(ctx context.Context, _ string) ([]netip.Addr, error) {
	f.asked++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, a := range f.addresses {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, f.err
}

func newTestDNS(dns *fakeDNS) *DNSNodes {
	return NewDNSNodes(&config.Config{
		JWT:  config.JWTConfig{Secret: "a secret"},
		Node: config.NodeConfig{MaxPerInstance: 50, PollInterval: "30s"},
	}).WithLookup(dns.lookup)
}

func dnsInstance() *models.Instance {
	return &models.Instance{ID: "i", NodeSource: models.NodeSourceDNS, NodeDNS: "dp.test:9090"}
}

// nodesByURL is the nodes of a list, by their Control API.
func nodesByURL(list NodeList) map[string]*models.Node {
	out := map[string]*models.Node{}
	for _, n := range list.Nodes {
		out[n.ControlAPIURL] = n
	}
	return out
}

func TestSplitNodeDNS(t *testing.T) {
	for _, good := range []string{"apisix-dp.apisix.svc.cluster.local:9090", "dp:1", "DP.Test:65535", "dp.test.:9090", "my_dp:9090"} {
		if _, _, err := SplitNodeDNS(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	for _, bad := range []string{"", "dp", "dp:", ":9090", "dp:0", "dp:65536", "dp:http", "http://dp:9090", "dp:9090/v1",
		"10.0.0.1:9090", "[::1]:9090", "a b:9090", "dp..test:9090", "-dp:9090", "u@dp:9090", strings.Repeat("a", 254) + ":1"} {
		if host, port, err := SplitNodeDNS(bad); err == nil {
			t.Errorf("%q is read as %s and %s", bad, host, port)
		}
	}
}

func TestDNSNodes_Resolve(t *testing.T) {
	dns := &fakeDNS{addresses: []string{"10.0.0.2", "10.0.0.1", "::ffff:10.0.0.2", "fd00::1"}}
	instance := dnsInstance()
	instance.NodeDNSGatewayPort = 9080
	list := newTestDNS(dns).Resolve(context.Background(), instance)

	nodes := nodesByURL(list)
	if len(list.Nodes) != 3 || list.Problem != "" || list.LeftOut != 0 {
		t.Fatalf("got %+v", list)
	}
	for control, gateway := range map[string]string{
		"http://10.0.0.1:9090":  "http://10.0.0.1:9080",
		"http://10.0.0.2:9090":  "http://10.0.0.2:9080",
		"http://[fd00::1]:9090": "http://[fd00::1]:9080",
	} {
		n := nodes[control]
		if n == nil || n.GatewayURL != gateway || !n.Enabled || n.InstanceID != "i" || n.TLSName != "" || n.AdminAPIURL != "" {
			t.Errorf("%s: %+v", control, n)
		}
	}

	instance.NodeDNSScheme, instance.NodeDNSGatewayPort = models.NodeDNSSchemeHTTPS, 0
	n := nodesByURL(newTestDNS(dns).Resolve(context.Background(), instance))["https://10.0.0.1:9090"]
	if n == nil || n.GatewayURL != "" || n.TLSName != "dp.test" {
		t.Errorf("https, no traffic port: %+v", n)
	}
}

// TestDNSNodes_LeavesSomeOut — clusters spec §5.2.
func TestDNSNodes_LeavesSomeOut(t *testing.T) {
	dns := &fakeDNS{}
	for i := 60; i > 0; i-- {
		dns.addresses = append(dns.addresses, fmt.Sprintf("10.0.0.%d", i))
	}
	list := newTestDNS(dns).Resolve(context.Background(), dnsInstance())
	if len(list.Nodes) != 50 || list.LeftOut != 10 {
		t.Fatalf("%d nodes, %d left out", len(list.Nodes), list.LeftOut)
	}
	// The same ones whatever the order DNS gives: nodes must not come and go.
	nodes := nodesByURL(list)
	if nodes["http://10.0.0.50:9090"] == nil || nodes["http://10.0.0.51:9090"] != nil {
		t.Error("the first addresses are not the ones supervised")
	}
	if s := list.Summarize(cache.NewNodeStatusCache(), "i"); s.NodesLeftOut != 10 {
		t.Errorf("the summary says %d", s.NodesLeftOut)
	}
}

// TestDNSNodes_Problems — clusters spec §5.3.
func TestDNSNodes_Problems(t *testing.T) {
	for _, tt := range []struct {
		name string
		dns  fakeDNS
		want models.ClusterReason
	}{
		{"no such name", fakeDNS{err: errors.New("no such host")}, models.ClusterReasonDNSFailed},
		{"no address", fakeDNS{err: errNameEmpty}, models.ClusterReasonDNSEmpty},
		{"no address either", fakeDNS{}, models.ClusterReasonDNSEmpty},
	} {
		list := newTestDNS(&tt.dns).Resolve(context.Background(), dnsInstance())
		summary := list.Summarize(cache.NewNodeStatusCache(), "i")
		if list.Problem != tt.want || len(list.Nodes) != 0 ||
			summary.ClusterHealth != models.ClusterHealthCritical || summary.ClusterReason != tt.want {
			t.Errorf("%s: %+v, %+v", tt.name, list, summary)
		}
		if !list.IsCluster(&models.Instance{Type: models.InstanceTypeStandard, NodeSource: models.NodeSourceDNS}) {
			t.Errorf("%s: a standard cluster with no node must show it", tt.name)
		}
	}
}

// TestDNSNodes_Nodes: what was found serves until the next poll cycles should
// have asked again, and is never served past a change.
func TestDNSNodes_Nodes(t *testing.T) {
	ctx := context.Background()
	dns := &fakeDNS{addresses: []string{"10.0.0.1"}}
	d, instance := newTestDNS(dns), dnsInstance()

	for range 2 { // what it is first read as, and what it is read as again
		d.Nodes(ctx, instance).Nodes[0].Name = "changed by its reader"
	}
	if list := d.Nodes(ctx, instance); dns.asked != 1 || strings.Contains(list.Nodes[0].Name, "changed") {
		t.Errorf("asked %d times, got %+v", dns.asked, list.Nodes[0])
	}

	// The poller asks again at each cycle. The old list is not used again.
	dns.addresses, dns.err = nil, errors.New("timeout")
	d.Refresh(ctx, instance)
	if list := d.Nodes(ctx, instance); len(list.Nodes) != 0 || list.Problem != models.ClusterReasonDNSFailed || dns.asked != 2 {
		t.Errorf("asked %d times, got %+v", dns.asked, list)
	}

	// Asked by a caller who leaves: the answer is not kept.
	gone, leave := context.WithCancel(ctx)
	leave()
	dns.addresses, dns.err = []string{"10.0.0.1", "10.0.0.2"}, nil
	d.Refresh(ctx, instance)
	d.Refresh(gone, instance)
	if list := d.Nodes(ctx, instance); len(list.Nodes) != 2 {
		t.Errorf("got %+v", list)
	}

	asked := dns.asked
	instance.NodeDNSGatewayPort = 9080
	if list := d.Nodes(ctx, instance); dns.asked != asked+1 || list.Nodes[0].GatewayURL == "" {
		t.Error("another traffic port is not read at once")
	}
	d.staleAfter = time.Nanosecond
	d.Nodes(ctx, instance)
	if dns.asked != asked+2 {
		t.Error("what was found long ago is served")
	}
	d.forget("i")
	if len(d.found) != 0 {
		t.Error("a deleted instance leaves its nodes")
	}
}

// TestDNSNodes_Names — clusters spec §5.4.
func TestDNSNodes_Names(t *testing.T) {
	ctx := context.Background()
	dns := &fakeDNS{addresses: []string{"10.0.0.1", "10.0.0.2"}}
	d := newTestDNS(dns)
	before := nodesByURL(d.Resolve(ctx, dnsInstance()))
	dns.addresses = []string{"10.0.0.3", "10.0.0.2"}
	after := nodesByURL(d.Resolve(ctx, dnsInstance()))

	one, two := before["http://10.0.0.1:9090"], before["http://10.0.0.2:9090"]
	if !regexp.MustCompile(`^node-[0-9a-f]{6}$`).MatchString(one.Name) || one.ID != one.Name || one.Name == two.Name {
		t.Errorf("named %s (%s) and %s", one.Name, one.ID, two.Name)
	}
	if again := after["http://10.0.0.2:9090"]; again.Name != two.Name {
		t.Errorf("%s became %s", two.Name, again.Name)
	}

	// Neither another instance's nor another dashboard's: a list of addresses
	// does not give them away.
	other := dnsInstance()
	other.ID = "j"
	if n := nodesByURL(d.Resolve(ctx, other))["http://10.0.0.2:9090"]; n.Name == two.Name {
		t.Error("the same name on another instance")
	}
	d.secret = []byte("another")
	if n := nodesByURL(d.Resolve(ctx, dnsInstance()))["http://10.0.0.2:9090"]; n.Name == two.Name {
		t.Error("the same name with another secret")
	}

	// 10 000 addresses do share six digits: no two may share a name.
	var many []netip.Addr
	for i := range 10000 {
		many = append(many, netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}))
	}
	seen, longer := map[string]bool{}, 0
	for _, name := range d.names("i", many) {
		if seen[name] {
			t.Fatalf("%s twice", name)
		}
		seen[name] = true
		if len(name) > len("node-")+6 {
			longer++
		}
	}
	if longer == 0 {
		t.Error("no two names collided: nothing was tested")
	}
}

// TestNodeService_FromDNS: every reader of an instance's nodes reads those DNS
// gives, and nothing edits them.
func TestNodeService_FromDNS(t *testing.T) {
	ctx := context.Background()
	store := newMemStore()
	store.PutJSON(ctx, models.KeyPrefixInstances+"i", dnsInstance())
	// One entered by hand that was not deleted is not one of its nodes.
	store.PutJSON(ctx, nodeKey("i", "old"), models.Node{ID: "old", InstanceID: "i", Name: "old", Enabled: true})
	s := NewNodeServiceWithStore(store, &config.Config{Node: config.NodeConfig{MaxPerInstance: 50}})
	dns := &fakeDNS{addresses: []string{"10.0.0.1"}}
	s.DNS().WithLookup(dns.lookup)

	nodes, err := s.ListNodes(ctx, "i")
	if err != nil || len(nodes) != 1 || nodes[0].ControlAPIURL != "http://10.0.0.1:9090" {
		t.Fatalf("got %v, %v", nodes, err)
	}
	if n, err := s.GetNode(ctx, "i", nodes[0].ID); err != nil || n.ControlAPIURL != nodes[0].ControlAPIURL {
		t.Errorf("got %+v, %v", n, err)
	}
	for _, id := range []string{"old", "node-000000"} {
		if _, err := s.GetNode(ctx, "i", id); !errors.Is(err, ErrNodeNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if err := s.CreateNode(ctx, "i", nodeCreateInput("n", "http://10.0.0.9:9090")); !errors.Is(err, ErrNodesFromDNS) {
		t.Errorf("a node was added: %v", err)
	}

	// Gone from DNS, gone from the dashboard: a route test naming it is a 404.
	dns.addresses = []string{"10.0.0.2"}
	s.DNS().Refresh(ctx, dnsInstance())
	if _, err := s.GetNode(ctx, "i", nodes[0].ID); !errors.Is(err, ErrNodeNotFound) {
		t.Errorf("got %v", err)
	}
	for key := range store.data {
		if strings.HasPrefix(key, models.KeyPrefixNodes+"i/node-") {
			t.Errorf("%s was stored", key)
		}
	}
}

// localDP is the Control API of a node, on 127.0.0.1, and the paths it was sent
// a key on.
func localDP(t *testing.T) (port string, keys *[]string) {
	t.Helper()
	keys = &[]string{}
	dp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name := range r.Header {
			if strings.EqualFold(name, "X-API-KEY") || strings.EqualFold(name, "Authorization") {
				*keys = append(*keys, r.URL.Path)
			}
		}
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(dp.Close)
	u, _ := url.Parse(dp.URL)
	return u.Port(), keys
}

// TestNodePoller_FromDNS — clusters spec §5.2: nodes come and go by themselves,
// what left is forgotten, and no address found by DNS is sent a key.
func TestNodePoller_FromDNS(t *testing.T) {
	for _, typ := range []string{models.InstanceTypeStandard, models.InstanceTypeDecoupled} {
		t.Run(typ, func(t *testing.T) {
			ctx := context.Background()
			env := newPollTestEnv(t, 2)
			defer env.cp.Close()
			port, keys := localDP(t)
			dns := &fakeDNS{addresses: []string{"127.0.0.1", "127.0.0.2"}}
			d := newTestDNS(dns)
			env.poller.WithDNS(d)
			env.poller.admin = newTestClusterAdmin(env.store, true)
			instance := &models.Instance{
				ID: "inst-1", AdminAPIURL: env.cp.URL, AdminKey: "cp-key", Type: typ,
				NodeSource: models.NodeSourceDNS, NodeDNS: "dp.test:" + port,
			}
			env.store.PutJSON(ctx, models.KeyPrefixInstances+"inst-1", instance)

			env.poller.runPollCycle(ctx, "inst-1")
			env.poller.runSyncCycle(ctx, "inst-1")
			env.poller.runSchemaCycle(ctx, "inst-1")
			nodes := nodesByURL(d.Nodes(ctx, instance))
			gone, stays := nodes["http://127.0.0.1:"+port], nodes["http://127.0.0.2:"+port]
			if len(env.poller.cache.GetAllForInstance("inst-1")) != 2 {
				t.Fatal("two nodes are not supervised")
			}
			// The server listens on 127.0.0.1 alone.
			if s, _ := env.poller.cache.Get("inst-1", gone.ID); !s.ControlAPI.Reachable || s.Config.State == "" {
				t.Errorf("got %+v", s)
			}

			env.poller.driftCounts.Store("inst-1/"+gone.ID+"/routes", map[string]int{"r1": 1})
			dns.addresses = []string{"127.0.0.2", "127.0.0.3"}
			env.poller.runPollCycle(ctx, "inst-1")
			if _, ok := env.poller.cache.Get("inst-1", gone.ID); ok {
				t.Error("a node gone from DNS leaves its state")
			}
			if _, ok := env.poller.driftCounts.Load("inst-1/" + gone.ID + "/routes"); ok {
				t.Error("a node gone from DNS leaves a drift counter")
			}
			if _, ok := env.poller.cache.Get("inst-1", stays.ID); !ok || len(env.poller.cache.GetAllForInstance("inst-1")) != 2 {
				t.Error("the others are not as DNS says")
			}

			// What writes are sent to: the instance's own Admin API alone.
			dns.addresses = []string{"127.0.0.1"}
			env.poller.runPollCycle(ctx, "inst-1")
			env.store.PutJSON(ctx, nodeKey("inst-1", "old"), models.Node{
				ID: "old", InstanceID: "inst-1", Enabled: true,
				AdminAPIURL: "http://10.0.0.9:9180", VerifiedAdminAPIURL: "http://10.0.0.9:9180",
			})
			if targets := newTestClusterAdmin(env.store, true).targets(ctx, &http.Client{}, instance); len(targets) != 1 {
				t.Errorf("%d Admin APIs", len(targets))
			}
			if len(*keys) > 0 {
				t.Errorf("a key was sent to %v", *keys)
			}

			env.poller.forgetInstance("inst-1")
			if len(d.found) != 0 {
				t.Error("a deleted instance leaves its nodes")
			}
		})
	}
}

// TestNodePoller_FromDNS_LookupFails: a lookup that fails says nothing of the
// nodes, so the poller forgets none of them, their confirmed drift included.
// A name that answers with no address does have no node.
func TestNodePoller_FromDNS_LookupFails(t *testing.T) {
	ctx := context.Background()
	env := newPollTestEnv(t, 2)
	defer env.cp.Close()
	// A node that answers, without the CP's route r1: it drifts.
	dp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") && r.URL.Path != "/v1/healthcheck" && r.URL.Path != "/v1/schema" {
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer dp.Close()
	u, _ := url.Parse(dp.URL)
	dns := &fakeDNS{addresses: []string{"127.0.0.1"}}
	env.poller.WithDNS(newTestDNS(dns))
	env.store.PutJSON(ctx, models.KeyPrefixInstances+"inst-1", &models.Instance{
		ID: "inst-1", AdminAPIURL: env.cp.URL, AdminKey: "cp-key", Type: models.InstanceTypeDecoupled,
		NodeSource: models.NodeSourceDNS, NodeDNS: "dp.test:" + u.Port(),
	})
	drifts := func(when string) {
		t.Helper()
		all := env.poller.cache.GetAllForInstance("inst-1")
		if len(all) != 1 {
			t.Fatalf("%s: %d nodes remembered", when, len(all))
		}
		for _, status := range all {
			if status.Config.RoutesState != models.ConfigSyncDrift {
				t.Fatalf("%s: routes %s, want drift", when, status.Config.RoutesState)
			}
		}
	}

	env.poller.runPollCycle(ctx, "inst-1")
	for range 3 {
		env.poller.runSyncCycle(ctx, "inst-1")
	}
	drifts("before the failure")

	dns.addresses, dns.err = nil, errors.New("i/o timeout")
	env.poller.runPollCycle(ctx, "inst-1")
	env.poller.runSyncCycle(ctx, "inst-1")
	drifts("while the lookup fails")

	dns.addresses, dns.err = []string{"127.0.0.1"}, nil
	env.poller.runPollCycle(ctx, "inst-1")
	env.poller.runSyncCycle(ctx, "inst-1")
	drifts("once it answers again")

	// No address: the Service has no pod, and the poller no node.
	dns.addresses, dns.err = nil, errNameEmpty
	env.poller.runPollCycle(ctx, "inst-1")
	if all := env.poller.cache.GetAllForInstance("inst-1"); len(all) != 0 {
		t.Errorf("a name with no address leaves %d nodes", len(all))
	}
}

// TestNodePoller_FromDNS_Guarded: an address no node may have is not called
// for being given by DNS.
func TestNodePoller_FromDNS_Guarded(t *testing.T) {
	ctx := context.Background()
	env := newPollTestEnv(t, 2)
	defer env.cp.Close()
	called := false
	dp := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer dp.Close()
	u, _ := url.Parse(dp.URL)
	env.poller.guard.AllowLoopback = false
	d := newTestDNS(&fakeDNS{addresses: []string{"127.0.0.1"}})
	env.poller.WithDNS(d)
	gateway, _ := strconv.Atoi(u.Port())
	instance := &models.Instance{ID: "inst-1", NodeSource: models.NodeSourceDNS, NodeDNS: "dp.test:" + u.Port(), NodeDNSGatewayPort: gateway}
	env.store.PutJSON(ctx, models.KeyPrefixInstances+"inst-1", instance)

	env.poller.runPollCycle(ctx, "inst-1")
	for _, n := range d.Nodes(ctx, instance).Nodes {
		if s, ok := env.poller.cache.Get("inst-1", n.ID); !ok || s.State != models.NodeStateUnreachable || called {
			t.Errorf("called %v, got %+v", called, s)
		}
	}
}

// TestNodeClient_TLSName: the certificate of a node found by DNS is verified,
// with the name it was found from.
func TestNodeClient_TLSName(t *testing.T) {
	asked := ""
	dp := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.TLS.ServerName
	}))
	dp.StartTLS()
	defer dp.Close()
	guard := NodeGuard{AllowLoopback: true, Timeout: 3 * time.Second}

	for name, want := range map[string]bool{"example.com": true, "other.test": false} {
		client := nodeClient(guard, &models.Node{TLSName: name})
		transport := client.Transport.(*http.Transport)
		transport.TLSClientConfig.RootCAs = dp.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
		resp, err := client.Get(dp.URL)
		if (err == nil) != want {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil {
			resp.Body.Close()
			if asked != name {
				t.Errorf("asked for %q", asked)
			}
		}
	}
	// No one vouches for the certificate.
	if _, err := nodeClient(guard, &models.Node{TLSName: "example.com"}).Get(dp.URL); err == nil {
		t.Error("an unknown authority is trusted")
	}
}

// TestDNSNodes_NoAddressForReaders — acceptance 13: what every role reads.
func TestDNSNodes_NoAddressForReaders(t *testing.T) {
	dns := &fakeDNS{addresses: []string{"10.0.0.1"}}
	instance := dnsInstance()
	instance.NodeDNSGatewayPort = 9080
	list := newTestDNS(dns).Resolve(context.Background(), instance)
	status := cache.NewNodeStatusCache()
	status.Update("i", list.Nodes[0].ID, func(s *models.NodeStatusCache) { s.LastError = "dial tcp 10.0.0.1:9090: refused" })
	for _, seen := range []any{
		list.Summarize(status, "i"), BuildClusterNodes(list.Nodes, status, "i"), BuildInstanceNodeHealths(list.Nodes, status, "i"),
	} {
		if data, _ := json.Marshal(seen); strings.Contains(string(data), "10.0") || strings.Contains(string(data), "dp.test") {
			t.Errorf("got %s", data)
		}
	}
}

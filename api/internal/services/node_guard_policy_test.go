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
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// TestIsBlockedNodeIP — spec v3.0 §5.4.5: the node policy refuses cloud
// metadata and the special addresses in every form, including an IPv4
// address carried inside an IPv6 one (#308), and allows where data planes
// live (RFC 1918, fc00::/7).
func TestIsBlockedNodeIP(t *testing.T) {
	extra := []*net.IPNet{mustTestCIDR(t, "10.9.0.0/16")}
	cases := []struct {
		addr          string
		allowLoopback bool
		blocked       bool
		why           string
	}{
		{"169.254.169.254", false, true, "cloud metadata"},
		{"fe80::1", false, true, "IPv6 link-local"},
		{"fd00:ec2::254", false, true, "AWS metadata over IPv6"},
		{"0.0.0.0", false, true, "unspecified"},
		{"0.1.2.3", false, true, "0.0.0.0/8 reaches this host"},
		{"::", false, true, "IPv6 unspecified"},
		{"224.0.0.1", false, true, "IPv4 multicast"},
		{"ff02::1", false, true, "IPv6 multicast"},
		{"255.255.255.255", false, true, "broadcast"},
		{"100.64.0.1", false, false, "CGNAT is allowed unless NODE_BLOCK_CGNAT"},
		{"64:ff9b::a9fe:a9fe", false, true, "metadata as NAT64"},
		{"2002:a9fe:a9fe::1", false, true, "metadata as 6to4"},
		{"::a9fe:a9fe", false, true, "metadata as IPv4-compatible"},
		{"::ffff:169.254.169.254", false, true, "metadata as IPv4-mapped"},
		{"64:ff9b:1::a9fe:a9fe", false, true, "NAT64 local-use cannot be read"},
		{"10.9.1.2", false, true, "NODE_BLOCKED_CIDRS"},
		{"64:ff9b::a09:102", false, true, "NODE_BLOCKED_CIDRS as NAT64"},
		{"127.0.0.1", false, true, "loopback without the flag"},
		{"::1", false, true, "IPv6 loopback without the flag"},
		{"::127.0.0.1", false, true, "loopback as IPv4-compatible"},
		{"127.0.0.1", true, false, "loopback with the flag"},
		{"::1", true, false, "IPv6 loopback with the flag"},
		{"10.0.0.5", false, false, "RFC 1918"},
		{"192.168.1.10", false, false, "RFC 1918"},
		{"fd12:3456::1", false, false, "fc00::/7"},
		{"64:ff9b::a00:5", false, false, "RFC 1918 as NAT64"},
		{"8.8.8.8", false, false, "public"},
	}
	for _, tc := range cases {
		ip := net.ParseIP(tc.addr)
		if ip == nil {
			t.Fatalf("bad test address %q", tc.addr)
		}
		if got := (NodeGuard{AllowLoopback: tc.allowLoopback, BlockedCIDRs: extra}).isBlocked(ip); got != tc.blocked {
			t.Errorf("%s (loopback=%v): blocked=%v, want %v (%s)", tc.addr, tc.allowLoopback, got, tc.blocked, tc.why)
		}
	}
	if !(NodeGuard{AllowLoopback: true}).isBlocked(net.IP{1, 2, 3}) {
		t.Error("an address that is neither 4 nor 16 bytes long must be refused")
	}
}

func mustTestCIDR(t *testing.T, s string) *net.IPNet {
	t.Helper()
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestNodeGuardValidateURL — spec v3.0 §5.4.2: a stored address takes no
// query, no fragment and no credentials; a path prefix is fine.
func TestNodeGuardValidateURL(t *testing.T) {
	g := NodeGuard{BlockedCIDRs: []*net.IPNet{mustTestCIDR(t, "10.9.0.0/16")}}
	for _, raw := range []string{
		"http://dp1:9090?x=1",
		"http://dp1:9090?",
		"http://dp1:9090#frag",
		"http://user:pass@dp1:9090",
		"http://[fe80::1]:9090",
		"http://[64:ff9b::a9fe:a9fe]:9090",
		"http://10.9.0.4:9090",
	} {
		if err := g.ValidateURL(raw); err == nil {
			t.Errorf("%s must be refused", raw)
		}
	}
	for _, raw := range []string{"http://dp1:9090", "https://10.0.0.5:9090/prefix/", "http://dp-a.apisix.svc:9090"} {
		if err := g.ValidateURL(raw); err != nil {
			t.Errorf("%s must be accepted: %v", raw, err)
		}
	}
}

// TestNodeEndpoint — every request starts from scheme, host and path prefix
// only, so an address stored with a query cannot shift the requested path.
func TestNodeEndpoint(t *testing.T) {
	cases := map[string]string{
		"http://dp1:9090":            "http://dp1:9090/v1/routes",
		"http://dp1:9090/":           "http://dp1:9090/v1/routes",
		"http://dp1:9090/prefix/":    "http://dp1:9090/prefix/v1/routes",
		"http://dp1:9090?x=1":        "http://dp1:9090/v1/routes",
		"http://dp1:9090/p?x=1#frag": "http://dp1:9090/p/v1/routes",
		"http://user:pass@dp1:9090/": "http://dp1:9090/v1/routes",
		"https://[fd12::1]:9090":     "https://[fd12::1]:9090/v1/routes",
	}
	for raw, want := range cases {
		got, err := NodeEndpoint(raw, "/v1/routes")
		if err != nil || got != want {
			t.Errorf("NodeEndpoint(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"ftp://dp1", "dp1:9090", "http://"} {
		if _, err := NodeEndpoint(raw, "/v1/routes"); err == nil {
			t.Errorf("NodeEndpoint(%q) must fail", raw)
		}
	}
}

// TestBuildHTTPClient_RefusesNameResolvingToBlockedAddress — spec v3.0
// §5.4.5: the dialer checks the address it actually connects to, so a name
// that resolves to a refused address (DNS rebinding) is refused although the
// name itself passed the write check.
func TestBuildHTTPClient_RefusesNameResolvingToBlockedAddress(t *testing.T) {
	var hit bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	target := "http://localhost:" + port + "/v1/healthcheck"

	g := NodeGuard{AllowLoopback: false, Timeout: 2 * time.Second}
	if err := g.ValidateURL(target); err != nil {
		t.Fatalf("a name passes the write check, the dialer is what stops it: %v", err)
	}
	resp, err := BuildHTTPClient(g).Get(target)
	if err == nil {
		resp.Body.Close()
		t.Fatal("localhost resolves to loopback: the dialer must refuse it")
	}
	if !strings.Contains(err.Error(), "blocked") {
		t.Errorf("want a blocked-range error, got %v", err)
	}
	if hit {
		t.Error("the request reached the server")
	}

	// Same for a range NODE_BLOCKED_CIDRS adds, with loopback allowed.
	g = NodeGuard{AllowLoopback: true, Timeout: 2 * time.Second, BlockedCIDRs: []*net.IPNet{mustTestCIDR(t, "127.0.0.0/8"), mustTestCIDR(t, "::1/128")}}
	if resp, err := BuildHTTPClient(g).Get(target); err == nil {
		resp.Body.Close()
		t.Error("a range from NODE_BLOCKED_CIDRS must be refused at dial time")
	}
}

// TestNodeRequestsAreGETOnly — spec v3.0 §5.4.3: the Control API is
// unauthenticated and accepts writes, so nothing the backend sends to a node
// may be anything but a GET, on a fixed path. Every code path that talks to a
// node runs against one recording server.
func TestNodeRequestsAreGETOnly(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]bool{}
	methods := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods[r.Method] = true
		seen[r.URL.Path] = true
		if r.URL.RawQuery != "" {
			seen["query:"+r.URL.RawQuery] = true
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	// The stored address carries a query, as a record written before the
	// write check refused one could: it must not reach the node.
	node := &models.Node{ID: "n1", InstanceID: "i1", Enabled: true,
		ControlAPIURL: server.URL + "/?x=1", GatewayURL: server.URL + "/?y=2"}
	p := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	if _, _, err := p.probeReachability(ctx, node); err != nil {
		t.Fatalf("reachability: %v", err)
	}
	p.probeTraffic(ctx, node)
	for _, typ := range []string{"routes", "services", "upstreams"} {
		if _, err := p.fetchControlList(ctx, node, typ); err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
	}
	p.fetchSchemaFingerprint(ctx, node)
	svc := &NodeService{}
	if _, err := svc.TestNodeConnection(ctx, node, NodeGuard{AllowLoopback: true, Timeout: 3 * time.Second}); err != nil {
		t.Fatalf("connection test: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	for m := range methods {
		if m != http.MethodGet {
			t.Errorf("a %s reached the node", m)
		}
	}
	for _, want := range []string{"/v1/healthcheck", "/v1/routes", "/v1/services", "/v1/upstreams", "/v1/schema"} {
		if !seen[want] {
			t.Errorf("%s was not requested (seen %v)", want, seen)
		}
	}
	for k := range seen {
		if strings.HasPrefix(k, "query:") {
			t.Errorf("the stored query reached the node: %s", k)
		}
	}
}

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
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/netguard"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/probe"
)

// NodeGuard enforces network security policies for node connections (spec
// v3.0 §5.4). The same policy runs when an address is written and at every
// connection, in the dialer.
type NodeGuard struct {
	AllowLoopback bool
	// Timeout bounds a connection and the request made on it. A duration,
	// not whole seconds: NODE_POLL_TIMEOUT is one, and 500ms read as seconds
	// was 0, which is no bound at all.
	Timeout time.Duration
	// BlockCGNAT refuses 100.64.0.0/10 (NODE_BLOCK_CGNAT). Off by default,
	// so the zero value allows it: data planes can live there.
	BlockCGNAT bool
	// BlockedCIDRs are the ranges NODE_BLOCKED_CIDRS adds to the policy.
	BlockedCIDRs []*net.IPNet
	// ProbeSlots has each connection hold a slot of the dashboard's ceiling
	// on the connections it opens for a caller (probe.Guard), as the other
	// tests a caller waits on do (#330). For those: the poller takes none.
	ProbeSlots bool
}

// The ranges refused to a node whatever the configuration (spec v3.0 §5.4.5).
// Link-local (169.254.0.0/16, fe80::/10, where cloud metadata lives),
// multicast, the unspecified and broadcast addresses are read through the
// standard library's predicates in NodeGuard.isBlocked. RFC 1918 and
// fc00::/7 stay allowed: that is where data planes live.
var nodeBlockedNets = []*net.IPNet{
	netguard.MustCIDR("0.0.0.0/8"),         // "this network"; on Linux it reaches this host
	netguard.MustCIDR("fd00:ec2::254/128"), // AWS instance metadata over IPv6
	// RFC 8215 lets each network lay this prefix out its own way, so the
	// address inside cannot be read: the range is refused as a whole.
	netguard.NAT64LocalUse,
}

// cgnatNet is the shared address space of RFC 6598. Allowed unless
// NODE_BLOCK_CGNAT is set: it is the pod network of some Kubernetes clusters
// (EKS custom networking) and of overlays such as Tailscale, where data
// planes live; where none does, an operator refuses it.
var cgnatNet = netguard.MustCIDR("100.64.0.0/10")

// isBlocked is the node policy: what a node address may not be, read through
// the same embedded-IPv4 reading as the upstream guard (#308), so
// 169.254.169.254 written as NAT64, 6to4 or an IPv4-compatible address is
// refused like the plain one.
func (g NodeGuard) isBlocked(ip net.IP) bool {
	if len(ip) != net.IPv4len && len(ip) != net.IPv6len {
		return true
	}
	if ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4.Equal(net.IPv4bcast) {
		return true
	}
	for _, n := range nodeBlockedNets {
		if n.Contains(ip) {
			return true
		}
	}
	if g.BlockCGNAT && cgnatNet.Contains(ip) {
		return true
	}
	for _, n := range g.BlockedCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	if ip.IsLoopback() {
		return !g.AllowLoopback
	}
	// An IPv4 address inside an IPv6 one is checked as the address it is. It is
	// IPv4 by then, so this recurs exactly once.
	if v4 := netguard.EmbeddedIPv4(ip); v4 != nil {
		return g.isBlocked(v4)
	}
	return false
}

// ValidateURL checks a node address before it is stored (400 with the reason
// on failure): http or https, a host, no credentials, no query, no fragment,
// and an IP literal outside the refused ranges. A name is checked at each
// connection, by the dialer, against the address it resolved to.
func (g NodeGuard) ValidateURL(rawURL string) error {
	if strings.TrimSpace(rawURL) == "" {
		return errors.New("URL cannot be empty")
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("URL scheme must be http or https")
	}
	if parsed.User != nil {
		return errors.New("credentials in URL are not allowed")
	}
	// The backend rebuilds every path it requests on a node; a query or a
	// fragment would be dropped silently, so it is refused where it is typed.
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return errors.New("a node URL takes no query and no fragment")
	}

	host := parsed.Hostname()
	if host == "" {
		return errors.New("URL must contain a host")
	}
	if ip := net.ParseIP(host); ip != nil && g.isBlocked(ip) {
		return fmt.Errorf("IP address %s is in a blocked range", ip)
	}
	return nil
}

// ValidateNodeURL is ValidateURL for a guard that only sets the loopback
// flag.
func ValidateNodeURL(rawURL string, allowLoopback bool) error {
	return NodeGuard{AllowLoopback: allowLoopback}.ValidateURL(rawURL)
}

// NodeBaseURL is the base a request to a node is built from: scheme, host
// and path prefix of the stored address, with no trailing slash and nothing
// else - no credentials, no query, no fragment (spec v3.0 §5.4.2). Every
// request to a node starts from it, so an address stored before the write
// check refused a query still cannot shift the path that is requested.
func NodeBaseURL(rawURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("invalid node URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("node URL scheme must be http or https")
	}
	if parsed.Host == "" {
		return "", errors.New("node URL must contain a host")
	}
	base := url.URL{
		Scheme:  parsed.Scheme,
		Host:    parsed.Host,
		Path:    strings.TrimRight(parsed.Path, "/"),
		RawPath: strings.TrimRight(parsed.RawPath, "/"),
	}
	return base.String(), nil
}

// NodeEndpoint is NodeBaseURL followed by one of the fixed Control API paths.
func NodeEndpoint(rawURL, fixedPath string) (string, error) {
	base, err := NodeBaseURL(rawURL)
	if err != nil {
		return "", err
	}
	return base + fixedPath, nil
}

// BuildHTTPClient creates an HTTP client with DNS rebinding protection
func BuildHTTPClient(guard NodeGuard) *http.Client {
	return &http.Client{
		Timeout:   guard.Timeout,
		Transport: guardedTransport(guard),
		// Never follow redirects
		CheckRedirect: noRedirect,
	}
}

// nodeClient is BuildHTTPClient for the Control API of a node: its certificate
// is for the name the node was found from, if it was.
func nodeClient(guard NodeGuard, node *models.Node) *http.Client {
	client := BuildHTTPClient(guard)
	if node.TLSName != "" {
		client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{ServerName: node.TLSName}
	}
	return client
}

// guardedTransport opens connections the guard allows, and no other: the
// address is checked once resolved, at each connection.
func guardedTransport(guard NodeGuard) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   guard.Timeout,
		KeepAlive: 0, // Disable keep-alive for test connections
		Control: func(network, address string, c syscall.RawConn) error {
			// Extract IP from "host:port" address
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("invalid address format: %w", err)
			}

			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("could not parse IP from address: %s", host)
			}

			if guard.isBlocked(ip) {
				return fmt.Errorf("resolved address %s is in blocked range", ip)
			}

			return nil
		},
	}

	dial := probe.DialFunc(dialer.DialContext)
	if guard.ProbeSlots {
		// Keep-alives are off, so no idle connection holds a slot.
		dial = probe.Guard(dial)
	}
	return &http.Transport{
		DialContext:           dial,
		MaxIdleConns:          1,
		MaxIdleConnsPerHost:   1,
		IdleConnTimeout:       1 * time.Second,
		DisableKeepAlives:     true,
		DisableCompression:    false,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

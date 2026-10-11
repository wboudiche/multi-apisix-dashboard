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
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// NodeGuard enforces network security policies for node connections
type NodeGuard struct {
	AllowLoopback  bool
	TestTimeoutSec int
}

// Blocked CIDR ranges
var (
	// Link-local (IMDS on cloud providers)
	linkLocalCIDR = mustParseCIDR("169.254.0.0/16")
	// CGNAT (carrier-grade NAT)
	cgnatCIDR = mustParseCIDR("100.64.0.0/10")
	// IPv4 loopback
	loopbackCIDR = mustParseCIDR("127.0.0.0/8")
	// IPv6 loopback
	loopbackIPv6 = net.ParseIP("::1")
)

func mustParseCIDR(s string) *net.IPNet {
	_, cidr, err := net.ParseCIDR(s)
	if err != nil {
		panic(fmt.Sprintf("invalid CIDR %s: %v", s, err))
	}
	return cidr
}

// isBlockedIP checks if an IP is in a blocked range
func isBlockedIP(ip net.IP, allowLoopback bool) bool {
	// Always block link-local and CGNAT
	if linkLocalCIDR.Contains(ip) {
		return true
	}
	if cgnatCIDR.Contains(ip) {
		return true
	}

	// Block loopback unless explicitly allowed
	if !allowLoopback {
		if loopbackCIDR.Contains(ip) {
			return true
		}
		if ip.Equal(loopbackIPv6) {
			return true
		}
	}

	return false
}

// ValidateNodeURL validates a node URL against security policies
func ValidateNodeURL(rawURL string, allowLoopback bool) error {
	if rawURL == "" {
		return errors.New("URL cannot be empty")
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}

	// Check scheme
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("URL scheme must be http or https")
	}

	// Reject credentials in URL
	if parsed.User != nil {
		return errors.New("credentials in URL are not allowed")
	}

	// Extract host and check if it's an IP literal
	host := parsed.Hostname()
	if host == "" {
		return errors.New("URL must contain a host")
	}

	// Try to parse as IP
	ip := net.ParseIP(host)
	if ip != nil {
		// It's an IP literal - check it synchronously
		if isBlockedIP(ip, allowLoopback) {
			return fmt.Errorf("IP address %s is in a blocked range", ip)
		}
	}

	return nil
}

// BuildHTTPClient creates an HTTP client with DNS rebinding protection
func BuildHTTPClient(guard NodeGuard) *http.Client {
	dialer := &net.Dialer{
		Timeout:   time.Duration(guard.TestTimeoutSec) * time.Second,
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

			if isBlockedIP(ip, guard.AllowLoopback) {
				return fmt.Errorf("resolved address %s is in blocked range", ip)
			}

			return nil
		},
	}

	return &http.Client{
		Timeout: time.Duration(guard.TestTimeoutSec) * time.Second,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			MaxIdleConns:          1,
			MaxIdleConnsPerHost:   1,
			IdleConnTimeout:       1 * time.Second,
			DisableKeepAlives:     true,
			DisableCompression:    false,
			ExpectContinueTimeout: 1 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// Never follow redirects
			return http.ErrUseLastResponse
		},
	}
}

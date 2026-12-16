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
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateNodeURL_BlocksIMDS(t *testing.T) {
	// AWS IMDS endpoint
	err := ValidateNodeURL("http://169.254.169.254/latest/meta-data/", false)
	if err == nil {
		t.Error("Expected error for IMDS address, got nil")
	}
	if !strings.Contains(err.Error(), "blocked range") {
		t.Errorf("Expected 'blocked range' error, got: %v", err)
	}
}

// TestValidateNodeURL_CGNAT — CGNAT is allowed by default, since data planes
// can live there (EKS custom networking, Tailscale), and refused with
// NODE_BLOCK_CGNAT=true, in every form (decided 2026-12-02).
func TestValidateNodeURL_CGNAT(t *testing.T) {
	addrs := []string{"http://100.64.0.1:8080", "http://100.127.255.254:9090", "http://[64:ff9b::6440:1]:9090", "http://[::ffff:100.64.0.1]:9090"}
	for _, raw := range addrs {
		if err := (NodeGuard{}).ValidateURL(raw); err != nil {
			t.Errorf("%s must be allowed by default, got %v", raw, err)
		}
		err := NodeGuard{BlockCGNAT: true}.ValidateURL(raw)
		if err == nil || !strings.Contains(err.Error(), "blocked range") {
			t.Errorf("%s must be refused with NODE_BLOCK_CGNAT=true, got %v", raw, err)
		}
	}
	// The edges of the range: the flag refuses nothing outside it.
	for _, raw := range []string{"http://100.63.255.255:9090", "http://100.128.0.1:9090"} {
		if err := (NodeGuard{BlockCGNAT: true}).ValidateURL(raw); err != nil {
			t.Errorf("%s is outside 100.64.0.0/10 and must stay allowed, got %v", raw, err)
		}
	}
}

func TestValidateNodeURL_AllowsPrivate(t *testing.T) {
	tests := []string{
		"http://10.0.0.1:9080",
		"http://172.16.5.10:9080",
		"http://192.168.1.100:9080",
	}

	for _, testURL := range tests {
		err := ValidateNodeURL(testURL, false)
		if err != nil {
			t.Errorf("Expected private IP %s to be allowed, got error: %v", testURL, err)
		}
	}
}

func TestValidateNodeURL_BlocksLoopback(t *testing.T) {
	err := ValidateNodeURL("http://127.0.0.1:9080", false)
	if err == nil {
		t.Error("Expected error for loopback when AllowLoopback=false, got nil")
	}
	if !strings.Contains(err.Error(), "blocked range") {
		t.Errorf("Expected 'blocked range' error, got: %v", err)
	}
}

func TestValidateNodeURL_AllowsLoopback(t *testing.T) {
	err := ValidateNodeURL("http://127.0.0.1:9080", true)
	if err != nil {
		t.Errorf("Expected loopback to be allowed when AllowLoopback=true, got error: %v", err)
	}
}

func TestValidateNodeURL_RejectsCredentials(t *testing.T) {
	err := ValidateNodeURL("http://user:pass@example.com", false)
	if err == nil {
		t.Error("Expected error for credentials in URL, got nil")
	}
	if !strings.Contains(err.Error(), "credentials") {
		t.Errorf("Expected 'credentials' error, got: %v", err)
	}
}

func TestValidateNodeURL_RejectsInvalidScheme(t *testing.T) {
	err := ValidateNodeURL("ftp://example.com", false)
	if err == nil {
		t.Error("Expected error for invalid scheme, got nil")
	}
	if !strings.Contains(err.Error(), "scheme must be http or https") {
		t.Errorf("Expected 'scheme' error, got: %v", err)
	}
}

func TestBuildHTTPClient_NoRedirects(t *testing.T) {
	// Create a test server that redirects
	redirectCount := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			redirectCount++
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("target"))
	}))
	defer ts.Close()

	guard := NodeGuard{
		AllowLoopback: true, // Allow since test server is on loopback
		Timeout:       5 * time.Second,
	}

	client := BuildHTTPClient(guard)
	resp, err := client.Get(ts.URL + "/redirect")
	if err != nil {
		t.Fatalf("Request failed: %v", err)
	}
	defer resp.Body.Close()

	// Should get the redirect response, not the target
	if resp.StatusCode != http.StatusFound {
		t.Errorf("Expected 302, got %d", resp.StatusCode)
	}

	if redirectCount != 1 {
		t.Errorf("Expected exactly 1 redirect response, got %d", redirectCount)
	}
}

func TestBuildHTTPClient_Timeout(t *testing.T) {
	// Create a server that delays
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// This would delay longer than the timeout
		// But httptest doesn't support async writes well, so we just test that the client is configured
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	guard := NodeGuard{
		AllowLoopback: true,
		Timeout:       1 * time.Second, // Very short timeout
	}

	client := BuildHTTPClient(guard)
	if client.Timeout.Seconds() != 1 {
		t.Errorf("Expected timeout of 1s, got %v", client.Timeout)
	}
}

func TestIsBlockedIP_LinkLocal(t *testing.T) {
	tests := []struct {
		ip      string
		blocked bool
	}{
		{"169.254.0.1", true},
		{"169.254.169.254", true},
		{"169.254.255.255", true},
		{"169.253.0.1", false},
		{"169.255.0.1", false},
	}

	for _, tt := range tests {
		t.Run(tt.ip, func(t *testing.T) {
			ip := mustParseIP(tt.ip)
			blocked := NodeGuard{}.isBlocked(ip)
			if blocked != tt.blocked {
				t.Errorf("IP %s: expected blocked=%v, got %v", tt.ip, tt.blocked, blocked)
			}
		})
	}
}

func mustParseIP(s string) net.IP {
	ip := net.ParseIP(s)
	if ip == nil {
		panic("invalid IP: " + s)
	}
	return ip
}

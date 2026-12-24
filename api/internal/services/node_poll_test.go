// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements. See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership. The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	cacheLib "github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

func newTestPoller(t *testing.T, maxBodyBytes int64, driftK int) *NodePoller {
	t.Helper()
	cfg := &config.Config{
		Node: config.NodeConfig{
			PollTimeout:        "3s",
			PollConcurrency:    5,
			MaxBodyBytes:       maxBodyBytes,
			DriftConfirmations: driftK,
			AllowLoopback:      true, // tests use httptest which binds to 127.0.0.1
		},
	}
	return &NodePoller{
		cfg:   cfg,
		cache: cacheLib.NewNodeStatusCache(),
		guard: NodeGuard{
			AllowLoopback: true,
			Timeout:       3 * time.Second,
		},
		sem: make(chan struct{}, 5),
	}
}

// fetchRevMap tests

func TestFetchRevMap_Empty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"list":[]}`))
	}))
	defer server.Close()

	list, err := newTestPoller(t, 8388608, 2).fetchRevMap(context.Background(), &models.Node{}, server.URL)
	if err != nil || len(list) != 0 {
		t.Fatalf("an empty listing reads as no resource: %v, %v", list, err)
	}
}

func TestFetchRevMap_WithItems(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"list":[{"value":{"id":"r2"},"modifiedIndex":10},{"value":{"id":"r1"},"modifiedIndex":5}]}`))
	}))
	defer server.Close()

	list, err := newTestPoller(t, 8388608, 2).fetchRevMap(context.Background(), &models.Node{}, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list["r1"] != 5 || list["r2"] != 10 || list.maxRevision() != 10 {
		t.Errorf("got %v", list)
	}
}

// TestFetchRevMap_PrefersOrigModifiedIndex — spec v3.1 §3.7 (B1): the
// Control API gives a route's revision as written in orig_modifiedIndex,
// beside the one of the route it uses; the first is the one the Admin API
// has, so it wins when present.
func TestFetchRevMap_PrefersOrigModifiedIndex(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[` +
			`{"value":{"id":"with-service"},"modifiedIndex":"112#114","orig_modifiedIndex":112},` +
			`{"value":{"id":"plain"},"modifiedIndex":113,"orig_modifiedIndex":113},` +
			`{"value":{"id":"old-apisix"},"modifiedIndex":90}` +
			`]`))
	}))
	defer server.Close()

	list, err := newTestPoller(t, 8388608, 2).fetchRevMap(context.Background(), &models.Node{}, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if list["with-service"] != 112 || list["plain"] != 113 || list["old-apisix"] != 90 {
		t.Errorf("got %v", list)
	}
}

func TestFetchRevMap_TooLarge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("x", 102)))
	}))
	defer server.Close()

	if _, err := newTestPoller(t, 100, 2).fetchRevMap(context.Background(), &models.Node{}, server.URL); !errors.Is(err, ErrTooLarge) {
		t.Errorf("expected ErrTooLarge, got %v", err)
	}
}

func TestFetchRevMap_InvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not json"))
	}))
	defer server.Close()

	if _, err := newTestPoller(t, 8388608, 2).fetchRevMap(context.Background(), &models.Node{}, server.URL); err == nil {
		t.Error("expected an error for invalid JSON")
	}
}

// TestFetchAdminList_NotNodeGuarded: the reference is read on loopback with
// the default settings, which refuse a node there.
func TestFetchAdminList_NotNodeGuarded(t *testing.T) {
	var key string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("X-API-Key")
		w.Write([]byte(`{"total":1,"list":[{"value":{"id":"r1"},"modifiedIndex":5}]}`))
	}))
	defer server.Close()

	p := newTestPoller(t, 8388608, 2)
	p.guard.AllowLoopback = false
	list, err := p.fetchAdminList(context.Background(), &models.Instance{AdminAPIURL: server.URL, AdminKey: "k"}, "routes")
	if err != nil || list["r1"] != 5 || key != "k" {
		t.Errorf("the Admin API must be read on loopback: %v, %v, key %q", list, err, key)
	}
	if _, err := p.fetchControlList(context.Background(), &models.Node{ControlAPIURL: server.URL}, "routes"); err == nil {
		t.Error("a node on loopback must still be refused")
	}
}

// TestFetchAdminList_KeepsTheKey: an Admin API that redirects elsewhere does
// not get the admin key sent there.
func TestFetchAdminList_KeepsTheKey(t *testing.T) {
	var reached atomic.Bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Store(true)
	}))
	defer elsewhere.Close()
	server := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusFound))
	defer server.Close()

	_, err := newTestPoller(t, 8388608, 2).fetchAdminList(context.Background(), &models.Instance{AdminAPIURL: server.URL, AdminKey: "k"}, "routes")
	if err == nil || reached.Load() {
		t.Errorf("a redirect must be an error, not followed: %v, followed %t", err, reached.Load())
	}
}

// cumulativeConfigState tests

func TestCumulativeConfigState(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	tests := []struct {
		name      string
		routes    models.ConfigSyncState
		services  models.ConfigSyncState
		upstreams models.ConfigSyncState
		expected  models.ConfigSyncState
	}{
		{
			name:      "all in_sync",
			routes:    models.ConfigSyncInSync,
			services:  models.ConfigSyncInSync,
			upstreams: models.ConfigSyncInSync,
			expected:  models.ConfigSyncInSync,
		},
		{
			name:      "drift wins over drift_pending",
			routes:    models.ConfigSyncDrift,
			services:  models.ConfigSyncDriftPending,
			upstreams: models.ConfigSyncInSync,
			expected:  models.ConfigSyncDrift,
		},
		{
			name:      "drift_pending wins over too_large",
			routes:    models.ConfigSyncDriftPending,
			services:  models.ConfigSyncTooLarge,
			upstreams: models.ConfigSyncInSync,
			expected:  models.ConfigSyncDriftPending,
		},
		{
			name:      "too_large wins over unknown",
			routes:    models.ConfigSyncTooLarge,
			services:  models.ConfigSyncUnknown,
			upstreams: models.ConfigSyncInSync,
			expected:  models.ConfigSyncTooLarge,
		},
		{
			name:      "unknown wins over na",
			routes:    models.ConfigSyncUnknown,
			services:  models.ConfigSyncNA,
			upstreams: models.ConfigSyncInSync,
			expected:  models.ConfigSyncUnknown,
		},
		{
			name:      "na wins over in_sync",
			routes:    models.ConfigSyncNA,
			services:  models.ConfigSyncInSync,
			upstreams: models.ConfigSyncInSync,
			expected:  models.ConfigSyncNA,
		},
		{
			name:      "drift anywhere wins",
			routes:    models.ConfigSyncInSync,
			services:  models.ConfigSyncInSync,
			upstreams: models.ConfigSyncDrift,
			expected:  models.ConfigSyncDrift,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := poller.cumulativeConfigState(tt.routes, tt.services, tt.upstreams)
			if result != tt.expected {
				t.Errorf("expected %s, got %s", tt.expected, result)
			}
		})
	}
}

// canonicalizeJSON tests

func TestCanonicalizeJSON_StableOrder(t *testing.T) {
	// Two maps with same keys in different order
	input1 := map[string]interface{}{"z": 1, "a": 2}
	input2 := map[string]interface{}{"a": 2, "z": 1}

	canonical1, err1 := json.Marshal(canonicalizeJSON(input1))
	if err1 != nil {
		t.Fatalf("marshal input1 failed: %v", err1)
	}

	canonical2, err2 := json.Marshal(canonicalizeJSON(input2))
	if err2 != nil {
		t.Fatalf("marshal input2 failed: %v", err2)
	}

	if string(canonical1) != string(canonical2) {
		t.Errorf("canonicalized JSON should match:\n%s\nvs\n%s", canonical1, canonical2)
	}

	// Should be alphabetically ordered by key
	expected := `{"a":2,"z":1}`
	if string(canonical1) != expected {
		t.Errorf("expected %s, got %s", expected, canonical1)
	}
}

func TestCanonicalizeJSON_Nested(t *testing.T) {
	// Nested maps with reversed key order at inner level
	input1 := map[string]interface{}{
		"outer": map[string]interface{}{"z": 1, "a": 2},
	}
	input2 := map[string]interface{}{
		"outer": map[string]interface{}{"a": 2, "z": 1},
	}

	canonical1, _ := json.Marshal(canonicalizeJSON(input1))
	canonical2, _ := json.Marshal(canonicalizeJSON(input2))

	if string(canonical1) != string(canonical2) {
		t.Errorf("nested canonicalized JSON should match:\n%s\nvs\n%s", canonical1, canonical2)
	}
}

func TestCanonicalizeJSON_Array(t *testing.T) {
	// Arrays are sorted by canonical form: measured on real Data Planes, the
	// /v1/schema enum arrays (e.g. the HTTP method list of proxy-rewrite)
	// come back in a different order on every worker despite identical
	// content, so preserving order would make the plugins fingerprint
	// unstable (spec v3.0 §3.6 — the fingerprint must reflect content only).
	input := []interface{}{3, 1, 2}
	canonical, _ := json.Marshal(canonicalizeJSON(input))

	expected := `[1,2,3]`
	if string(canonical) != expected {
		t.Errorf("array should be canonicalized (sorted): expected %s, got %s", expected, canonical)
	}
}

func TestCanonicalizeJSON_Primitive(t *testing.T) {
	// Non-map/non-array value returned as-is
	input := "hello"
	result := canonicalizeJSON(input)

	if result != input {
		t.Errorf("primitive value should be unchanged: expected %v, got %v", input, result)
	}

	// Number
	inputNum := 42
	resultNum := canonicalizeJSON(inputNum)
	if resultNum != inputNum {
		t.Errorf("primitive number should be unchanged: expected %v, got %v", inputNum, resultNum)
	}
}

// probeReachability tests

func TestProbeReachability_Up(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/healthcheck") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		ControlAPIURL: server.URL,
	}

	reachable, latencyMs, err := poller.probeReachability(ctx, node)

	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if !reachable {
		t.Error("expected reachable=true")
	}
	if latencyMs < 0 {
		t.Errorf("expected latencyMs >= 0, got %d", latencyMs)
	}
}

func TestProbeReachability_NotReachable_5xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`internal error`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		ControlAPIURL: server.URL,
	}

	reachable, _, err := poller.probeReachability(ctx, node)

	// The reason the page shows: without it the node was down for nothing.
	if err == nil || !strings.Contains(err.Error(), "answered HTTP 500") {
		t.Errorf("expected the status to be the reason, got %v", err)
	}
	if reachable {
		t.Error("expected reachable=false for status 500")
	}
}

func TestProbeReachability_NetworkError(t *testing.T) {
	// Create server and immediately close it
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	serverURL := server.URL
	server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		ControlAPIURL: serverURL,
	}

	reachable, _, err := poller.probeReachability(ctx, node)

	if err == nil {
		t.Error("expected error for closed server")
	}
	if reachable {
		t.Error("expected reachable=false for network error")
	}
}

// probeTraffic tests

func TestProbeTraffic_Up(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`OK`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		GatewayURL: server.URL,
	}

	state, httpStatus, latencyMs, _ := poller.probeTraffic(ctx, node)

	if state != models.GatewayStateUp {
		t.Errorf("expected GatewayStateUp, got %s", state)
	}
	if httpStatus != 200 {
		t.Errorf("expected httpStatus 200, got %d", httpStatus)
	}
	if latencyMs < 0 {
		t.Errorf("expected latencyMs >= 0, got %d", latencyMs)
	}
}

func TestProbeTraffic_NoURL(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		GatewayURL: "",
	}

	state, httpStatus, latencyMs, _ := poller.probeTraffic(ctx, node)

	if state != models.GatewayStateNotConfigured {
		t.Errorf("expected GatewayStateNotConfigured, got %s", state)
	}
	if httpStatus != 0 {
		t.Errorf("expected httpStatus 0, got %d", httpStatus)
	}
	if latencyMs != 0 {
		t.Errorf("expected latencyMs 0, got %d", latencyMs)
	}
}

func TestProbeTraffic_Down(t *testing.T) {
	// Create server and immediately close it
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	serverURL := server.URL
	server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		GatewayURL: serverURL,
	}

	state, _, _, err := poller.probeTraffic(ctx, node)

	if state != models.GatewayStateDown {
		t.Errorf("expected GatewayStateDown, got %s", state)
	}
	if err == nil {
		t.Error("expected the reason it is down")
	}
}

func TestProbeTraffic_404(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`not found`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		GatewayURL: server.URL,
	}

	state, httpStatus, _, _ := poller.probeTraffic(ctx, node)

	// Any HTTP response = up traffic channel
	if state != models.GatewayStateUp {
		t.Errorf("expected GatewayStateUp for 404, got %s", state)
	}
	if httpStatus != 404 {
		t.Errorf("expected httpStatus 404, got %d", httpStatus)
	}
}

// computeNodeState tests

func TestComputeNodeState(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	// Spec v3.0 §3.2: degraded when exactly one channel fails, with the
	// channel named; no reason for any other state.
	tests := []struct {
		name             string
		controlReachable bool
		gatewayState     models.GatewayState
		expected         models.NodeState
		reason           string
	}{
		{"control down, gateway up", false, models.GatewayStateUp, models.NodeStateDegraded, models.DegradedReasonControlAPIDown},
		{"control down, gateway down", false, models.GatewayStateDown, models.NodeStateUnreachable, ""},
		{"control down, gateway tls error", false, models.GatewayStateTLSError, models.NodeStateUnreachable, ""},
		{"control down, gateway not configured", false, models.GatewayStateNotConfigured, models.NodeStateUnreachable, ""},
		{"control up, gateway up", true, models.GatewayStateUp, models.NodeStateHealthy, ""},
		{"control up, gateway down", true, models.GatewayStateDown, models.NodeStateDegraded, models.DegradedReasonGatewayDown},
		{"control up, gateway tls error", true, models.GatewayStateTLSError, models.NodeStateDegraded, models.DegradedReasonGatewayTLSError},
		{"control up, gateway not configured", true, models.GatewayStateNotConfigured, models.NodeStateHealthy, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, reason := poller.computeNodeState(tt.controlReachable, tt.gatewayState)
			if state != tt.expected || reason != tt.reason {
				t.Errorf("expected %s/%q, got %s/%q", tt.expected, tt.reason, state, reason)
			}
		})
	}
}

// --- Cycle tests over the in-memory store (spec v3.0 §8: poller) ---

// pollTestEnv wires a poller, a store seeded with one decoupled instance and
// its nodes, and HTTP servers standing in for the CP Admin API and each
// node's Control API.
type pollTestEnv struct {
	poller *NodePoller
	store  *memStore
	cp     *httptest.Server
	nodes  map[string]*httptest.Server
}

// seed makes the CP serve the Admin shape for a route and each DP serve the
// Control API shape. differing=true puts the node one route behind the CP.
func (e *pollTestEnv) seedNodeResponses(t *testing.T, nodeID string, fingerprint string) {
	t.Helper()
	e.nodes[nodeID] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/healthcheck":
			w.WriteHeader(http.StatusOK)
		case "/v1/routes":
			// A bare array: one route whose modifiedIndex encodes the
			// fingerprint ("a" => same as the CP at 7, "b" => one behind at 6).
			if fingerprint == "b" {
				w.Write([]byte(`[{"value":{"id":"r1","uri":"/x"},"modifiedIndex":6}]`))
			} else {
				w.Write([]byte(`[{"value":{"id":"r1","uri":"/x"},"modifiedIndex":7}]`))
			}
		default:
			// services / upstreams: empty Control API responses are {}.
			w.Write([]byte("{}"))
		}
	}))
}

func newPollTestEnv(t *testing.T, driftK int, nodeIDs ...string) *pollTestEnv {
	t.Helper()
	env := &pollTestEnv{store: newMemStore(), nodes: map[string]*httptest.Server{}}

	// CP Admin API: one route at modifiedIndex 7, empty lists for the other
	// resource types, and requires the admin key.
	env.cp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != "cp-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/apisix/admin/routes" {
			w.Write([]byte(`{"total":1,"list":[{"key":"/apisix/routes/r1","value":{"id":"r1","uri":"/x"},"modifiedIndex":7}]}`))
			return
		}
		w.Write([]byte(`{"total":0,"list":[]}`))
	}))

	for _, id := range nodeIDs {
		env.seedNodeResponses(t, id, "a")
	}

	cfg := &config.Config{
		Node: config.NodeConfig{
			PollTimeout:        "3s",
			PollConcurrency:    5,
			MaxBodyBytes:       8388608,
			DriftConfirmations: driftK,
			AllowLoopback:      true,
		},
	}
	env.poller = &NodePoller{
		store: env.store,
		cfg:   cfg,
		cache: cacheLib.NewNodeStatusCache(),
		guard: NodeGuard{AllowLoopback: true, Timeout: 3 * time.Second},
		sem:   make(chan struct{}, 5),
	}

	ctx := context.Background()
	if err := env.store.PutJSON(ctx, models.KeyPrefixInstances+"inst-1", map[string]interface{}{
		"id":            "inst-1",
		"name":          "CP",
		"admin_api_url": env.cp.URL,
		"admin_key":     "cp-key",
		"type":          models.InstanceTypeDecoupled,
	}); err != nil {
		t.Fatalf("seed instance: %v", err)
	}
	for _, id := range nodeIDs {
		if err := env.store.PutJSON(ctx, nodeKey("inst-1", id), models.Node{
			ID:            id,
			InstanceID:    "inst-1",
			Name:          id,
			ControlAPIURL: env.nodes[id].URL,
			Enabled:       true,
		}); err != nil {
			t.Fatalf("seed node: %v", err)
		}
	}
	return env
}

func (e *pollTestEnv) configState(t *testing.T, nodeID string) models.NodeStatusCache {
	t.Helper()
	status, ok := e.poller.cache.Get("inst-1", nodeID)
	if !ok {
		t.Fatalf("no status cached for %s", nodeID)
	}
	return status
}

// TestRunSyncCycle_InSyncAgainstCPReference — spec v3.0 §3.5: the CP Admin
// API is the primary reference; a node serving the same resources (via the
// Control API shape) reads in_sync, with the max index carried through.
func TestRunSyncCycle_InSyncAgainstCPReference(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()

	env.poller.runSyncCycle(context.Background(), "inst-1")

	cfg := env.configState(t, "dp1")
	if cfg.Config.RoutesState != models.ConfigSyncInSync {
		t.Errorf("expected routes in_sync against the CP reference, got %s", cfg.Config.RoutesState)
	}
	if cfg.Config.MaxIndexRoutes != 7 {
		t.Errorf("expected max index 7, got %d", cfg.Config.MaxIndexRoutes)
	}
	if cfg.Config.State != models.ConfigSyncInSync {
		t.Errorf("overall config state expected in_sync, got %s", cfg.Config.State)
	}
}

// TestRunSyncCycle_DriftAgainstCPReference — spec v3.1 §3.7: a node holding a
// route at an older revision than the CP differs on that key. Nothing is
// settled before the CP has been read twice, so the first sync is
// drift_pending; the key, still at the CP, then differs for K=2 consecutive
// syncs and confirms drift on the third, with the id listed and the behind
// hint set.
func TestRunSyncCycle_DriftAgainstCPReference(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()

	// Re-seed the node one index behind the CP
	env.nodes["dp1"].Close()
	env.seedNodeResponses(t, "dp1", "b")
	env.store.PutJSON(context.Background(), nodeKey("inst-1", "dp1"), models.Node{
		ID: "dp1", InstanceID: "inst-1", Name: "dp1",
		ControlAPIURL: env.nodes["dp1"].URL, Enabled: true,
	})

	for cycle, want := range []models.ConfigSyncState{
		models.ConfigSyncDriftPending, // nothing settled yet
		models.ConfigSyncDriftPending, // r1 settled, differing once
		models.ConfigSyncDrift,        // differing twice: confirmed
	} {
		env.poller.runSyncCycle(context.Background(), "inst-1")
		if got := env.configState(t, "dp1").Config.RoutesState; got != want {
			t.Fatalf("cycle %d: expected %s, got %s", cycle+1, want, got)
		}
	}
	cfg := env.configState(t, "dp1")
	if !cfg.Config.Behind {
		t.Error("a node behind the CP must carry the behind hint")
	}
	if d := cfg.Config.Diff["routes"]; d.Total != 1 || len(d.IDs) != 1 || d.IDs[0] != "r1" {
		t.Errorf("the differing route must be listed, got %+v", cfg.Config.Diff)
	}
	if len(cfg.Config.DriftTypes) != 1 || cfg.Config.DriftTypes[0] != "routes" {
		t.Errorf("drift_types: got %v", cfg.Config.DriftTypes)
	}
}

// TestRunSyncCycle_InterNodeFallback — spec v3.0 §3.5: when the CP reference
// is unavailable, the comparison falls back to the inter-node group. Two
// nodes agreeing stay in_sync; a node away from the group drifts.
func TestRunSyncCycle_InterNodeFallback(t *testing.T) {
	env := newPollTestEnv(t, 1, "dp1", "dp2", "dp3")
	defer env.cp.Close()

	// dp1 and dp2 agree with the CP (index 7); dp3 diverges (index 8).
	env.nodes["dp1"].Close()
	env.nodes["dp2"].Close()
	env.nodes["dp3"].Close()
	env.seedNodeResponses(t, "dp1", "a")
	env.seedNodeResponses(t, "dp2", "a")
	env.seedNodeResponses(t, "dp3", "b")
	for _, id := range []string{"dp1", "dp2", "dp3"} {
		env.store.PutJSON(context.Background(), nodeKey("inst-1", id), models.Node{
			ID: id, InstanceID: "inst-1", Name: id,
			ControlAPIURL: env.nodes[id].URL, Enabled: true,
		})
	}

	// Kill the CP so the reference cannot be fetched
	env.cp.Close()

	// The group's listing is read twice before a key is settled: drift_pending
	// first, then drift (K=1).
	env.poller.runSyncCycle(context.Background(), "inst-1")
	if cfg := env.configState(t, "dp3"); cfg.Config.RoutesState != models.ConfigSyncDriftPending {
		t.Errorf("first sync: nothing settled yet, got %s", cfg.Config.RoutesState)
	}
	env.poller.runSyncCycle(context.Background(), "inst-1")

	if cfg := env.configState(t, "dp1"); cfg.Config.RoutesState != models.ConfigSyncInSync {
		t.Errorf("a node in the majority group must read in_sync, got %s", cfg.Config.RoutesState)
	}
	if cfg := env.configState(t, "dp3"); cfg.Config.RoutesState != models.ConfigSyncDrift {
		t.Errorf("a node away from the reference group must drift (K=1), got %s", cfg.Config.RoutesState)
	}
}

// behind makes a node of the env one route behind the CP.
func (e *pollTestEnv) behind(t *testing.T, nodeID string) {
	t.Helper()
	e.nodes[nodeID].Close()
	e.seedNodeResponses(t, nodeID, "b")
	e.store.PutJSON(context.Background(), nodeKey("inst-1", nodeID), models.Node{
		ID: nodeID, InstanceID: "inst-1", Name: nodeID,
		ControlAPIURL: e.nodes[nodeID].URL, Enabled: true,
	})
}

func (e *pollTestEnv) node(t *testing.T, nodeID string) *models.Node {
	t.Helper()
	var node models.Node
	if err := e.store.GetJSON(context.Background(), nodeKey("inst-1", nodeID), &node); err != nil || node.ID == "" {
		t.Fatalf("no node %s: %v", nodeID, err)
	}
	return &node
}

// TestProbeNodeNow_DoesNotCountForOtherNodes: probing a node that was just
// edited compares its configuration, and leaves the other nodes' counters as
// they were. It used to run one more counting sync, which confirmed the drift
// of another node a second after a scheduled sync had found it pending.
func TestProbeNodeNow_DoesNotCountForOtherNodes(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1", "dp2")
	defer env.cp.Close()
	env.behind(t, "dp1")
	defer env.nodes["dp1"].Close()
	defer env.nodes["dp2"].Close()
	ctx := context.Background()

	env.poller.runSyncCycle(ctx, "inst-1") // nothing settled yet
	env.poller.runSyncCycle(ctx, "inst-1") // r1 settled, differing once
	env.poller.ProbeNodeNow(ctx, "inst-1", env.node(t, "dp2"))
	if got := env.configState(t, "dp1").Config.RoutesState; got != models.ConfigSyncDriftPending {
		t.Fatalf("the probe of another node must not confirm the drift, got %s", got)
	}
	if got := env.configState(t, "dp2").Config.RoutesState; got != models.ConfigSyncInSync {
		t.Errorf("the probed node must be shown, got %s", got)
	}

	env.poller.runSyncCycle(ctx, "inst-1") // differing twice: confirmed
	if got := env.configState(t, "dp1").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Errorf("the next scheduled sync must confirm it, got %s", got)
	}
}

// TestProbeNodeNow_ShowsWithoutCounting: the probed node starts over, shows
// what it differs on at once, and is confirmed in drift only by the scheduled
// syncs that follow.
func TestProbeNodeNow_ShowsWithoutCounting(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	env.behind(t, "dp1")
	defer env.nodes["dp1"].Close()
	ctx := context.Background()

	env.poller.runSyncCycle(ctx, "inst-1")
	env.poller.runSyncCycle(ctx, "inst-1")
	env.poller.ProbeNodeNow(ctx, "inst-1", env.node(t, "dp1"))
	cfg := env.configState(t, "dp1").Config
	if cfg.RoutesState != models.ConfigSyncDriftPending || cfg.Diff["routes"].Total != 1 {
		t.Fatalf("the probe must show the differing route, pending: got %s, %+v", cfg.RoutesState, cfg.Diff)
	}

	env.poller.runSyncCycle(ctx, "inst-1")
	if got := env.configState(t, "dp1").Config.RoutesState; got != models.ConfigSyncDriftPending {
		t.Fatalf("one scheduled sync after the probe must not confirm, got %s", got)
	}
	env.poller.runSyncCycle(ctx, "inst-1")
	if got := env.configState(t, "dp1").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Errorf("two must, got %s", got)
	}
}

// TestRunPollCycle_PreservesConfigSection — regression: a poll cycle merges
// its own sections and must not wipe what the sync cycle wrote (the poller
// used to reset the whole cache entry every 10s).
func TestRunPollCycle_PreservesConfigSection(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()

	env.poller.runSyncCycle(context.Background(), "inst-1")
	env.poller.runPollCycle(context.Background(), "inst-1")

	cfg := env.configState(t, "dp1")
	if cfg.Config.RoutesState != models.ConfigSyncInSync {
		t.Errorf("a poll cycle must not wipe the config section, got %s", cfg.Config.RoutesState)
	}
}

// TestRunPollCycle_States — spec v3.0 §3.2: healthy when all channels
// respond; disabled nodes are stamped and never probed.
func TestRunPollCycle_States(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1", "dp2")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()
	defer env.nodes["dp2"].Close()

	// dp2 gets a dead Control API (server closed)
	env.nodes["dp2"].Close()

	env.poller.runPollCycle(context.Background(), "inst-1")

	if status, _ := env.poller.cache.Get("inst-1", "dp1"); status.State != models.NodeStateHealthy {
		t.Errorf("dp1 expected healthy, got %s", status.State)
	}
	if status, _ := env.poller.cache.Get("inst-1", "dp2"); status.State != models.NodeStateUnreachable {
		t.Errorf("dp2 (dead control API) expected unreachable, got %s", status.State)
	}

	// A disabled node is stamped disabled and its dead Control API is not
	// touched (a fresh unreachable stamp would not appear either way).
	env.store.PutJSON(context.Background(), nodeKey("inst-1", "dp1"), models.Node{
		ID: "dp1", InstanceID: "inst-1", Name: "dp1",
		ControlAPIURL: env.nodes["dp1"].URL, Enabled: false,
	})
	env.poller.runPollCycle(context.Background(), "inst-1")
	if status, _ := env.poller.cache.Get("inst-1", "dp1"); status.State != models.NodeStateDisabled {
		t.Errorf("a disabled node must read disabled, got %s", status.State)
	}
}

// TestRunSchemaCycle_States — spec v3.0 §3.6: same / different / na (single
// node) / unknown, informative only.
func TestRunSchemaCycle_States(t *testing.T) {
	// Two nodes serving byte-identical schemas read same.
	env := newPollTestEnv(t, 2, "dp1", "dp2")
	defer env.cp.Close()
	env.nodes["dp1"].Close()
	env.nodes["dp2"].Close()
	schema := `{"plugins":{"proxy-rewrite":{"priority":1}},"version":1}`
	for _, id := range []string{"dp1", "dp2"} {
		body := schema
		if id == "dp2" {
			// Same content, different key AND array order — the canonical
			// form must hash identically.
			body = `{"version":1,"plugins":{"proxy-rewrite":{"priority":1}}}`
		}
		env.nodes[id] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(body))
		}))
		env.store.PutJSON(context.Background(), nodeKey("inst-1", id), models.Node{
			ID: id, InstanceID: "inst-1", Name: id,
			ControlAPIURL: env.nodes[id].URL, Enabled: true,
		})
	}

	env.poller.runSchemaCycle(context.Background(), "inst-1")
	for _, id := range []string{"dp1", "dp2"} {
		status, _ := env.poller.cache.Get("inst-1", id)
		if status.Plugins.State != models.PluginSyncSame {
			t.Errorf("%s expected plugins same (order-insensitive fingerprint), got %s", id, status.Plugins.State)
		}
	}

	// One node alone reads na.
	env2 := newPollTestEnv(t, 2, "dp1")
	defer env2.cp.Close()
	env2.nodes["dp1"].Close()
	env2.nodes["dp1"] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(schema))
	}))
	env2.store.PutJSON(context.Background(), nodeKey("inst-1", "dp1"), models.Node{
		ID: "dp1", InstanceID: "inst-1", Name: "dp1",
		ControlAPIURL: env2.nodes["dp1"].URL, Enabled: true,
	})
	env2.poller.runSchemaCycle(context.Background(), "inst-1")
	status, _ := env2.poller.cache.Get("inst-1", "dp1")
	if status.Plugins.State != models.PluginSyncNA {
		t.Errorf("a single node must read plugins na, got %s", status.Plugins.State)
	}
}

// TestRunSchemaCycle_SilentNodeIsLeftOut: a node whose schema could not be
// read is unknown, and the others are compared without it. Counted as a
// fingerprint of its own, it showed every node that answered as different.
func TestRunSchemaCycle_SilentNodeIsLeftOut(t *testing.T) {
	schema := `{"plugins":{"proxy-rewrite":{"priority":1}},"version":1}`
	for _, tc := range []struct {
		answering []string
		want      models.PluginSyncState
	}{
		{[]string{"dp1", "dp2"}, models.PluginSyncSame},
		// One that answered has nothing to be compared with.
		{[]string{"dp1"}, models.PluginSyncNA},
	} {
		nodes := append(append([]string{}, tc.answering...), "silent")
		env := newPollTestEnv(t, 2, nodes...)
		for _, id := range nodes {
			env.nodes[id].Close()
		}
		for _, id := range tc.answering {
			env.nodes[id] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(schema))
			}))
			env.store.PutJSON(context.Background(), nodeKey("inst-1", id), models.Node{
				ID: id, InstanceID: "inst-1", Name: id,
				ControlAPIURL: env.nodes[id].URL, Enabled: true,
			})
		}

		env.poller.runSchemaCycle(context.Background(), "inst-1")
		for _, id := range tc.answering {
			if status, _ := env.poller.cache.Get("inst-1", id); status.Plugins.State != tc.want {
				t.Errorf("%d answering: %s expected plugins %s, got %s", len(tc.answering), id, tc.want, status.Plugins.State)
			}
		}
		if status, _ := env.poller.cache.Get("inst-1", "silent"); status.Plugins.State != models.PluginSyncUnknown {
			t.Errorf("%d answering: the silent node expected plugins unknown, got %s", len(tc.answering), status.Plugins.State)
		}
		env.cp.Close()
		for _, id := range tc.answering {
			env.nodes[id].Close()
		}
	}
}

// TestDiscoverInstances_CoversNewInstances — spec v3.0 §5.5: an instance
// registered after the backend started gets its poller too.
func TestDiscoverInstances_CoversNewInstances(t *testing.T) {
	env := newPollTestEnv(t, 2)
	defer env.cp.Close()

	// The seeded instance is picked up by the first scan.
	env.poller.discoverInstances(context.Background())
	env.poller.mu.Lock()
	count := len(env.poller.polled)
	env.poller.mu.Unlock()
	if count != 1 {
		t.Fatalf("the first scan must register the seeded instance, got %d", count)
	}

	// Register a second decoupled instance; a re-scan must pick it up.
	if err := env.store.PutJSON(context.Background(), models.KeyPrefixInstances+"inst-2", map[string]interface{}{
		"id": "inst-2", "name": "CP2", "admin_api_url": env.cp.URL,
		"admin_key": "cp-key", "type": models.InstanceTypeDecoupled,
	}); err != nil {
		t.Fatalf("seed inst-2: %v", err)
	}
	env.poller.discoverInstances(context.Background())
	env.poller.mu.Lock()
	count = len(env.poller.polled)
	env.poller.mu.Unlock()
	if count != 2 {
		t.Errorf("the re-scan must register the new instance, got %d", count)
	}
}

// TestDiscoverInstances_DropsDeletedInstances: a deleted instance is no longer
// polled, and nothing of it is kept; the others go on.
func TestDiscoverInstances_DropsDeletedInstances(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()
	env.poller.cfg.Node.PollInterval = "10ms"
	env.poller.cfg.Node.SyncInterval = "10ms"
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); env.poller.wg.Wait() }()

	kept := models.Instance{ID: "inst-2", Name: "other", AdminAPIURL: env.cp.URL}
	if err := env.store.PutJSON(ctx, models.KeyPrefixInstances+kept.ID, kept); err != nil {
		t.Fatal(err)
	}
	remembered := func() bool {
		_, status := env.poller.cache.Get("inst-1", "dp1")
		_, reference := env.poller.refPrev.Load("inst-1/routes")
		return status || reference
	}
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}

	env.poller.discoverInstances(ctx)
	eventually("the instance must be polled", remembered)

	// The instance alone: its nodes are deleted after it.
	if err := env.store.Delete(ctx, models.KeyPrefixInstances+"inst-1"); err != nil {
		t.Fatal(err)
	}
	env.poller.discoverInstances(ctx)
	eventually("a deleted instance must be forgotten", func() bool { return !remembered() })
	time.Sleep(50 * time.Millisecond)
	if remembered() {
		t.Error("a deleted instance is still polled")
	}
	env.poller.mu.Lock()
	defer env.poller.mu.Unlock()
	if _, ok := env.poller.polled["inst-2"]; len(env.poller.polled) != 1 || !ok {
		t.Errorf("the other instance must still be polled, got %d", len(env.poller.polled))
	}
}

// TestRunPollCycle_ForgetsDeletedNodes: a deleted node leaves neither a status
// nor a drift counter behind; its neighbours keep theirs.
func TestRunPollCycle_ForgetsDeletedNodes(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1", "dp2")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()
	defer env.nodes["dp2"].Close()
	ctx := context.Background()

	env.poller.runPollCycle(ctx, "inst-1")
	env.poller.driftCounts.Store("inst-1/dp1/routes", map[string]int{"r1": 1})
	if err := env.store.Delete(ctx, nodeKey("inst-1", "dp1")); err != nil {
		t.Fatal(err)
	}
	env.poller.runPollCycle(ctx, "inst-1")

	if _, ok := env.poller.cache.Get("inst-1", "dp1"); ok {
		t.Error("a deleted node must leave no status")
	}
	if _, ok := env.poller.driftCounts.Load("inst-1/dp1/routes"); ok {
		t.Error("a deleted node must leave no drift counter")
	}
	if _, ok := env.poller.cache.Get("inst-1", "dp2"); !ok {
		t.Error("the node that stays must keep its status")
	}
}

// TestStartStop_CoversRegisteredInstances — the Start/Stop wiring: Start
// discovers the seeded decoupled instance and runs its first cycle, and Stop
// returns cleanly.
func TestStartStop_CoversRegisteredInstances(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()

	// Realistic intervals so the constructor's parsing is exercised too.
	env.poller.cfg.Node.PollInterval = "1h"
	env.poller.cfg.Node.SyncInterval = "1h"
	env.poller.cfg.Node.SchemaInterval = "1h"

	done := make(chan struct{})
	go func() {
		env.poller.Start(context.Background())
		close(done)
	}()

	// The immediate first cycle must have produced a status.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := env.poller.cache.Get("inst-1", "dp1"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := env.poller.cache.Get("inst-1", "dp1"); !ok {
		t.Fatal("Start must run an immediate first cycle for the seeded instance")
	}

	env.poller.Stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop must unblock Start")
	}
}

// TestNewNodePoller_Defaults builds the poller through the real constructor.
func TestNewNodePoller_Defaults(t *testing.T) {
	cfg := &config.Config{
		Node: config.NodeConfig{
			PollTimeout:     "3s",
			PollConcurrency: 10,
			MaxBodyBytes:    8388608,
		},
	}
	p := NewNodePoller(&EtcdClient{}, cfg, cacheLib.NewNodeStatusCache())
	if p.guard.Timeout != 3*time.Second {
		t.Errorf("guard timeout must come from the config, got %v", p.guard.Timeout)
	}
	// Under a second, as it is written: in whole seconds it was 0, no bound.
	cfg.Node.PollTimeout = "500ms"
	if p := NewNodePoller(&EtcdClient{}, cfg, cacheLib.NewNodeStatusCache()); p.guard.Timeout != 500*time.Millisecond {
		t.Errorf("a timeout under a second must stay one, got %v", p.guard.Timeout)
	}
	if cap(p.sem) != 10 {
		t.Errorf("concurrency must come from the config, got %d", cap(p.sem))
	}
}

// TestRunPollCycle_DisabledStampPreservesSections — spec v3.0 §3.1: a
// disabled node is not probed, reads disabled, keeps its last known config
// and health sections (the UI shows them greyed out, not blank), and carries
// disabled_reminder computed server-side once the threshold is crossed.
func TestRunPollCycle_DisabledStampPreservesSections(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()

	// First cycle fills the sections; the node then gets disabled.
	env.poller.runSyncCycle(context.Background(), "inst-1")
	env.poller.runPollCycle(context.Background(), "inst-1")
	before, _ := env.poller.cache.Get("inst-1", "dp1")
	if before.LastCheckAt.IsZero() {
		t.Fatal("the first cycle must date its check")
	}

	yesterday := models.NullTime(time.Now().Add(-48 * time.Hour))
	env.store.PutJSON(context.Background(), nodeKey("inst-1", "dp1"), models.Node{
		ID: "dp1", InstanceID: "inst-1", Name: "dp1",
		ControlAPIURL: env.nodes["dp1"].URL,
		Enabled:       false,
		DisabledAt:    &yesterday,
	})
	// DisabledReminderDays is unset in the test config (0): any nonzero age
	// crosses it, which is exactly what the stamp must reflect.
	env.poller.runPollCycle(context.Background(), "inst-1")

	status, ok := env.poller.cache.Get("inst-1", "dp1")
	if !ok {
		t.Fatal("no cache entry")
	}
	if status.State != models.NodeStateDisabled {
		t.Errorf("expected disabled state, got %s", status.State)
	}
	if status.Config.RoutesState != models.ConfigSyncInSync {
		t.Errorf("the last known config section must survive the disabled stamp, got %s", status.Config.RoutesState)
	}
	if !status.DisabledReminder {
		t.Error("a node disabled for 2 days must carry disabled_reminder")
	}
	// Nothing was checked: the date stays that of the last real check, so
	// the kept sections do not look current (spec v3.0 §3.1, amended
	// 2026-12-02).
	if !status.LastCheckAt.Equal(before.LastCheckAt) {
		t.Errorf("last_check_at must stay %v, got %v", before.LastCheckAt, status.LastCheckAt)
	}
}

// TestProbeNode_StoresDegradedReason — spec v3.0 §3.2, acceptance 4: a live
// Control API with a gateway that does not answer is degraded with the
// reason gateway_down, stored where /cluster and the UI read it; once both
// answer, the reason is cleared.
func TestProbeNode_StoresDegradedReason(t *testing.T) {
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer control.Close()
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close() // a port nothing listens on any more

	p := newTestPoller(t, 8388608, 2)
	node := &models.Node{ID: "n1", InstanceID: "i1", Enabled: true, ControlAPIURL: control.URL, GatewayURL: closedURL}
	p.probeNode(context.Background(), "i1", node)

	status, _ := p.cache.Get("i1", "n1")
	if status.State != models.NodeStateDegraded || status.DegradedReason != models.DegradedReasonGatewayDown {
		t.Fatalf("want degraded/gateway_down, got %s/%q", status.State, status.DegradedReason)
	}

	node.GatewayURL = control.URL
	p.probeNode(context.Background(), "i1", node)
	status, _ = p.cache.Get("i1", "n1")
	if status.State != models.NodeStateHealthy || status.DegradedReason != "" {
		t.Errorf("a healthy node carries no reason, got %s/%q", status.State, status.DegradedReason)
	}
}

// TestStop_EndsAProbeMadeOutOfTurn: a node probed out of turn, as the handlers
// do after a create, detached from their request, does not keep the poller
// from stopping. A sync waiting for the lock the probe held kept Stop waiting
// until the probe's own timeouts ran out, before the server's grace started.
func TestStop_EndsAProbeMadeOutOfTurn(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1")
	defer env.cp.Close()
	defer env.nodes["dp1"].Close()
	env.poller.cfg.Node.PollInterval = "50ms"
	env.poller.cfg.Node.SyncInterval = "50ms"
	env.poller.cfg.Node.SchemaInterval = "1h"

	// Answers nothing until the client gives up.
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer silent.Close()
	defer silent.CloseClientConnections()
	node := models.Node{ID: "silent", InstanceID: "inst-1", Name: "silent", ControlAPIURL: silent.URL, GatewayURL: silent.URL, Enabled: true}
	if err := env.store.PutJSON(context.Background(), nodeKey("inst-1", node.ID), node); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		env.poller.Start(context.Background())
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := env.poller.cache.Get("inst-1", "dp1"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	probed := make(chan struct{})
	go func() {
		defer close(probed)
		env.poller.ProbeNodeNow(context.WithoutCancel(context.Background()), "inst-1", &node)
	}()
	time.Sleep(300 * time.Millisecond)

	start := time.Now()
	env.poller.Stop()
	if waited := time.Since(start); waited > 2*time.Second {
		t.Errorf("Stop waited %.1f s for a probe made out of turn", waited.Seconds())
	}
	<-done
	<-probed
}

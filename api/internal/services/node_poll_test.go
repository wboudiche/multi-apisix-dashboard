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
	"testing"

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
			AllowLoopback:  true,
			TestTimeoutSec: 3,
		},
		sem: make(chan struct{}, 5),
	}
}

// fetchConfigList tests

func TestFetchConfigList_Empty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"list":[]}`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	fingerprint, maxIndex, err := poller.fetchConfigList(ctx, server.URL, "routes")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if maxIndex != 0 {
		t.Errorf("expected maxIndex 0, got %d", maxIndex)
	}
	// Empty list produces the SHA256 hash of an empty string
	expectedEmpty := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if fingerprint != "" && fingerprint != expectedEmpty {
		t.Errorf("expected empty or hash of empty string, got %s", fingerprint)
	}
}

func TestFetchConfigList_WithItems(t *testing.T) {
	responseData := map[string]interface{}{
		"list": []interface{}{
			map[string]interface{}{"id": "r2", "modifiedIndex": float64(10)},
			map[string]interface{}{"id": "r1", "modifiedIndex": float64(5)},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(responseData)
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	// First call
	fingerprint1, maxIndex1, err1 := poller.fetchConfigList(ctx, server.URL, "routes")
	if err1 != nil {
		t.Fatalf("first call failed: %v", err1)
	}

	// Second call - should produce same fingerprint
	fingerprint2, maxIndex2, err2 := poller.fetchConfigList(ctx, server.URL, "routes")
	if err2 != nil {
		t.Fatalf("second call failed: %v", err2)
	}

	if fingerprint1 != fingerprint2 {
		t.Errorf("fingerprints should match: %s vs %s", fingerprint1, fingerprint2)
	}

	if maxIndex1 != 10 {
		t.Errorf("expected maxIndex 10, got %d", maxIndex1)
	}

	if maxIndex2 != 10 {
		t.Errorf("expected maxIndex 10 on second call, got %d", maxIndex2)
	}

	if fingerprint1 == "" {
		t.Error("fingerprint should not be empty for non-empty list")
	}
}

func TestFetchConfigList_TooLarge(t *testing.T) {
	maxBodyBytes := int64(100)
	poller := newTestPoller(t, maxBodyBytes, 2)

	// Create a response that exceeds maxBodyBytes
	largeBody := strings.Repeat("x", int(maxBodyBytes)+2)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(largeBody))
	}))
	defer server.Close()

	ctx := context.Background()

	_, _, err := poller.fetchConfigList(ctx, server.URL, "routes")

	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("expected ErrTooLarge, got %v", err)
	}
}

func TestFetchConfigList_InvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("not json"))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	_, _, err := poller.fetchConfigList(ctx, server.URL, "routes")

	if err == nil {
		t.Error("expected error for invalid JSON, got nil")
	}
}

// calculateConfigSyncState tests

func TestCalculateConfigSyncState_InSync(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	instanceID := "inst1"
	nodeID := "node1"
	resType := "routes"

	// Same fingerprint, no errors
	state := poller.calculateConfigSyncState("fingerprint123", "fingerprint123", nil, nil, instanceID, nodeID, resType)

	if state != models.ConfigSyncInSync {
		t.Errorf("expected ConfigSyncInSync, got %s", state)
	}

	// Verify drift cycle was deleted
	key := "inst1/node1/routes"
	if _, ok := poller.driftCycles.Load(key); ok {
		t.Error("drift cycle should have been deleted")
	}
}

func TestCalculateConfigSyncState_DriftPending(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	instanceID := "inst1"
	nodeID := "node1"
	resType := "routes"

	// Different fingerprints, first call
	state := poller.calculateConfigSyncState("fingerprint123", "fingerprint456", nil, nil, instanceID, nodeID, resType)

	if state != models.ConfigSyncDriftPending {
		t.Errorf("expected ConfigSyncDriftPending, got %s", state)
	}

	// Verify drift cycle is 1
	key := "inst1/node1/routes"
	val, ok := poller.driftCycles.Load(key)
	if !ok {
		t.Fatal("drift cycle should exist")
	}
	if val.(int) != 1 {
		t.Errorf("expected drift cycle 1, got %d", val.(int))
	}
}

func TestCalculateConfigSyncState_DriftConfirmed(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2) // K=2 confirmations

	instanceID := "inst1"
	nodeID := "node1"
	resType := "routes"

	// First call - drift_pending
	state1 := poller.calculateConfigSyncState("fingerprint123", "fingerprint456", nil, nil, instanceID, nodeID, resType)
	if state1 != models.ConfigSyncDriftPending {
		t.Errorf("first call: expected ConfigSyncDriftPending, got %s", state1)
	}

	// Second call - drift (confirmed)
	state2 := poller.calculateConfigSyncState("fingerprint123", "fingerprint456", nil, nil, instanceID, nodeID, resType)
	if state2 != models.ConfigSyncDrift {
		t.Errorf("second call: expected ConfigSyncDrift, got %s", state2)
	}
}

func TestCalculateConfigSyncState_ReturnToSync(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	instanceID := "inst1"
	nodeID := "node1"
	resType := "routes"

	// First call - drift_pending (cycle 1)
	state1 := poller.calculateConfigSyncState("fingerprint123", "fingerprint456", nil, nil, instanceID, nodeID, resType)
	if state1 != models.ConfigSyncDriftPending {
		t.Errorf("expected ConfigSyncDriftPending, got %s", state1)
	}

	// Second call - back in sync
	state2 := poller.calculateConfigSyncState("fingerprint789", "fingerprint789", nil, nil, instanceID, nodeID, resType)
	if state2 != models.ConfigSyncInSync {
		t.Errorf("expected ConfigSyncInSync, got %s", state2)
	}

	// Verify drift counter was reset
	key := "inst1/node1/routes"
	if _, ok := poller.driftCycles.Load(key); ok {
		t.Error("drift cycle should have been reset")
	}
}

func TestCalculateConfigSyncState_TooLarge(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	instanceID := "inst1"
	nodeID := "node1"
	resType := "routes"

	// nodeErr = ErrTooLarge
	state1 := poller.calculateConfigSyncState("fp1", "fp2", ErrTooLarge, nil, instanceID, nodeID, resType)
	if state1 != models.ConfigSyncTooLarge {
		t.Errorf("expected ConfigSyncTooLarge for node error, got %s", state1)
	}

	// cpErr = ErrTooLarge
	state2 := poller.calculateConfigSyncState("fp1", "fp2", nil, ErrTooLarge, instanceID, nodeID, resType)
	if state2 != models.ConfigSyncTooLarge {
		t.Errorf("expected ConfigSyncTooLarge for cp error, got %s", state2)
	}
}

func TestCalculateConfigSyncState_NA(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	instanceID := "inst1"
	nodeID := "node1"
	resType := "routes"

	// nodeErr set
	state1 := poller.calculateConfigSyncState("fp1", "fp2", errors.New("connection refused"), nil, instanceID, nodeID, resType)
	if state1 != models.ConfigSyncNA {
		t.Errorf("expected ConfigSyncNA for node error, got %s", state1)
	}

	// cpErr set
	state2 := poller.calculateConfigSyncState("fp1", "fp2", nil, errors.New("timeout"), instanceID, nodeID, resType)
	if state2 != models.ConfigSyncNA {
		t.Errorf("expected ConfigSyncNA for cp error, got %s", state2)
	}
}

func TestCalculateConfigSyncState_Unknown(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	instanceID := "inst1"
	nodeID := "node1"
	resType := "routes"

	// Both errors nil, but nodeFingerprint empty
	state1 := poller.calculateConfigSyncState("", "fp2", nil, nil, instanceID, nodeID, resType)
	if state1 != models.ConfigSyncUnknown {
		t.Errorf("expected ConfigSyncUnknown for empty node fingerprint, got %s", state1)
	}

	// Both errors nil, but cpFingerprint empty
	state2 := poller.calculateConfigSyncState("fp1", "", nil, nil, instanceID, nodeID, resType)
	if state2 != models.ConfigSyncUnknown {
		t.Errorf("expected ConfigSyncUnknown for empty cp fingerprint, got %s", state2)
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
	// Array values should be passed through unchanged (order not sorted)
	input := []interface{}{3, 1, 2}
	canonical, _ := json.Marshal(canonicalizeJSON(input))

	expected := `[3,1,2]`
	if string(canonical) != expected {
		t.Errorf("array order should be preserved: expected %s, got %s", expected, canonical)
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
		if !strings.HasSuffix(r.URL.Path, "/v1/status") {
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

	if err != nil {
		t.Errorf("expected no error for 500, got %v", err)
	}
	// StatusCode >= 200 && StatusCode < 500
	// 500 is NOT < 500, so reachable should be false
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

	state, httpStatus, latencyMs := poller.probeTraffic(ctx, node)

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

	state, httpStatus, latencyMs := poller.probeTraffic(ctx, node)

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

	state, _, _ := poller.probeTraffic(ctx, node)

	if state != models.GatewayStateDown {
		t.Errorf("expected GatewayStateDown, got %s", state)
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

	state, httpStatus, _ := poller.probeTraffic(ctx, node)

	// Any HTTP response = up traffic channel
	if state != models.GatewayStateUp {
		t.Errorf("expected GatewayStateUp for 404, got %s", state)
	}
	if httpStatus != 404 {
		t.Errorf("expected httpStatus 404, got %d", httpStatus)
	}
}

// probeHealth tests

func TestProbeHealth_NotConfigured_EmptyObject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/healthcheck") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{}`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		ControlAPIURL: server.URL,
	}

	backendState, healthy, total, err := poller.probeHealth(ctx, node)

	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if backendState != models.BackendsStateNotConfigured {
		t.Errorf("expected BackendsStateNotConfigured, got %s", backendState)
	}
	if healthy != 0 || total != 0 {
		t.Errorf("expected 0 healthy and 0 total, got %d healthy, %d total", healthy, total)
	}
}

func TestProbeHealth_NotMeasured_EmptyNodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"nodes":{}}`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		ControlAPIURL: server.URL,
	}

	backendState, healthy, total, err := poller.probeHealth(ctx, node)

	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if backendState != models.BackendsStateNotMeasured {
		t.Errorf("expected BackendsStateNotMeasured, got %s", backendState)
	}
	if healthy != 0 || total != 0 {
		t.Errorf("expected 0 healthy and 0 total, got %d healthy, %d total", healthy, total)
	}
}

func TestProbeHealth_Measured_WithNodes(t *testing.T) {
	healthData := map[string]interface{}{
		"nodes": map[string]interface{}{
			"10.0.0.1:80": map[string]interface{}{"status": "healthy"},
			"10.0.0.2:80": map[string]interface{}{"status": "unhealthy"},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(healthData)
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		ControlAPIURL: server.URL,
	}

	backendState, healthy, total, err := poller.probeHealth(ctx, node)

	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if backendState != models.BackendsStateMeasured {
		t.Errorf("expected BackendsStateMeasured, got %s", backendState)
	}
	if total != 2 {
		t.Errorf("expected total 2, got %d", total)
	}
	if healthy != 1 {
		t.Errorf("expected healthy 1, got %d", healthy)
	}
}

func TestProbeHealth_NotConfigured_MissingNodesField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"checks":[]}`))
	}))
	defer server.Close()

	poller := newTestPoller(t, 8388608, 2)
	ctx := context.Background()

	node := &models.Node{
		ControlAPIURL: server.URL,
	}

	backendState, healthy, total, err := poller.probeHealth(ctx, node)

	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if backendState != models.BackendsStateNotConfigured {
		t.Errorf("expected BackendsStateNotConfigured, got %s", backendState)
	}
	if healthy != 0 || total != 0 {
		t.Errorf("expected 0 healthy and 0 total, got %d healthy, %d total", healthy, total)
	}
}

// computeNodeState tests

func TestComputeNodeState(t *testing.T) {
	poller := newTestPoller(t, 8388608, 2)

	tests := []struct {
		name             string
		controlReachable bool
		gatewayState     models.GatewayState
		expected         models.NodeState
	}{
		{
			name:             "control down, gateway up",
			controlReachable: false,
			gatewayState:     models.GatewayStateUp,
			expected:         models.NodeStateDegraded,
		},
		{
			name:             "control down, gateway down",
			controlReachable: false,
			gatewayState:     models.GatewayStateDown,
			expected:         models.NodeStateUnreachable,
		},
		{
			name:             "control down, gateway not configured",
			controlReachable: false,
			gatewayState:     models.GatewayStateNotConfigured,
			expected:         models.NodeStateUnreachable,
		},
		{
			name:             "control up, gateway up",
			controlReachable: true,
			gatewayState:     models.GatewayStateUp,
			expected:         models.NodeStateHealthy,
		},
		{
			name:             "control up, gateway down",
			controlReachable: true,
			gatewayState:     models.GatewayStateDown,
			expected:         models.NodeStateDegraded,
		},
		{
			name:             "control up, gateway tls error",
			controlReachable: true,
			gatewayState:     models.GatewayStateTLSError,
			expected:         models.NodeStateDegraded,
		},
		{
			name:             "control up, gateway not configured",
			controlReachable: true,
			gatewayState:     models.GatewayStateNotConfigured,
			expected:         models.NodeStateHealthy,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := poller.computeNodeState(tt.controlReachable, tt.gatewayState)
			if result != tt.expected {
				t.Errorf("expected %s, got %s", tt.expected, result)
			}
		})
	}
}

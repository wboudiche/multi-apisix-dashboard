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
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cacheLib "github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/probe"
)

// The overview reads every registered instance, three Admin API calls each, on
// a page any authenticated account can ask for. Nothing bounded how many of
// those reads ran at once (#330).

type stubLister struct {
	instances []*models.Instance
}

func (s stubLister) ListInstances(context.Context) ([]*models.Instance, error) {
	return s.instances, nil
}

// gatewayFor answers like an Admin API, counting the requests it was sent and
// how many it was serving at once, and holding each for hold.
//
// Concurrency is counted here rather than from the server's connection states:
// a slot is released when the client closes its connection, which the server
// learns of later, so a peak counted there can read one over the ceiling on a
// loaded machine without anything being wrong.
func gatewayFor(t *testing.T, hold time.Duration) (*httptest.Server, *atomic.Int64, func() int) {
	t.Helper()

	var requests atomic.Int64
	var mu sync.Mutex
	serving, peak := 0, 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		mu.Lock()
		serving++
		if serving > peak {
			peak = serving
		}
		mu.Unlock()

		time.Sleep(hold)

		mu.Lock()
		serving--
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"total":1}`)
	}))
	t.Cleanup(srv.Close)

	return srv, &requests, func() int {
		mu.Lock()
		defer mu.Unlock()
		return peak
	}
}

func instancesPointingAt(url string, n int) []*models.Instance {
	out := make([]*models.Instance, 0, n)
	for i := range n {
		out = append(out, &models.Instance{
			ID:          fmt.Sprintf("i-%d", i),
			Name:        fmt.Sprintf("gateway-%d", i),
			AdminAPIURL: url,
			AdminKey:    "k",
			IsActive:    true,
		})
	}
	return out
}

// Fifty requests arriving on a cold cache used to start fifty fan-outs. They
// share one read now: the answer does not depend on who asked.
func TestRefreshOverviewIsOneReadHoweverManyAsk(t *testing.T) {
	// Held long enough that every caller below has joined before the leader is
	// done: three sequential counts of 200ms apiece.
	gateway, requests, _ := gatewayFor(t, 200*time.Millisecond)
	service := NewOverviewService(nil, nil)
	service.instanceService = stubLister{instances: instancesPointingAt(gateway.URL, 2)}

	const callers = 25
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start // every caller asks at once, not as it is scheduled
			if _, err := service.RefreshOverview(context.Background()); err != nil {
				t.Errorf("refresh: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	// Two instances, three counts each: one read, not twenty-five of them.
	const perRead = 2 * 3
	if got := requests.Load(); got != perRead {
		t.Errorf("%d Admin API requests for %d callers, want %d - the reads did not collapse into one", got, callers, perRead)
	}
}

// A caller that goes away must not take the read with it: the others are
// waiting on it, and the next thirty seconds of page loads are served from what
// it writes.
func TestRefreshOverviewSurvivesTheCallerThatStartedIt(t *testing.T) {
	gateway, _, _ := gatewayFor(t, 100*time.Millisecond)
	service := NewOverviewService(nil, nil)
	service.instanceService = stubLister{instances: instancesPointingAt(gateway.URL, 2)}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	joined := make(chan *models.OverviewData, 1)
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		_, _ = service.RefreshOverview(leaderCtx) // this one leaves
	}()
	time.Sleep(20 * time.Millisecond) // the flight is under way
	go func() {
		defer wg.Done()
		data, err := service.RefreshOverview(context.Background())
		if err != nil {
			t.Errorf("the sharer got an error: %v", err)
			joined <- nil
			return
		}
		joined <- data
	}()

	time.Sleep(20 * time.Millisecond)
	cancelLeader()
	wg.Wait()

	data := <-joined
	if data == nil {
		t.Fatal("no data")
	}
	for _, health := range data.AllInstances {
		if health.Status != "Connected" {
			t.Errorf("%s: status %q (%s), want Connected - the leader leaving poisoned the read", health.Name, health.Status, health.Error)
		}
	}
}

// And one read of a large estate stays inside the overview's own share of the
// dashboard's connections, which is what the endpoint was outside of.
func TestRefreshOverviewStaysInsideItsCeiling(t *testing.T) {
	gateway, _, peakServing := gatewayFor(t, 20*time.Millisecond)
	service := NewOverviewService(nil, nil)
	// More instances than there are slots, so a fan-out that ignored the
	// ceiling would read more of them at once than it allows.
	service.instanceService = stubLister{instances: instancesPointingAt(gateway.URL, probe.OverviewSlots+16)}

	if _, err := service.RefreshOverview(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if got := peakServing(); got > probe.OverviewSlots {
		t.Errorf("%d instances read at once, want at most %d", got, probe.OverviewSlots)
	}
	if got := peakServing(); got < 2 {
		t.Errorf("peak of %d: the instances were read one at a time, so this pins nothing", got)
	}
}

// TestOverview_DecoupledClusterFields — spec v3.0 §5.6/§6.9: a decoupled
// instance's overview entry carries the cluster counters, cluster_health and
// the per-node snapshot, read from the poller's cache without any synchronous
// probe. A standard instance carries none.
func TestOverview_DecoupledClusterFields(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"count":0,"list":[]}`))
	}))
	defer gateway.Close()

	instances := []*models.Instance{
		{ID: "inst-cp", Name: "CP", AdminAPIURL: gateway.URL, Type: models.InstanceTypeDecoupled},
		{ID: "inst-std", Name: "Standard", AdminAPIURL: gateway.URL, Type: models.InstanceTypeStandard},
		// Registered before there were types.
		{ID: "inst-old", Name: "Old", AdminAPIURL: gateway.URL},
	}

	statusCache := cacheLib.NewNodeStatusCache()
	healthy := models.NodeStatusCache{State: models.NodeStateHealthy, LastCheckAt: time.Now()}
	healthy.Gateway.State = models.GatewayStateUp
	healthy.ControlAPI.Reachable = true
	statusCache.Set("inst-cp", "n1", healthy)

	nodeStore := newMemStore()
	_ = nodeStore.PutJSON(context.Background(), nodeKey("inst-cp", "n1"), models.Node{
		ID: "n1", InstanceID: "inst-cp", Name: "DP1", ControlAPIURL: "http://dp1:9090", Enabled: true,
	})
	nodeSvc := NewNodeServiceWithStore(nodeStore, &config.Config{Node: config.NodeConfig{MaxPerInstance: 10}})

	service := NewOverviewService(nil, nil)
	service.instanceService = stubLister{instances: instances}
	service.WithNodeSupervision(nodeSvc, statusCache)

	data, err := service.ForceRefresh(context.Background())
	if err != nil {
		t.Fatalf("refresh failed: %v", err)
	}

	byID := map[string]models.InstanceHealth{}
	for _, h := range data.AllInstances {
		byID[h.InstanceID] = h
	}

	cp := byID["inst-cp"]
	if cp.ClusterHealth != models.ClusterHealthHealthy {
		t.Errorf("CP cluster_health expected healthy, got %s", cp.ClusterHealth)
	}
	if cp.NodesActiveCount != 1 || cp.NodesHealthy != 1 {
		t.Errorf("CP counters expected 1 active / 1 healthy, got %d / %d", cp.NodesActiveCount, cp.NodesHealthy)
	}
	if len(cp.Nodes) != 1 || cp.Nodes[0].Name != "DP1" || cp.Nodes[0].State != string(models.NodeStateHealthy) {
		t.Errorf("CP per-node snapshot expected DP1 healthy, got %+v", cp.Nodes)
	}

	if old := byID["inst-old"]; old.Type != models.InstanceTypeStandard {
		t.Errorf("an instance that does not say its type is a standard one, got %q", old.Type)
	}
	std := byID["inst-std"]
	if std.ClusterHealth != "" || len(std.Nodes) != 0 {
		t.Errorf("a standard instance must carry no cluster fields, got health=%q nodes=%d", std.ClusterHealth, len(std.Nodes))
	}
}

// TestBuildOverviewFromCache_NewestFirst — buildOverviewFromCache reads the
// rows out of a map, whose iteration order is random in Go. It must return
// them newest-first so the overview keeps a stable order across refreshes:
// created_at, unknown dates last, then id.
func TestBuildOverviewFromCache_NewestFirst(t *testing.T) {
	s := NewOverviewService(nil, nil)
	t0 := models.NullTime(time.Now().Add(-3 * time.Hour))
	t1 := models.NullTime(time.Now().Add(-1 * time.Hour))
	s.cache = map[string]models.InstanceHealth{
		"old":   {InstanceID: "old", CreatedAt: t0, Status: "Connected"},
		"new":   {InstanceID: "new", CreatedAt: t1, Status: "Connected"},
		"nulld": {InstanceID: "nulld", Status: "Connected"}, // unknown date -> last
	}

	data := s.buildOverviewFromCache()

	var got []string
	for _, h := range data.AllInstances {
		got = append(got, h.InstanceID)
	}
	want := []string{"new", "old", "nulld"}
	if len(got) != len(want) {
		t.Fatalf("expected %d rows, got %d (%v)", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("order[%d] = %s, want %s (full: %v)", i, got[i], want[i], got)
		}
	}
}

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
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// TestCompareToReference — spec v3.1 §3.7: a key differs when the node lacks
// it, holds it at another revision, or holds one the reference lacks; a key
// the node holds at a newer revision than the reference read was written
// after that read and is not a difference. A key is settled when it stood
// still at the reference between its last two reads, or was absent from both.
func TestCompareToReference(t *testing.T) {
	prev := revMap{"same": 5, "stale": 6, "missing": 7, "moving": 8, "just-deleted": 3}
	cur := revMap{"same": 5, "stale": 6, "missing": 7, "moving": 9, "fresh": 10}
	node := revMap{
		"same":         5,  // equal
		"stale":        3,  // older revision: differs, settled
		"moving":       8,  // older than the reference, which just changed: differs, not settled
		"fresh":        12, // newer than the reference read: ahead, ignored
		"deleted":      4,  // gone at the reference before both reads: differs, settled
		"just-deleted": 3,  // gone between the two reads: differs, not settled yet
		"late":         11, // the reference has none, newer than all it read: ahead, ignored
		"ghost":        2,  // the reference has none, older than its reads: differs, settled
		// "missing" is absent: differs, settled
	}
	d := compareToReference(node, cur, prev)
	if want := []string{"deleted", "ghost", "just-deleted", "missing", "moving", "stale"}; !reflect.DeepEqual(d.differing, want) {
		t.Errorf("differing: got %v, want %v", d.differing, want)
	}
	if want := []string{"deleted", "ghost", "missing", "stale"}; !reflect.DeepEqual(d.settled, want) {
		t.Errorf("settled: got %v, want %v", d.settled, want)
	}

	// Before the reference has been read twice, nothing is settled.
	if d := compareToReference(node, cur, nil); len(d.settled) != 0 || len(d.differing) != 6 {
		t.Errorf("first sync: got %+v", d)
	}
	if d := compareToReference(revMap{"a": 1}, revMap{"a": 1}, revMap{"a": 1}); len(d.differing) != 0 {
		t.Errorf("identical listings differ in nothing, got %+v", d)
	}
}

// TestConfirmDrift — only a settled key that differs K consecutive syncs
// confirms drift; a key that stops differing, or stops being settled, starts
// over; nothing differing is in_sync and drops the counters.
func TestConfirmDrift(t *testing.T) {
	d := keyDiff{differing: []string{"a", "b"}, settled: []string{"a"}}

	state, counts, top := confirmDrift(nil, d, 2)
	if state != models.ConfigSyncDriftPending || counts["a"] != 1 || top != 1 {
		t.Fatalf("first: %s %v %d", state, counts, top)
	}
	state, counts, top = confirmDrift(counts, d, 2)
	if state != models.ConfigSyncDrift || counts["a"] != 2 || top != 2 {
		t.Fatalf("second: %s %v %d", state, counts, top)
	}
	// "a" no longer settled (the reference moved it): its count starts over.
	state, counts, _ = confirmDrift(counts, keyDiff{differing: []string{"a"}}, 2)
	if state != models.ConfigSyncDriftPending || len(counts) != 0 {
		t.Fatalf("unsettled: %s %v", state, counts)
	}
	if state, counts, top = confirmDrift(map[string]int{"a": 5}, keyDiff{}, 2); state != models.ConfigSyncInSync || counts != nil || top != 0 {
		t.Fatalf("in sync: %s %v %d", state, counts, top)
	}
}

// TestGroupReference — without the CP, the reference is the listing the most
// nodes hold alike; on a tie, the one with the highest revision. One node
// alone has nothing to be compared with.
func TestGroupReference(t *testing.T) {
	a, b := revMap{"r": 7}, revMap{"r": 6}
	if ref, ok := groupReference([]revMap{a, revMap{"r": 7}, b}); !ok || !ref.equal(a) {
		t.Errorf("majority: got %v %v", ref, ok)
	}
	if ref, ok := groupReference([]revMap{b, a}); !ok || !ref.equal(a) {
		t.Errorf("tie goes to the highest revision: got %v", ref)
	}
	if _, ok := groupReference([]revMap{a}); ok {
		t.Error("one node alone has no reference")
	}
}

// TestDiffSummary — at most 20 ids are kept, with the total, those the
// reference still holds first.
func TestDiffSummary(t *testing.T) {
	var ids []string
	for i := 0; i < 25; i++ {
		ids = append(ids, fmt.Sprintf("r%02d", i))
	}
	got := diffSummary(keyDiff{differing: ids}, revMap{"r24": 1})
	if len(got.IDs) != maxDiffIDs || got.Total != 25 {
		t.Errorf("got %+v", got)
	}
	// The one the reference still holds comes first: it can be opened.
	if got.IDs[0] != "r24" || got.IDs[1] != "r00" || got.Held != 1 {
		t.Errorf("ids the reference holds come first, got %v, held %d", got.IDs[:2], got.Held)
	}

	// Left over on the node, deleted at the reference: nothing to open.
	if got := diffSummary(keyDiff{differing: []string{"r9"}}, revMap{"r1": 5}); got.Held != 0 || got.IDs[0] != "r9" {
		t.Errorf("got %+v", got)
	}
	// Held past the ids listed: as many as are listed.
	if got := diffSummary(keyDiff{differing: ids}, revMap(nil)); got.Held != 0 {
		t.Errorf("got %+v", got)
	}
	all := revMap{}
	for _, id := range ids {
		all[id] = 1
	}
	if got := diffSummary(keyDiff{differing: ids}, all); got.Held != maxDiffIDs {
		t.Errorf("got held %d", got.Held)
	}
}

// TestRunSyncCycle_ContinuousWritesNeverDrift — spec v3.1 acceptance: a
// configuration written between every sync never shows drift. The CP's r1
// moves on every read and each node still holds the revision before; a node
// that really missed a resource (dp2 lacks r2, stable at the CP) does drift,
// and says which one.
func TestRunSyncCycle_ContinuousWritesNeverDrift(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1", "dp2")
	env.cp.Close()
	for _, n := range env.nodes {
		n.Close()
	}

	var rev atomic.Int64
	rev.Store(100)
	env.cp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apisix/admin/routes":
			// A write lands just before each read.
			current := rev.Add(1)
			fmt.Fprintf(w, `{"total":2,"list":[{"value":{"id":"r1"},"modifiedIndex":%d},{"value":{"id":"r2"},"modifiedIndex":50}]}`, current)
		default:
			w.Write([]byte(`{"total":0,"list":[]}`))
		}
	}))
	defer env.cp.Close()
	node := func(withR2 bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/routes":
				// The node has not caught the last write yet.
				lag := rev.Load() - 1
				if withR2 {
					fmt.Fprintf(w, `[{"value":{"id":"r1"},"modifiedIndex":%d},{"value":{"id":"r2"},"modifiedIndex":50}]`, lag)
				} else {
					fmt.Fprintf(w, `[{"value":{"id":"r1"},"modifiedIndex":%d}]`, lag)
				}
			default:
				w.Write([]byte(`{}`))
			}
		}))
	}
	env.nodes["dp1"], env.nodes["dp2"] = node(true), node(false)
	defer env.nodes["dp1"].Close()
	defer env.nodes["dp2"].Close()
	ctx := context.Background()
	env.store.PutJSON(ctx, models.KeyPrefixInstances+"inst-1", map[string]interface{}{
		"id": "inst-1", "name": "CP", "admin_api_url": env.cp.URL, "type": models.InstanceTypeDecoupled,
	})
	for _, id := range []string{"dp1", "dp2"} {
		env.store.PutJSON(ctx, nodeKey("inst-1", id), models.Node{
			ID: id, InstanceID: "inst-1", Name: id, ControlAPIURL: env.nodes[id].URL, Enabled: true,
		})
	}

	for i := 0; i < 10; i++ {
		env.poller.runSyncCycle(ctx, "inst-1")
		if got := env.configState(t, "dp1").Config.RoutesState; got == models.ConfigSyncDrift {
			t.Fatalf("sync %d: a node one write behind a moving key must never drift", i+1)
		}
	}
	dp2 := env.configState(t, "dp2")
	if dp2.Config.RoutesState != models.ConfigSyncDrift {
		t.Fatalf("a node missing a stable route must drift, got %s", dp2.Config.RoutesState)
	}
	d := dp2.Config.Diff["routes"]
	found := false
	for _, id := range d.IDs {
		found = found || id == "r2"
	}
	if !found {
		t.Errorf("the missing route must be named, got %+v", d)
	}
}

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
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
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
	d := compareToReference(node, cur, prev, aheadBound{top: cur.maxRevision()})
	if want := []string{"deleted", "ghost", "just-deleted", "missing", "moving", "stale"}; !reflect.DeepEqual(d.differing, want) {
		t.Errorf("differing: got %v, want %v", d.differing, want)
	}
	if want := []string{"deleted", "ghost", "missing", "stale"}; !reflect.DeepEqual(d.settled, want) {
		t.Errorf("settled: got %v, want %v", d.settled, want)
	}

	// Before the reference has been read twice, nothing is settled.
	if d := compareToReference(node, cur, nil, aheadBound{top: cur.maxRevision()}); len(d.settled) != 0 || len(d.differing) != 6 {
		t.Errorf("first sync: got %+v", d)
	}
	if d := compareToReference(revMap{"a": 1}, revMap{"a": 1}, revMap{"a": 1}, aheadBound{top: 1}); len(d.differing) != 0 {
		t.Errorf("identical listings differ in nothing, got %+v", d)
	}
}

// TestCompareToReference_MissedDelete — the bound of "ahead" is the highest
// revision the reference was seen to list, which a delete does not lower: r2@20,
// deleted at the reference and still held by the node, is no longer above the
// top of what the reference lists (10) taken for "written after the read".
func TestCompareToReference_MissedDelete(t *testing.T) {
	ref := revMap{"r1": 10}
	node := revMap{"r1": 10, "r2": 20}
	if d := compareToReference(node, ref, ref, aheadBound{top: 20}); !reflect.DeepEqual(d.differing, []string{"r2"}) || !reflect.DeepEqual(d.settled, []string{"r2"}) {
		t.Errorf("a resource the node kept after its delete differs, got %+v", d)
	}
	// The last resource of a type deleted: nothing left to take a top from.
	if d := compareToReference(revMap{"s1": 30}, revMap{}, revMap{}, aheadBound{top: 30}); !reflect.DeepEqual(d.differing, []string{"s1"}) {
		t.Errorf("a resource the node kept after the last delete differs, got %+v", d)
	}
	// Written after the reference was read, above all it ever listed: ahead.
	if d := compareToReference(revMap{"r1": 10, "r3": 31}, ref, ref, aheadBound{top: 20}); len(d.differing) != 0 {
		t.Errorf("a resource newer than all the reference listed is ahead, got %+v", d)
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

// TestRunSyncCycle_MissedDeleteDrifts — a node that missed a delete holds a
// resource the reference no longer lists, at a revision the reference did
// list: it differs, and drifts. Once the resource is gone, the top of what the
// reference still lists sits below it (r2 here), and below anything at all
// once the last resource of its type is gone (s1).
func TestRunSyncCycle_MissedDeleteDrifts(t *testing.T) {
	env := newPollTestEnv(t, 2, "dp1", "dp2")
	env.cp.Close()
	for _, n := range env.nodes {
		n.Close()
	}

	var deleted atomic.Bool
	env.cp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/apisix/admin/routes" && deleted.Load():
			w.Write([]byte(`{"total":1,"list":[{"value":{"id":"r1"},"modifiedIndex":10}]}`))
		case r.URL.Path == "/apisix/admin/routes":
			w.Write([]byte(`{"total":2,"list":[{"value":{"id":"r1"},"modifiedIndex":10},{"value":{"id":"r2"},"modifiedIndex":20}]}`))
		case r.URL.Path == "/apisix/admin/services" && !deleted.Load():
			w.Write([]byte(`{"total":1,"list":[{"value":{"id":"s1"},"modifiedIndex":30}]}`))
		default:
			w.Write([]byte(`{"total":0,"list":[]}`))
		}
	}))
	defer env.cp.Close()
	// dp1 misses both deletes, dp2 follows the reference.
	node := func(missesDeletes bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			before := missesDeletes || !deleted.Load()
			switch {
			case r.URL.Path == "/v1/routes" && before:
				w.Write([]byte(`[{"value":{"id":"r1"},"modifiedIndex":10},{"value":{"id":"r2"},"modifiedIndex":20}]`))
			case r.URL.Path == "/v1/routes":
				w.Write([]byte(`[{"value":{"id":"r1"},"modifiedIndex":10}]`))
			case r.URL.Path == "/v1/services" && before:
				w.Write([]byte(`[{"value":{"id":"s1"},"modifiedIndex":30}]`))
			default:
				w.Write([]byte(`[]`))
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

	for i := 0; i < 3; i++ {
		env.poller.runSyncCycle(ctx, "inst-1")
	}
	if got := env.configState(t, "dp1").Config.State; got != models.ConfigSyncInSync {
		t.Fatalf("before the deletes, dp1 is in sync, got %s", got)
	}
	deleted.Store(true)
	// Seen from the first sync: the CP listed both, and no longer does.
	env.poller.runSyncCycle(ctx, "inst-1")
	if got := env.configState(t, "dp1").Config; got.RoutesState == models.ConfigSyncInSync || got.ServicesState == models.ConfigSyncInSync {
		t.Errorf("right after the deletes, dp1 reads routes %s, services %s", got.RoutesState, got.ServicesState)
	}
	for i := 0; i < 3; i++ {
		env.poller.runSyncCycle(ctx, "inst-1")
	}

	dp1 := env.configState(t, "dp1").Config
	if dp1.RoutesState != models.ConfigSyncDrift || dp1.ServicesState != models.ConfigSyncDrift {
		t.Fatalf("a node that missed the deletes drifts, got routes %s, services %s", dp1.RoutesState, dp1.ServicesState)
	}
	if ids := dp1.Diff["routes"].IDs; !reflect.DeepEqual(ids, []string{"r2"}) {
		t.Errorf("the route left over is named, got %v", ids)
	}
	if ids := dp1.Diff["services"].IDs; !reflect.DeepEqual(ids, []string{"s1"}) {
		t.Errorf("the service left over is named, got %v", ids)
	}
	if dp1.Ahead {
		t.Error("a node that missed a delete is not ahead of the reference")
	}
	if got := env.configState(t, "dp2").Config.State; got != models.ConfigSyncInSync {
		t.Errorf("a node that followed the deletes is in sync, got %s", got)
	}
}

// listing is a gateway of a sync test whose routes can be changed: an Admin
// API or a node's Control API, by the path it is asked. Down, it answers 503.
type listing struct {
	*httptest.Server
	routes atomic.Pointer[revMap]
	down   atomic.Bool
}

func newListing(t *testing.T, routes revMap) *listing {
	t.Helper()
	l := &listing{}
	l.routes.Store(&routes)
	l.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		items := []map[string]any{}
		if strings.HasSuffix(r.URL.Path, "/routes") {
			for id, revision := range *l.routes.Load() {
				items = append(items, map[string]any{"value": map[string]string{"id": id}, "modifiedIndex": revision})
			}
		}
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			json.NewEncoder(w).Encode(items)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"total": len(items), "list": items})
	}))
	t.Cleanup(l.Close)
	return l
}

func (l *listing) set(routes revMap) { l.routes.Store(&routes) }

// newListingEnv is a decoupled cluster of these gateways, drift confirmed at
// the second sync that settles it.
func newListingEnv(t *testing.T, cp *listing, nodes map[string]*listing) *pollTestEnv {
	t.Helper()
	env := newPollTestEnv(t, 1)
	env.cp.Close()
	env.useCP(t, cp)
	for id, node := range nodes {
		if err := env.store.PutJSON(context.Background(), nodeKey("inst-1", id), models.Node{
			ID: id, InstanceID: "inst-1", Name: id, ControlAPIURL: node.URL, Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	return env
}

func (e *pollTestEnv) useCP(t *testing.T, cp *listing) {
	t.Helper()
	if err := e.store.PutJSON(context.Background(), models.KeyPrefixInstances+"inst-1", models.Instance{
		ID: "inst-1", Name: "CP", AdminAPIURL: cp.URL, Type: models.InstanceTypeDecoupled,
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *pollTestEnv) syncs(n int) {
	for range n {
		e.poller.runSyncCycle(context.Background(), "inst-1")
	}
}

// TestRunSyncCycle_ReferenceDown — with the CP down the reference is the
// largest group of nodes, which may be the one that is behind. A node that has
// the route the CP listed last is ahead of that group, not adrift; one that
// kept a route the CP was seen to delete still drifts.
func TestRunSyncCycle_ReferenceDown(t *testing.T) {
	cp := newListing(t, revMap{"r1": 10, "r2": 20})
	good, late1, late2 := newListing(t, revMap{"r1": 10, "r2": 20}), newListing(t, revMap{"r1": 10, "r2": 20}), newListing(t, revMap{"r1": 10, "r2": 20})
	env := newListingEnv(t, cp, map[string]*listing{"good": good, "late1": late1, "late2": late2})
	env.syncs(2)

	// r3 is added: one node takes it, the two others do not. Then the CP stops.
	cp.set(revMap{"r1": 10, "r2": 20, "r3": 50})
	good.set(revMap{"r1": 10, "r2": 20, "r3": 50})
	env.syncs(1)
	cp.down.Store(true)
	env.syncs(3)
	if got := env.configState(t, "good").Config; got.RoutesState != models.ConfigSyncInSync {
		t.Errorf("the one node that is up to date reads %s, differing on %v", got.RoutesState, got.Diff["routes"].IDs)
	}

	// Back, the CP deletes r3, which "good" alone keeps. Then it stops again.
	cp.set(revMap{"r1": 10, "r2": 20})
	cp.down.Store(false)
	env.syncs(3)
	if got := env.configState(t, "good").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Fatalf("a node that missed a delete drifts, got %s", got)
	}
	cp.down.Store(true)
	env.syncs(3)
	if got := env.configState(t, "good").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Errorf("it still does once the CP is down, got %s", got)
	}
}

// TestRunSyncCycle_AnotherEtcd — revisions are one etcd's. A cluster given the
// Admin API of another one starts over from its revisions, which may be lower.
func TestRunSyncCycle_AnotherEtcd(t *testing.T) {
	old := newListing(t, revMap{"r1": 1000, "r2": 2000})
	node := newListing(t, revMap{"r1": 1000, "r2": 2000})
	env := newListingEnv(t, old, map[string]*listing{"dp1": node})
	env.syncs(2)

	env.useCP(t, newListing(t, revMap{"r1": 5}))
	node.set(revMap{"r1": 5})
	env.syncs(2)
	// Written after the reference was read.
	node.set(revMap{"r1": 5, "r3": 6})
	env.syncs(1)
	if got := env.configState(t, "dp1").Config; got.RoutesState != models.ConfigSyncInSync {
		t.Errorf("a node ahead of the new reference reads %s, differing on %v", got.RoutesState, got.Diff["routes"].IDs)
	}
}

// TestRunSyncCycle_DeleteTheListingDidNotShow — a node that missed a delete
// drifts even when the CP was never seen listing what the node holds: changed
// or created, then deleted, between two syncs, or deleted before the backend
// started. What a node held at a sync and the CP does not list at the next one
// was deleted.
func TestRunSyncCycle_DeleteTheListingDidNotShow(t *testing.T) {
	for _, tt := range []struct {
		name string
		// What the CP and the node list before the delete: nil when no sync
		// ran by then.
		before revMap
		// What the node still holds after it.
		held revMap
	}{
		{"changed, then deleted", revMap{"r1": 10, "r2": 20}, revMap{"r1": 10, "r2": 25}},
		{"created, then deleted", revMap{"r1": 10}, revMap{"r1": 10, "r2": 25}},
		{"deleted before a restart", nil, revMap{"r1": 10, "r2": 25}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Two nodes that follow: with the CP down, they are the reference.
			cp, late := newListing(t, tt.before), newListing(t, tt.before)
			good, good2 := newListing(t, tt.before), newListing(t, tt.before)
			env := newListingEnv(t, cp, map[string]*listing{"late": late, "good": good, "good2": good2})
			if tt.before != nil {
				env.syncs(2)
			}
			cp.set(revMap{"r1": 10})
			good.set(revMap{"r1": 10})
			good2.set(revMap{"r1": 10})
			late.set(tt.held)
			env.syncs(4)

			got := env.configState(t, "late").Config
			if got.RoutesState != models.ConfigSyncDrift || !reflect.DeepEqual(got.Diff["routes"].IDs, []string{"r2"}) {
				t.Errorf("the node reads %s, differing on %v, want drift on r2", got.RoutesState, got.Diff["routes"].IDs)
			}
			if got.Ahead {
				t.Error("a node that missed a delete is not ahead of the reference")
			}
			if got := env.configState(t, "good").Config.RoutesState; got != models.ConfigSyncInSync {
				t.Errorf("the node that followed the delete reads %s", got)
			}

			// Still so once the CP is down, compared with the other nodes.
			cp.down.Store(true)
			env.syncs(2)
			if got := env.configState(t, "late").Config.RoutesState; got != models.ConfigSyncDrift {
				t.Errorf("with the CP down it reads %s, want drift", got)
			}
		})
	}
}

// TestRunSyncCycle_LeftoverOfAnotherEtcd — what one node kept, at the high
// revision of the etcd the cluster had before, says nothing of the other
// resources: a node that has a new one is still ahead of the reference.
func TestRunSyncCycle_LeftoverOfAnotherEtcd(t *testing.T) {
	cp := newListing(t, revMap{"r1": 5})
	stale, good := newListing(t, revMap{"r1": 5, "old": 2000}), newListing(t, revMap{"r1": 5})
	env := newListingEnv(t, cp, map[string]*listing{"stale": stale, "good": good})
	env.syncs(4)
	if got := env.configState(t, "stale").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Errorf("the node with the leftover reads %s, want drift", got)
	}

	// Written after the reference was read.
	good.set(revMap{"r1": 5, "r3": 6})
	env.syncs(1)
	if got := env.configState(t, "good").Config; got.RoutesState != models.ConfigSyncInSync {
		t.Errorf("the node ahead reads %s, differing on %v", got.RoutesState, got.Diff["routes"].IDs)
	}
}

// TestRunSyncCycle_MissedDeleteThenNoAnswer — a node that kept a deleted
// resource still drifts when it comes back from a sync it did not answer.
func TestRunSyncCycle_MissedDeleteThenNoAnswer(t *testing.T) {
	cp, late, good := newListing(t, revMap{"r1": 10}), newListing(t, revMap{"r1": 10, "r2": 25}), newListing(t, revMap{"r1": 10})
	env := newListingEnv(t, cp, map[string]*listing{"late": late, "good": good})
	env.syncs(4)
	if got := env.configState(t, "late").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Fatalf("before: %s, want drift", got)
	}
	for i := range 3 {
		late.down.Store(true)
		env.syncs(1 + i)
		late.down.Store(false)
		env.syncs(1)
		if got := env.configState(t, "late").Config.RoutesState; got != models.ConfigSyncDrift {
			t.Errorf("back after %d syncs without an answer, it reads %s, want drift", 1+i, got)
		}
	}
	// Created again, then followed by the node: no longer a leftover.
	cp.set(revMap{"r1": 10, "r2": 60})
	late.set(revMap{"r1": 10, "r2": 60})
	good.set(revMap{"r1": 10, "r2": 60})
	env.syncs(2)
	if got := env.configState(t, "late").Config.RoutesState; got != models.ConfigSyncInSync {
		t.Errorf("created again: %s, want in_sync", got)
	}
}

// TestRunSyncCycle_MissedDeleteThenDisabled — so does one that was disabled
// for a while: it is not read meanwhile, and may have kept the resource.
func TestRunSyncCycle_MissedDeleteThenDisabled(t *testing.T) {
	cp, late, good := newListing(t, revMap{"r1": 10}), newListing(t, revMap{"r1": 10, "r2": 25}), newListing(t, revMap{"r1": 10})
	env := newListingEnv(t, cp, map[string]*listing{"late": late, "good": good})
	enable := func(enabled bool) {
		t.Helper()
		if err := env.store.PutJSON(context.Background(), nodeKey("inst-1", "late"), models.Node{
			ID: "late", InstanceID: "inst-1", Name: "late", ControlAPIURL: late.URL, Enabled: enabled,
		}); err != nil {
			t.Fatal(err)
		}
	}
	env.syncs(4)
	if got := env.configState(t, "late").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Fatalf("before: %s, want drift", got)
	}

	enable(false)
	env.syncs(3)
	enable(true)
	env.syncs(1)
	if got := env.configState(t, "late").Config.RoutesState; got != models.ConfigSyncDrift {
		t.Errorf("enabled again, it reads %s, want drift", got)
	}
}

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
	"sort"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// Configuration sync, key by key (spec v3.1 §3.7).
//
// The CP and the nodes are not read at the same instant, so a fingerprint of a
// whole listing differs on every cycle while something writes continuously,
// and confirming it over K cycles confirms a false drift. Comparing each
// resource's revision instead, and only on resources that stood still at the
// reference between two syncs, tells a change still propagating from a node
// that missed one - and says which resources differ.

// maxDiffIDs is how many differing ids a node's status lists per type: enough
// to act on, few enough for the drawer.
const maxDiffIDs = 20

// revMap is one listing of one resource type: id -> revision.
type revMap map[string]int64

// maxRevision is the highest revision a listing holds.
func (m revMap) maxRevision() int64 {
	var top int64
	for _, rev := range m {
		if rev > top {
			top = rev
		}
	}
	return top
}

// equal says two listings hold the same ids at the same revisions.
func (m revMap) equal(o revMap) bool {
	if len(m) != len(o) {
		return false
	}
	for id, rev := range m {
		if other, ok := o[id]; !ok || other != rev {
			return false
		}
	}
	return true
}

// keyDiff is how a node's listing differs from the reference.
type keyDiff struct {
	// differing are the ids the node holds otherwise than the reference -
	// missing, at another revision, or held when the reference has none -
	// sorted.
	differing []string
	// settled are those of differing that stood still at the reference
	// between its last two reads: only they can confirm a drift.
	settled []string
}

// aheadBound tells a resource written after the reference was read from one
// that was deleted.
type aheadBound struct {
	// top is the highest revision the reference lists, or was seen to delete.
	top int64
	// deleted are the resources a node held and the CP did not list at a later
	// read, at the revision the node had. Each says something of its own id
	// only: a node may have kept it from another etcd, whose revisions are
	// higher than all of this one's.
	deleted revMap
}

// isAhead says a node that holds the resource at this revision took it from a
// write the reference was read before.
func (b aheadBound) isAhead(id string, revision int64) bool {
	return revision > b.top && revision > b.deleted[id]
}

// anyAhead says a listing holds a resource that isAhead.
func (b aheadBound) anyAhead(listing revMap) bool {
	for id, revision := range listing {
		if b.isAhead(id, revision) {
			return true
		}
	}
	return false
}

// compareToReference compares a node's listing with the reference's current
// one. prev is the reference's previous read, nil before the second sync,
// when nothing is settled yet.
//
// A resource the node holds at a revision above the reference's - or holds
// when the reference has none, at a revision above anything the reference
// read - was written after the reference was read: the node is ahead, which
// is not a difference. bound is that "anything the reference read", what is
// known to be deleted included (NodePoller.aheadOf). With the top of the
// current listing, which a delete lowers, a node that missed a delete held the
// deleted resource above it and read as ahead, in sync for good.
func compareToReference(node, cur, prev revMap, bound aheadBound) keyDiff {
	var d keyDiff
	visit := func(id string) {
		nodeRev, inNode := node[id]
		curRev, inCur := cur[id]
		switch {
		case inNode && inCur && nodeRev == curRev:
			return
		case inNode && inCur && nodeRev > curRev:
			return
		case inNode && !inCur && bound.isAhead(id, nodeRev):
			return
		}
		d.differing = append(d.differing, id)
		if prev == nil {
			return
		}
		prevRev, inPrev := prev[id]
		if (inCur && inPrev && curRev == prevRev) || (!inCur && !inPrev) {
			d.settled = append(d.settled, id)
		}
	}
	for id := range cur {
		visit(id)
	}
	for id := range node {
		if _, inCur := cur[id]; !inCur {
			visit(id)
		}
	}
	sort.Strings(d.differing)
	sort.Strings(d.settled)
	return d
}

// confirmDrift advances the per-key counters of one node and type and gives
// the state: in_sync with nothing differing (the counters reset), drift once a
// settled key has differed for `confirmations` consecutive syncs, drift_pending
// otherwise. A key that stops differing, or is no longer settled, starts over.
// It returns the counters to keep and the highest of them.
func confirmDrift(prevCounts map[string]int, d keyDiff, confirmations int) (models.ConfigSyncState, map[string]int, int) {
	if len(d.differing) == 0 {
		return models.ConfigSyncInSync, nil, 0
	}
	counts := make(map[string]int, len(d.settled))
	top := 0
	for _, id := range d.settled {
		counts[id] = prevCounts[id] + 1
		if counts[id] > top {
			top = counts[id]
		}
	}
	if top >= confirmations {
		return models.ConfigSyncDrift, counts, top
	}
	return models.ConfigSyncDriftPending, counts, top
}

// groupReference is the reference when the CP cannot be read (spec v3.1
// §3.7): the listing the largest group of nodes holds alike, the one with the
// highest revision on a tie. It needs two nodes that answered; one node alone
// has nothing to be compared with.
func groupReference(listings []revMap) (revMap, bool) {
	if len(listings) < 2 {
		return nil, false
	}
	type group struct {
		listing revMap
		count   int
	}
	var groups []*group
	for _, l := range listings {
		found := false
		for _, g := range groups {
			if g.listing.equal(l) {
				g.count++
				found = true
				break
			}
		}
		if !found {
			groups = append(groups, &group{listing: l, count: 1})
		}
	}
	best := groups[0]
	for _, g := range groups[1:] {
		if g.count > best.count || (g.count == best.count && g.listing.maxRevision() > best.listing.maxRevision()) {
			best = g
		}
	}
	return best.listing, true
}

// diffSummary is what a node's status keeps of a keyDiff: the first ids and
// how many there are. The ids the reference still holds come first, so the
// first one is a resource that can be opened and tested; those it no longer
// holds (stale on the node) follow.
func diffSummary(d keyDiff, ref revMap) models.ConfigDiff {
	ids := make([]string, 0, len(d.differing))
	for _, id := range d.differing {
		if _, ok := ref[id]; ok {
			ids = append(ids, id)
		}
	}
	held := len(ids)
	for _, id := range d.differing {
		if _, ok := ref[id]; !ok {
			ids = append(ids, id)
		}
	}
	if len(ids) > maxDiffIDs {
		ids = ids[:maxDiffIDs]
	}
	return models.ConfigDiff{IDs: ids, Total: len(d.differing), Held: min(held, len(ids))}
}

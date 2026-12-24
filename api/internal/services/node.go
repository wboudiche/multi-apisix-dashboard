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
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// Error sentinels
var (
	ErrNodeNotFound      = errors.New("node not found")
	ErrNodeLimitExceeded = errors.New("node limit exceeded")
	ErrDuplicateNodeName = errors.New("duplicate node name")
	ErrDuplicateNodeURL  = errors.New("duplicate node URL")
	ErrNodeDisabled      = errors.New("node is disabled")
)

// NodeConflictError reports which stored node a uniqueness check collided
// with, so the API can name it in the response (the UI shows
// "conflicting_node" next to the duplicate_node_name / duplicate_node_url
// codes).
type NodeConflictError struct {
	Err      error
	NodeName string
}

func (e *NodeConflictError) Error() string { return e.Err.Error() }
func (e *NodeConflictError) Unwrap() error { return e.Err }

// NodeStore is the persistence surface the NodeService needs. *EtcdClient
// satisfies it; tests supply an in-memory fake, which is what lets the CRUD,
// uniqueness-under-concurrency and disabled_at transition requirements
// (spec v3.0 §8) run hermetically instead of being skipped for want of etcd.
type NodeStore interface {
	GetJSON(ctx context.Context, key string, dest interface{}) error
	PutJSON(ctx context.Context, key string, value interface{}) error
	PutJSONIfAbsent(ctx context.Context, key string, value interface{}) (bool, error)
	// UpdateJSON writes what update makes of a key's current value, which
	// nothing wrote in between (EtcdClient.UpdateJSON).
	UpdateJSON(ctx context.Context, key string, update func(current []byte) (interface{}, error)) error
	// WriteAll puts and deletes in one transaction: all of it, or none
	// (EtcdClient.WriteAll).
	WriteAll(ctx context.Context, put map[string]interface{}, del ...string) error
	List(ctx context.Context, prefix string) (map[string][]byte, error)
	Delete(ctx context.Context, key string) error
	DeletePrefix(ctx context.Context, prefix string) error
}

// NodeService manages data plane nodes
type NodeService struct {
	store NodeStore
	cfg   *config.Config
	// records is held from the reading of a node's record to its writing: the
	// poller writes to it too (SetAdminAPIVerified), and must not bring back a
	// node just deleted, nor undo an edit.
	records sync.Mutex
	// dns finds the nodes of the instances that take them from it.
	dns *DNSNodes
}

// DNS is what finds the nodes of the instances that take them from DNS.
func (s *NodeService) DNS() *DNSNodes { return s.dns }

// NewNodeService creates a new node service
func NewNodeService(etcd *EtcdClient, cfg *config.Config) *NodeService {
	return NewNodeServiceWithStore(etcd, cfg)
}

// NewNodeServiceWithStore builds a NodeService over any store — the seam the
// handler tests use to run against an in-memory fake.
func NewNodeServiceWithStore(store NodeStore, cfg *config.Config) *NodeService {
	return &NodeService{
		store: store,
		cfg:   cfg,
		dns:   NewDNSNodes(cfg),
	}
}

// nodeWriteTimeout bounds the writes of one change to a node.
const nodeWriteTimeout = 10 * time.Second

// writeContext is the context of the writes of one change to a node, which go
// on to the last when the caller leaves. Stopped halfway, they left a name and
// an address taken with no node holding them, for nobody to use again.
func writeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), nodeWriteTimeout)
}

// nodeKey returns the etcd key for a node
func nodeKey(instanceID, nodeID string) string {
	return models.KeyPrefixNodes + instanceID + "/" + nodeID
}

// nodeIndexPrefix returns the prefix of the per-instance secondary index keys
// used for transactional uniqueness. They live under the node prefix so a
// cascade delete takes them with the nodes.
func nodeIndexPrefix(instanceID string) string {
	return models.KeyPrefixNodes + instanceID + "/__idx_"
}

// nodeIndexKey returns the secondary index key for a normalized value
// (lowercased trimmed name, or normalized URL). The value is hashed so
// arbitrary URL characters cannot collide with the path structure.
func nodeIndexKey(instanceID, kind, value string) string {
	sum := sha1.Sum([]byte(value))
	return fmt.Sprintf("%s__idx_%s/%s", models.KeyPrefixNodes+instanceID+"/", kind, hex.EncodeToString(sum[:]))
}

// ListNodes returns all nodes for an instance
func (s *NodeService) ListNodes(ctx context.Context, instanceID string) ([]*models.Node, error) {
	var instance models.Instance
	if err := s.store.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance); err != nil {
		return nil, err
	}
	instance.ID = instanceID
	list, err := s.NodesOf(ctx, &instance)
	return list.Nodes, err
}

// NodesOf is the one reading of an instance's nodes: what the pages show and
// what the poller supervises are the same list.
func (s *NodeService) NodesOf(ctx context.Context, instance *models.Instance) (NodeList, error) {
	if instance.NodesFromDNS() {
		return s.dns.Nodes(ctx, instance), nil
	}
	nodes, err := s.StoredNodes(ctx, instance.ID)
	return NodeList{Nodes: nodes}, err
}

// StoredNodes returns the nodes of an instance that were entered by hand.
func (s *NodeService) StoredNodes(ctx context.Context, instanceID string) ([]*models.Node, error) {
	return listStoredNodes(ctx, s.store, instanceID)
}

// listStoredNodes returns the stored nodes of an instance, index keys excluded.
func listStoredNodes(ctx context.Context, store NodeStore, instanceID string) ([]*models.Node, error) {
	return listNodesUnder(ctx, store, models.KeyPrefixNodes+instanceID+"/")
}

func listNodesUnder(ctx context.Context, store NodeStore, prefix string) ([]*models.Node, error) {
	kvs, err := store.List(ctx, prefix)
	if err != nil {
		return nil, err
	}

	nodes := make([]*models.Node, 0, len(kvs))
	for key, data := range kvs {
		// Skip the uniqueness index entries — they are bookkeeping, not nodes.
		if strings.Contains(key, "/__idx_") {
			continue
		}
		var node models.Node
		if err := json.Unmarshal(data, &node); err != nil {
			continue
		}
		nodes = append(nodes, &node)
	}

	// Registration order, newest first (the etcd read returns a map, whose
	// iteration order is random — without the sort the nodes would reorder on
	// every read). Unknown dates last, id as the tie-break.
	sort.Slice(nodes, func(i, j int) bool {
		return nodeListLess(nodes[i], nodes[j])
	})

	return nodes, nil
}

// nodeListLess orders two nodes newest-first by creation time, unknown dates
// last, id as the tie-break.
func nodeListLess(a, b *models.Node) bool {
	az, bz := a.CreatedAt.IsZero(), b.CreatedAt.IsZero()
	if az != bz {
		return !az
	}
	if !az && !a.CreatedAt.Time().Equal(b.CreatedAt.Time()) {
		return a.CreatedAt.Time().After(b.CreatedAt.Time())
	}
	return a.ID < b.ID
}

// GetNode returns a single node by ID
func (s *NodeService) GetNode(ctx context.Context, instanceID, nodeID string) (*models.Node, error) {
	var instance models.Instance
	if err := s.store.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance); err != nil {
		return nil, err
	}
	if !instance.NodesFromDNS() {
		return s.storedNode(ctx, instanceID, nodeID)
	}
	for _, node := range s.dns.Nodes(ctx, &instance).Nodes {
		if node.ID == nodeID {
			return node, nil
		}
	}
	return nil, ErrNodeNotFound
}

// storedNode returns a node entered by hand.
func (s *NodeService) storedNode(ctx context.Context, instanceID, nodeID string) (*models.Node, error) {
	var node models.Node
	if err := s.store.GetJSON(ctx, nodeKey(instanceID, nodeID), &node); err != nil {
		return nil, err
	}

	if node.ID == "" {
		return nil, ErrNodeNotFound
	}

	// Verify the node belongs to the instance
	if node.InstanceID != instanceID {
		return nil, ErrNodeNotFound
	}

	return &node, nil
}

// reserveIndex claims a uniqueness slot in one etcd transaction. It reports
// the nodeID currently holding the slot when the claim fails, so the caller
// can raise a conflict naming that node.
func (s *NodeService) reserveIndex(ctx context.Context, instanceID, kind, value, nodeID string) (holder string, err error) {
	ok, err := s.store.PutJSONIfAbsent(ctx, nodeIndexKey(instanceID, kind, value), nodeID)
	if err != nil {
		return "", err
	}
	if ok {
		return "", nil
	}
	// The slot exists: it is a conflict unless it is our own reservation
	// (an update that re-writes the same value).
	var holderID string
	if err := s.store.GetJSON(ctx, nodeIndexKey(instanceID, kind, value), &holderID); err != nil {
		return "", err
	}
	return holderID, nil
}

// releaseIndex drops a uniqueness slot only when it is held by nodeID, so an
// update never frees another node's reservation.
func (s *NodeService) releaseIndex(ctx context.Context, instanceID, kind, value, nodeID string) error {
	var holder string
	if err := s.store.GetJSON(ctx, nodeIndexKey(instanceID, kind, value), &holder); err != nil {
		return err
	}
	if holder != nodeID {
		return nil
	}
	return s.store.Delete(ctx, nodeIndexKey(instanceID, kind, value))
}

// indexSlot is one uniqueness slot: a node's name, or its Control API address.
type indexSlot struct{ kind, value string }

// heldSlots gives the keys of those of these slots that nodeID holds, the only
// ones it gives up: another node's is never freed, as in releaseIndex.
func (s *NodeService) heldSlots(ctx context.Context, instanceID, nodeID string, slots ...indexSlot) ([]string, error) {
	var keys []string
	for _, slot := range slots {
		key := nodeIndexKey(instanceID, slot.kind, slot.value)
		var holder string
		if err := s.store.GetJSON(ctx, key, &holder); err != nil {
			return nil, err
		}
		if holder == nodeID {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// CreateNode creates a new node
func (s *NodeService) CreateNode(ctx context.Context, instanceID string, node *models.Node) error {
	// One node written at a time, as for an edit: two creates that both
	// counted the nodes before either was written both found room under the
	// limit.
	s.records.Lock()
	defer s.records.Unlock()

	// 1. Verify the instance exists
	instance, err := s.getInstance(ctx, instanceID)
	if err != nil {
		return err
	}

	if instance.NodesFromDNS() {
		return ErrNodesFromDNS
	}

	// 2. Check node count limit
	existing, err := s.StoredNodes(ctx, instanceID)
	if err != nil {
		return err
	}

	if len(existing) >= s.cfg.Node.MaxPerInstance {
		return ErrNodeLimitExceeded
	}

	if strings.TrimSpace(node.Name) == "" {
		return errors.New("node name is required")
	}
	if strings.TrimSpace(node.ControlAPIURL) == "" {
		return errors.New("node control API URL is required")
	}

	ctx, cancel := writeContext(ctx)
	defer cancel()

	// 3. Reserve the uniqueness slots in etcd transactions (spec v3.0 §4:
	// uniqueness must hold under concurrency). Name first, then URL; the URL
	// reservation is rolled back when the name one fails.
	nodeID := uuid.New().String()
	nameValue := strings.ToLower(strings.TrimSpace(node.Name))
	urlValue := NormalizeAdminAPIURL(node.ControlAPIURL)

	nameHolder, err := s.reserveIndex(ctx, instanceID, "name", nameValue, nodeID)
	if err != nil {
		return err
	}
	if nameHolder != "" {
		return s.nodeConflict(ctx, instanceID, nameHolder, ErrDuplicateNodeName)
	}

	urlHolder, err := s.reserveIndex(ctx, instanceID, "url", urlValue, nodeID)
	if err != nil {
		_ = s.releaseIndex(ctx, instanceID, "name", nameValue, nodeID)
		return err
	}
	if urlHolder != "" {
		_ = s.releaseIndex(ctx, instanceID, "name", nameValue, nodeID)
		return s.nodeConflict(ctx, instanceID, urlHolder, ErrDuplicateNodeURL)
	}

	// 4. Initialize node fields. Enabled comes from the caller resolved
	// already (the handler defaults an omitted field to true, spec v3.0 §4) —
	// an explicit false must survive.
	node.ID = nodeID
	node.InstanceID = instanceID
	now := models.NullTime(time.Now())
	node.CreatedAt = now
	node.UpdatedAt = now
	// A node created disabled is dated from its creation (spec v3.0 §3.1,
	// amended 2026-12-02): with no date, its reminder would never fire.
	node.DisabledAt = nil
	if !node.Enabled {
		disabledAt := now
		node.DisabledAt = &disabledAt
	}

	// 5. Store in etcd; on failure, free the reservations made above. The
	// record goes too: a write that was not answered may have been made.
	undo := func() {
		// Not the writes' own deadline, which may be what they failed on.
		ctx, cancel := writeContext(ctx)
		defer cancel()
		_ = s.store.Delete(ctx, nodeKey(instanceID, node.ID))
		_ = s.releaseIndex(ctx, instanceID, "name", nameValue, nodeID)
		_ = s.releaseIndex(ctx, instanceID, "url", urlValue, nodeID)
	}
	if err := s.store.PutJSON(ctx, nodeKey(instanceID, node.ID), node); err != nil {
		undo()
		return fmt.Errorf("failed to create node: %w", err)
	}

	// 6. Counted again once written. Within this backend the lock above is
	// enough: this is for a second backend on the same etcd, which the
	// deployment does not run (one replica, deploy/kubernetes) and node
	// supervision is not built for: its other writes are guarded within one
	// backend only.
	stored, err := s.StoredNodes(ctx, instanceID)
	if err != nil || len(stored) > s.cfg.Node.MaxPerInstance {
		undo()
		if err != nil {
			return fmt.Errorf("failed to create node: %w", err)
		}
		return ErrNodeLimitExceeded
	}

	// 7. A gateway that was on its own is a cluster from its first node on,
	// and stays one without any (clusters spec §3.3). Its own Admin API takes
	// the key of the server that has it. Only that is changed, on the record
	// as it is now: the whole record read above, written back, undid an edit
	// of the instance made meanwhile.
	if !instance.IsCluster(false) || givesKey(instance, node) {
		err := s.store.UpdateJSON(ctx, models.KeyPrefixInstances+instanceID, func(current []byte) (interface{}, error) {
			var fresh models.Instance
			if json.Unmarshal(current, &fresh) != nil || fresh.ID == "" {
				return nil, fmt.Errorf("instance %s not found", instanceID)
			}
			if fresh.NodesFromDNS() {
				return nil, ErrNodesFromDNS
			}
			if fresh.IsCluster(false) && !givesKey(&fresh, node) {
				return nil, nil
			}
			if !fresh.IsCluster(false) {
				fresh.NodeSource = models.NodeSourceStatic
			}
			if givesKey(&fresh, node) {
				fresh.AdminKey = node.AdminKey
			}
			return &fresh, nil
		})
		if err != nil {
			undo()
			if errors.Is(err, ErrNodesFromDNS) {
				return err
			}
			return fmt.Errorf("failed to create node: %w", err)
		}
	}

	return nil
}

// givesKey says a server has the instance's own Admin API, with another key than
// the instance holds for it: the server's is the one to use.
func givesKey(instance *models.Instance, server *models.Node) bool {
	return server.AdminKey != "" && server.AdminKey != instance.AdminKey &&
		!instance.IsControlPlaneOnly() && !instance.NodesFromDNS() &&
		sameAdminAPI(server.AdminAPIURL, instance.AdminAPIURL)
}

// giveKey has an instance hold the key of the server whose Admin API is its own.
func (s *NodeService) giveKey(ctx context.Context, instanceID string, server *models.Node) error {
	return s.store.UpdateJSON(ctx, models.KeyPrefixInstances+instanceID, func(current []byte) (interface{}, error) {
		var instance models.Instance
		if json.Unmarshal(current, &instance) != nil || instance.ID == "" {
			return nil, fmt.Errorf("instance %s not found", instanceID)
		}
		if !givesKey(&instance, server) {
			return nil, nil
		}
		instance.AdminKey = server.AdminKey
		return &instance, nil
	})
}

// ServerWithAdminAPI is the server of an instance that has this Admin API, nil
// if none does.
func (s *NodeService) ServerWithAdminAPI(ctx context.Context, instanceID, adminURL string) (*models.Node, error) {
	nodes, err := s.StoredNodes(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		if node.AdminAPIURL != "" && sameAdminAPI(node.AdminAPIURL, adminURL) {
			return node, nil
		}
	}
	return nil, nil
}

// nodeConflict reads the node holding a claimed slot to name it in the
// conflict error.
func (s *NodeService) nodeConflict(ctx context.Context, instanceID, holderID string, sentinel error) error {
	holder, err := s.storedNode(ctx, instanceID, holderID)
	name := holderID
	if err == nil && holder != nil {
		name = holder.Name
	}
	return &NodeConflictError{Err: sentinel, NodeName: name}
}

// UpdateNode updates an existing node
func (s *NodeService) UpdateNode(ctx context.Context, instanceID string, node *models.Node) error {
	s.records.Lock()
	defer s.records.Unlock()

	// Get stored node
	stored, err := s.storedNode(ctx, instanceID, node.ID)
	if err != nil {
		return err
	}

	if strings.TrimSpace(node.Name) == "" {
		return errors.New("node name is required")
	}
	if strings.TrimSpace(node.ControlAPIURL) == "" {
		return errors.New("node control API URL is required")
	}

	ctx, cancel := writeContext(ctx)
	defer cancel()

	// The new name and address are claimed first, and the old ones given up
	// only once the record is written: a refusal or a failed write leaves the
	// node holding what its record says. Given up before, a rename refused
	// for its address left the old name free while the record still had it,
	// for another node to take.
	slots := []struct {
		kind, old, new string
		conflict       error
	}{
		{"name", strings.ToLower(strings.TrimSpace(stored.Name)), strings.ToLower(strings.TrimSpace(node.Name)), ErrDuplicateNodeName},
		{"url", NormalizeAdminAPIURL(stored.ControlAPIURL), NormalizeAdminAPIURL(node.ControlAPIURL), ErrDuplicateNodeURL},
	}
	var claimed []int
	giveBack := func() {
		// Not the writes' own deadline, which may be what they failed on.
		ctx, cancel := writeContext(ctx)
		defer cancel()
		for _, i := range claimed {
			_ = s.releaseIndex(ctx, instanceID, slots[i].kind, slots[i].new, node.ID)
		}
	}
	for i, slot := range slots {
		if slot.new == slot.old {
			continue
		}
		holder, err := s.reserveIndex(ctx, instanceID, slot.kind, slot.new, node.ID)
		if err != nil {
			giveBack()
			return err
		}
		// A slot this node holds already is one an earlier edit left behind:
		// its own.
		if holder != "" && holder != node.ID {
			giveBack()
			return s.nodeConflict(ctx, instanceID, holder, slot.conflict)
		}
		claimed = append(claimed, i)
	}

	// Preserve creation date
	node.CreatedAt = stored.CreatedAt

	// Whether an Admin API was verified is the record's to say, which the
	// poller may have written since the caller read it. A new address is as
	// the caller found it.
	if node.AdminAPIURL == stored.AdminAPIURL {
		node.VerifiedAdminAPIURL, node.VerifiedAgainst = stored.VerifiedAdminAPIURL, stored.VerifiedAgainst
		if node.Enabled && !stored.Enabled {
			forgetVerification(node)
		}
	}

	// Handle enabled transitions (spec v3.0 §3.1: disabled_at is set when
	// the node goes from enabled to disabled, and cleared on the way back)
	if stored.Enabled && !node.Enabled {
		now := models.NullTime(time.Now())
		node.DisabledAt = &now
	} else if !stored.Enabled && node.Enabled {
		node.DisabledAt = nil
	} else {
		// Enabled unchanged, preserve DisabledAt
		node.DisabledAt = stored.DisabledAt
	}

	// Update timestamp
	node.UpdatedAt = models.NullTime(time.Now())
	node.InstanceID = instanceID

	// The record, and the giving up of the name and address it no longer has,
	// in one transaction. Given up after it, a slot whose release failed stayed
	// this node's, and nobody's once the node was deleted: that name or address
	// was refused to every node for good.
	var old []indexSlot
	for _, i := range claimed {
		old = append(old, indexSlot{slots[i].kind, slots[i].old})
	}
	released, err := s.heldSlots(ctx, instanceID, node.ID, old...)
	if err != nil {
		giveBack()
		return fmt.Errorf("failed to update node: %w", err)
	}
	if err := s.store.WriteAll(ctx, map[string]interface{}{nodeKey(instanceID, node.ID): node}, released...); err != nil {
		giveBack()
		return fmt.Errorf("failed to update node: %w", err)
	}
	if node.AdminKey != "" {
		// Saving the same edit again makes up for a failure here.
		if err := s.giveKey(ctx, instanceID, node); err != nil {
			return fmt.Errorf("node saved, but the cluster does not have its admin key: %w", err)
		}
	}
	return nil
}

// forgetVerification has the Admin API of a server enabled again compared with
// its cluster's before it is used: disabled, it was not read, and it may have
// been given another etcd since. The next sync does (clusters spec §4.2).
func forgetVerification(node *models.Node) { node.VerifiedAdminAPIURL, node.VerifiedAgainst = "", "" }

// SetAdminAPIVerified records whether a server's Admin API was found to hold
// the configuration of its cluster, instance as it was when they were compared.
// It does nothing when the server was deleted, or given another address, since
// adminURL was looked at.
func (s *NodeService) SetAdminAPIVerified(ctx context.Context, instance *models.Instance, nodeID, adminURL string, verified bool) error {
	s.records.Lock()
	defer s.records.Unlock()

	node, err := s.storedNode(ctx, instance.ID, nodeID)
	if errors.Is(err, ErrNodeNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if node.AdminAPIURL != adminURL {
		return nil
	}
	before := *node
	VerifyAdminAPI(instance, node, verified)
	if node.VerifiedAdminAPIURL == before.VerifiedAdminAPIURL && node.VerifiedAgainst == before.VerifiedAgainst {
		return nil
	}
	return s.store.PutJSON(ctx, nodeKey(instance.ID, nodeID), node)
}

// DropAdminAPIs takes the Admin API, and the key of it, from the nodes of a
// decoupled instance: its data planes have none. A node with none is not
// written: made at each update of such an instance, this writes only what a
// failure left.
func (s *NodeService) DropAdminAPIs(ctx context.Context, instanceID string) error {
	s.records.Lock()
	defer s.records.Unlock()

	// Once begun, it goes on to the last node even when the caller leaves: the
	// instance is saved, and a stop at the first left the others their Admin
	// API, with its key.
	ctx, cancel := writeContext(ctx)
	defer cancel()
	nodes, err := s.StoredNodes(ctx, instanceID)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		if node.AdminAPIURL == "" {
			continue
		}
		node.AdminAPIURL, node.AdminKey = "", ""
		forgetVerification(node)
		if err := s.store.PutJSON(ctx, nodeKey(instanceID, node.ID), node); err != nil {
			return err
		}
	}
	return nil
}

// CheckAdminAPIFree refuses a server an Admin API that is another instance's,
// or another server's: two instances on one configuration would have separate
// rights on it (clusters spec §4.4). nodeID is empty for a new server.
func (s *NodeService) CheckAdminAPIFree(ctx context.Context, adminURL, instanceID, nodeID string) error {
	instances, nodes, err := s.listAll(ctx)
	if err != nil {
		return err
	}
	holder := FindInstanceByAdminAPIURL(instances, adminURL, instanceID)
	if holder == nil {
		holder = serverHolding(instances, nodes, adminURL, func(n *models.Node) bool { return n.ID == nodeID })
	}
	if holder != nil {
		return &AdminAPIInUseError{InstanceName: holder.Name}
	}
	return nil
}

// CheckInstanceAdminAPIFree refuses an instance the Admin API of a server of
// another one. A standard cluster of servers entered by hand is refused another
// instance's too: its own is its first server's, which CheckAdminAPIFree would
// refuse, and the cluster would be left with none.
func (s *NodeService) CheckInstanceAdminAPIFree(ctx context.Context, instance *models.Instance) error {
	instances, nodes, err := s.listAll(ctx)
	if err != nil {
		return err
	}
	holder := serverHolding(instances, nodes, instance.AdminAPIURL, func(n *models.Node) bool { return n.InstanceID == instance.ID })
	if holder == nil && instance.HasDeclaredServers() {
		holder = FindInstanceByAdminAPIURL(instances, instance.AdminAPIURL, instance.ID)
	}
	if holder != nil {
		return &AdminAPIInUseError{InstanceName: holder.Name}
	}
	return nil
}

// listAll reads every instance and every node.
func (s *NodeService) listAll(ctx context.Context) ([]*models.Instance, []*models.Node, error) {
	kvs, err := s.store.List(ctx, models.KeyPrefixInstances)
	if err != nil {
		return nil, nil, err
	}
	var instances []*models.Instance
	for _, data := range kvs {
		var instance models.Instance
		if json.Unmarshal(data, &instance) == nil {
			instances = append(instances, &instance)
		}
	}
	nodes, err := listNodesUnder(ctx, s.store, models.KeyPrefixNodes)
	return instances, nodes, err
}

// DisableNode disables a node
func (s *NodeService) DisableNode(ctx context.Context, instanceID, nodeID string) error {
	s.records.Lock()
	defer s.records.Unlock()

	node, err := s.storedNode(ctx, instanceID, nodeID)
	if err != nil {
		return err
	}

	node.Enabled = false
	now := models.NullTime(time.Now())
	node.DisabledAt = &now
	node.UpdatedAt = now

	return s.store.PutJSON(ctx, nodeKey(instanceID, nodeID), node)
}

// EnableNode enables a node
func (s *NodeService) EnableNode(ctx context.Context, instanceID, nodeID string) error {
	s.records.Lock()
	defer s.records.Unlock()

	node, err := s.storedNode(ctx, instanceID, nodeID)
	if err != nil {
		return err
	}

	if !node.Enabled {
		forgetVerification(node)
	}
	node.Enabled = true
	node.DisabledAt = nil
	node.UpdatedAt = models.NullTime(time.Now())

	return s.store.PutJSON(ctx, nodeKey(instanceID, nodeID), node)
}

// DeleteNode deletes a node
func (s *NodeService) DeleteNode(ctx context.Context, instanceID, nodeID string) error {
	s.records.Lock()
	defer s.records.Unlock()

	// Verify node exists and belongs to instance
	node, err := s.storedNode(ctx, instanceID, nodeID)
	if err != nil {
		return err
	}

	ctx, cancel := writeContext(ctx)
	defer cancel()
	// The record and the slots of its name and address go in one transaction,
	// and a delete that fails leaves the node, to be deleted again. Given up
	// after the record, a slot whose release failed was held by a node that
	// was gone: its name and address were refused to every node for good.
	slots, err := s.heldSlots(ctx, instanceID, nodeID,
		indexSlot{"name", strings.ToLower(strings.TrimSpace(node.Name))},
		indexSlot{"url", NormalizeAdminAPIURL(node.ControlAPIURL)})
	if err != nil {
		return err
	}
	return s.store.WriteAll(ctx, nil, append([]string{nodeKey(instanceID, nodeID)}, slots...)...)
}

// CascadeDeleteNodes deletes all nodes for an instance — the uniqueness index
// keys live under the same prefix, so one prefix delete takes both.
func (s *NodeService) CascadeDeleteNodes(ctx context.Context, instanceID string) error {
	// Not while a node's record is read to be written again: it would be back.
	s.records.Lock()
	defer s.records.Unlock()
	// Made even when the caller leaves: the instance is saved or deleted
	// already, and does not have these nodes any more.
	ctx, cancel := writeContext(ctx)
	defer cancel()
	return s.store.DeletePrefix(ctx, models.KeyPrefixNodes+instanceID+"/")
}

// NodeTestResult contains the result of a node connection test
type NodeTestResult struct {
	Reachable  bool   `json:"reachable"`
	StatusCode int    `json:"status_code,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// TestNodeConnection tests connectivity to a node's Control API (spec v3.0 §5.2:
// the test probes control_api_url, never the gateway, which is optional).
func (s *NodeService) TestNodeConnection(ctx context.Context, node *models.Node, guard NodeGuard) (*NodeTestResult, error) {
	if !node.Enabled {
		return nil, ErrNodeDisabled
	}

	start := time.Now()

	// The Control API is the mandatory channel of a node
	if node.ControlAPIURL == "" {
		return &NodeTestResult{
			Reachable:  false,
			DurationMs: 0,
			Error:      "node has no control API URL configured",
		}, nil
	}

	// Build HTTP client with security guard
	client := nodeClient(guard, node)

	// Probe the fixed Control API healthcheck path (paths are rebuilt, never
	// taken from user input — spec v3.0 §5.4)
	testURL, err := NodeEndpoint(node.ControlAPIURL, "/v1/healthcheck")
	if err != nil {
		return &NodeTestResult{
			Reachable:  false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      err.Error(),
		}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		return &NodeTestResult{
			Reachable:  false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      fmt.Sprintf("failed to create request: %v", err),
		}, nil
	}

	resp, err := client.Do(req)
	duration := time.Since(start).Milliseconds()

	if err != nil {
		return &NodeTestResult{
			Reachable:  false,
			DurationMs: duration,
			Error:      err.Error(),
		}, nil
	}
	defer resp.Body.Close()

	// Spec v3.0 §3.3: reachable means the Control API answers 2xx.
	reachable := resp.StatusCode >= 200 && resp.StatusCode < 300

	// Read limited response body
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	result := &NodeTestResult{
		Reachable:  reachable,
		StatusCode: resp.StatusCode,
		DurationMs: duration,
	}
	if !reachable {
		// Something answers there that is not a Control API, usually the
		// gateway port given in its place: say so, not just that it failed.
		result.Error = fmt.Sprintf("%s answered HTTP %d", testURL, resp.StatusCode)
	}
	return result, nil
}

// getInstance is a helper to fetch an instance
func (s *NodeService) getInstance(ctx context.Context, instanceID string) (*models.Instance, error) {
	var instance models.Instance
	if err := s.store.GetJSON(ctx, models.KeyPrefixInstances+instanceID, &instance); err != nil {
		return nil, err
	}

	if instance.ID == "" {
		return nil, fmt.Errorf("instance %s not found", instanceID)
	}

	return &instance, nil
}

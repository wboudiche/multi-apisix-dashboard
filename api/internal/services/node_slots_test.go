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
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

var errNotAnswered = errors.New("etcdserver: request timed out")

// failingDeletes is a memStore whose requests that delete a key holding match
// are not answered while it is down. A transaction is one request: nothing of
// it is made.
type failingDeletes struct {
	*memStore
	match string
	down  atomic.Bool
}

func (f *failingDeletes) fails(key string) bool {
	return f.down.Load() && strings.Contains(key, f.match)
}

func (f *failingDeletes) Delete(ctx context.Context, key string) error {
	if f.fails(key) {
		return errNotAnswered
	}
	return f.memStore.Delete(ctx, key)
}

func (f *failingDeletes) WriteAll(ctx context.Context, put map[string]interface{}, del ...string) error {
	for _, key := range del {
		if f.fails(key) {
			return errNotAnswered
		}
	}
	return f.memStore.WriteAll(ctx, put, del...)
}

// TestDeleteNode_FreesItsNameAndAddress: a delete whose release of the node's
// name and address fails is not half made. It used to answer success with the
// record gone and both slots still held, and every later node with that name
// or address was refused as a duplicate of a node that no longer existed.
func TestDeleteNode_FreesItsNameAndAddress(t *testing.T) {
	svc, mem, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 10)
	store := &failingDeletes{memStore: mem, match: "/__idx_"}
	svc.store = store
	ctx := context.Background()

	node := &models.Node{Name: "dp-1", ControlAPIURL: "http://dp-1:9090", Enabled: true}
	if err := svc.CreateNode(ctx, instanceID, node); err != nil {
		t.Fatal(err)
	}

	store.down.Store(true)
	err := svc.DeleteNode(ctx, instanceID, node.ID)
	store.down.Store(false)
	if err != nil {
		// Not made, so the node is still there, to be deleted again.
		if _, getErr := svc.storedNode(ctx, instanceID, node.ID); getErr != nil {
			t.Fatalf("the delete failed (%v) and left the node half gone: %v", err, getErr)
		}
		if err := svc.DeleteNode(ctx, instanceID, node.ID); err != nil {
			t.Fatalf("deleted again once etcd answers: %v", err)
		}
	}

	again := &models.Node{Name: "dp-1", ControlAPIURL: "http://dp-1:9090", Enabled: true}
	if err := svc.CreateNode(ctx, instanceID, again); err != nil {
		t.Fatalf("the name and address of the deleted node are not free: %v", err)
	}
}

// TestUpdateNode_GivesUpItsOldName: a rename whose giving up of the old name
// fails is not half made. It used to keep the record renamed and the old name
// held by the node, which nothing gave up when the node was deleted: that name
// was then refused to every node for good.
func TestUpdateNode_GivesUpItsOldName(t *testing.T) {
	svc, mem, instanceID := newNodeTestService(t, models.InstanceTypeDecoupled, 10)
	ctx := context.Background()
	node := &models.Node{Name: "dp-1", ControlAPIURL: "http://dp-1:9090", Enabled: true}
	if err := svc.CreateNode(ctx, instanceID, node); err != nil {
		t.Fatal(err)
	}
	// Only the request that gives up the old name is not answered.
	store := &failingDeletes{memStore: mem, match: nodeIndexKey(instanceID, "name", "dp-1")}
	svc.store = store

	rename := func() error {
		stored, err := svc.storedNode(ctx, instanceID, node.ID)
		if err != nil {
			return err
		}
		stored.Name = "dp-2"
		return svc.UpdateNode(ctx, instanceID, stored)
	}
	store.down.Store(true)
	err := rename()
	store.down.Store(false)
	if err != nil {
		// Not made, so the node still has its old name, to be renamed again.
		stored, getErr := svc.storedNode(ctx, instanceID, node.ID)
		if getErr != nil || stored.Name != "dp-1" {
			t.Fatalf("the rename failed (%v) and left the node half renamed: %+v, %v", err, stored, getErr)
		}
		if err := rename(); err != nil {
			t.Fatalf("renamed again once etcd answers: %v", err)
		}
	}
	if err := svc.DeleteNode(ctx, instanceID, node.ID); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"dp-1", "dp-2"} {
		next := &models.Node{Name: name, ControlAPIURL: "http://" + name + "-next:9090", Enabled: true}
		if err := svc.CreateNode(ctx, instanceID, next); err != nil {
			t.Errorf("the name %q of the deleted node is not free: %v", name, err)
		}
	}
}

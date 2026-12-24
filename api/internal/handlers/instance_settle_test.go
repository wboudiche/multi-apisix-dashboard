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

package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

var errNodesNotWritten = errors.New("etcdserver: request timed out")

// nodesDown is an in-memory store that writes no node while down is set, as
// etcd does when it stops answering between an instance's write and its nodes'.
type nodesDown struct {
	*fakeInstanceStore
	down atomic.Bool
}

func (s *nodesDown) refuses(key string) bool {
	return s.down.Load() && strings.HasPrefix(key, models.KeyPrefixNodes)
}

func (s *nodesDown) PutJSON(ctx context.Context, key string, value interface{}) error {
	if s.refuses(key) {
		return errNodesNotWritten
	}
	return s.fakeInstanceStore.PutJSON(ctx, key, value)
}

func (s *nodesDown) PutJSONIfAbsent(ctx context.Context, key string, value interface{}) (bool, error) {
	if s.refuses(key) {
		return false, errNodesNotWritten
	}
	return s.fakeInstanceStore.PutJSONIfAbsent(ctx, key, value)
}

func (s *nodesDown) UpdateJSON(ctx context.Context, key string, update func(current []byte) (interface{}, error)) error {
	if s.refuses(key) {
		return errNodesNotWritten
	}
	return s.fakeInstanceStore.UpdateJSON(ctx, key, update)
}

func (s *nodesDown) WriteAll(ctx context.Context, put map[string]interface{}, del ...string) error {
	for key := range put {
		if s.refuses(key) {
			return errNodesNotWritten
		}
	}
	for _, key := range del {
		if s.refuses(key) {
			return errNodesNotWritten
		}
	}
	return s.fakeInstanceStore.WriteAll(ctx, put, del...)
}

func (s *nodesDown) Delete(ctx context.Context, key string) error {
	if s.refuses(key) {
		return errNodesNotWritten
	}
	return s.fakeInstanceStore.Delete(ctx, key)
}

func (s *nodesDown) DeletePrefix(ctx context.Context, prefix string) error {
	if s.refuses(prefix) {
		return errNodesNotWritten
	}
	return s.fakeInstanceStore.DeletePrefix(ctx, prefix)
}

// updateInstance runs an instance update as the super admin.
func updateInstance(t *testing.T, h *InstanceHandler, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/instances/"+id, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(middleware.RoleKey, models.RoleSuperAdmin)
	c.Params = gin.Params{{Key: "id", Value: id}}
	h.UpdateInstance(c)
	return rec
}

// newSettleTest is a standard cluster of two servers, s2 verified, over a store
// whose writes to nodes can be refused. Nothing answers at its addresses: an
// update tests the Admin API it ends with.
func newSettleTest(t *testing.T) (*InstanceHandler, *nodesDown) {
	t.Helper()
	const own, other = "http://127.0.0.1:1", "http://127.0.0.1:2"
	store := &nodesDown{fakeInstanceStore: newFakeInstanceStore()}
	instance := &models.Instance{
		ID: "i", Name: "c1", Type: models.InstanceTypeStandard, NodeSource: models.NodeSourceStatic,
		AdminAPIURL: own, AdminKey: "k1",
	}
	s1 := &models.Node{ID: "n1", InstanceID: "i", Name: "s1", Enabled: true, ControlAPIURL: "http://127.0.0.1:4", AdminAPIURL: own, AdminKey: "k1"}
	s2 := &models.Node{ID: "n2", InstanceID: "i", Name: "s2", Enabled: true, ControlAPIURL: "http://127.0.0.1:5", AdminAPIURL: other, AdminKey: "k2"}
	services.VerifyAdminAPI(instance, s2, true)
	for key, record := range map[string]any{
		models.KeyPrefixInstances + "i": instance,
		models.KeyPrefixNodes + "i/n1":  s1,
		models.KeyPrefixNodes + "i/n2":  s2,
	} {
		if err := store.PutJSON(context.Background(), key, record); err != nil {
			t.Fatal(err)
		}
	}
	nodeService := services.NewNodeServiceWithStore(store, &config.Config{})
	return &InstanceHandler{
		instanceService: services.NewInstanceServiceWithStore(store, nodeService),
		nodeService:     nodeService,
	}, store
}

// TestUpdateInstance_AnotherAdminAPI: a cluster given another Admin API is not
// configured any more through the servers verified against the last one. No
// write to them is needed for it, so none can fail and leave them verified.
func TestUpdateInstance_AnotherAdminAPI(t *testing.T) {
	ctx := context.Background()
	h, store := newSettleTest(t)
	verified := func() bool {
		t.Helper()
		instance, err := h.instanceService.GetInstance(ctx, "i")
		if err != nil {
			t.Fatal(err)
		}
		s2, err := h.nodeService.GetNode(ctx, "i", "n2")
		if err != nil {
			t.Fatal(err)
		}
		return services.AdminAPIVerified(instance, s2)
	}
	store.down.Store(true)
	if rec := updateInstance(t, h, "i", `{"description":"edited"}`); rec.Code != http.StatusOK || !verified() {
		t.Fatalf("an edit of something else keeps the servers verified: %d %s", rec.Code, rec.Body)
	}
	if rec := updateInstance(t, h, "i", `{"admin_api_url":"http://127.0.0.1:3","admin_key":"k3"}`); rec.Code != http.StatusOK {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if verified() {
		t.Error("s2 is still verified, against the Admin API the cluster left")
	}
}

// TestUpdateInstance_SameRequestFinishesTheNodes: etcd stops answering for the
// writes to the nodes that go with an update of their instance. The update
// says so, and the same request made again finishes them. Compared with the
// saved instance, the request made again found nothing to change, and the
// nodes of a decoupled cluster kept an Admin API and its key.
func TestUpdateInstance_SameRequestFinishesTheNodes(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		left       int
	}{
		{"made decoupled", `{"type":"decoupled"}`, 2},
		{"nodes dropped", `{"node_source":"none","drop_static_nodes":true}`, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, store := newSettleTest(t)
			store.down.Store(true)
			if rec := updateInstance(t, h, "i", tt.body); rec.Code != http.StatusInternalServerError {
				t.Fatalf("the nodes were not written, and the update answered %d %s", rec.Code, rec.Body)
			}
			store.down.Store(false)
			if rec := updateInstance(t, h, "i", tt.body); rec.Code != http.StatusOK {
				t.Fatalf("made again: %d %s", rec.Code, rec.Body)
			}

			nodes, err := h.nodeService.StoredNodes(context.Background(), "i")
			if err != nil {
				t.Fatal(err)
			}
			if len(nodes) != tt.left {
				t.Errorf("%d nodes, want %d", len(nodes), tt.left)
			}
			for _, n := range nodes {
				if n.AdminAPIURL != "" || n.AdminKey != "" || n.VerifiedAdminAPIURL != "" {
					t.Errorf("%s: a node of a decoupled cluster has no Admin API: %+v", n.Name, n)
				}
			}
		})
	}
}

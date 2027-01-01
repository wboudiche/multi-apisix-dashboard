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
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

// newGroupingTest is the settings and the instances over one store, with a
// department, a region and one instance that is in neither.
func newGroupingTest(t *testing.T) (*SettingsHandler, *InstanceHandler, models.InstanceGrouping) {
	t.Helper()
	store := newFakeInstanceStore()
	nodes := services.NewNodeServiceWithStore(store, &config.Config{})
	instances := services.NewInstanceServiceWithStore(store, nodes)
	grouping := services.NewInstanceGroupingService(store, instances)
	// Written before there were groups. Nothing answers at its address.
	if err := store.PutJSON(context.Background(), models.KeyPrefixInstances+"i", map[string]any{
		"id": "i", "name": "old", "type": "standard", "admin_api_url": "http://127.0.0.1:1", "admin_key": "k",
	}); err != nil {
		t.Fatal(err)
	}
	g, err := grouping.Save(context.Background(), models.InstanceGrouping{
		Mode:        models.GroupingModeDepartment,
		Departments: []models.InstanceGroup{{Name: "Payments"}, {Name: "Retail"}},
		Regions:     []models.InstanceGroup{{Name: "Europe West"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return NewSettingsHandler(nil, grouping),
		&InstanceHandler{instanceService: instances, nodeService: nodes, groupingService: grouping},
		g
}

func call(t *testing.T, role, method, body string, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(middleware.RoleKey, role)
	handler(c)
	return rec
}

func asJSON(t *testing.T, value any) string {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstanceGrouping_WhoMayReadAndWrite(t *testing.T) {
	settings, _, g := newGroupingTest(t)
	body := asJSON(t, g)
	for _, role := range []string{models.RoleViewer, models.RoleDeveloper, models.RoleInstanceAdmin} {
		if rec := call(t, role, http.MethodGet, "", settings.GetInstanceGrouping); rec.Code != http.StatusOK || rec.Body.String() != body {
			t.Errorf("%s reads it: %d %s", role, rec.Code, rec.Body)
		}
		if rec := call(t, role, http.MethodPut, body, settings.UpdateInstanceGrouping); rec.Code != http.StatusForbidden {
			t.Errorf("%s does not write it: %d", role, rec.Code)
		}
	}
	if rec := call(t, models.RoleSuperAdmin, http.MethodPut, body, settings.UpdateInstanceGrouping); rec.Code != http.StatusOK {
		t.Errorf("the super admin writes it: %d %s", rec.Code, rec.Body)
	}
}

func TestUpdateInstanceGrouping_Refusals(t *testing.T) {
	settings, instances, g := newGroupingTest(t)
	if rec := updateInstance(t, instances, "i", asJSON(t, gin.H{"department_id": g.Departments[0].ID})); rec.Code != http.StatusOK {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	type refusal struct {
		Code      string   `json:"code"`
		Mode      string   `json:"mode"`
		Name      string   `json:"name"`
		Limit     int      `json:"limit"`
		Instances []string `json:"instances"`
	}
	for _, tt := range []struct {
		name   string
		change func(*models.InstanceGrouping)
		status int
		want   refusal
	}{
		{"in use", func(g *models.InstanceGrouping) { g.Departments = g.Departments[1:] }, http.StatusConflict,
			refusal{Code: "group_in_use", Mode: "department", Name: "Payments", Instances: []string{"old"}}},
		{"changed since", func(g *models.InstanceGrouping) { g.Revision-- }, http.StatusConflict,
			refusal{Code: "grouping_changed"}},
		{"too long", func(g *models.InstanceGrouping) { g.Regions[0].Name = strings.Repeat("r", 65) }, http.StatusUnprocessableEntity,
			refusal{Code: "group_name_too_long", Mode: "region", Name: strings.Repeat("r", 65), Limit: 64}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sent := g
			sent.Departments, sent.Regions = slices.Clone(g.Departments), slices.Clone(g.Regions)
			tt.change(&sent)
			rec := call(t, models.RoleSuperAdmin, http.MethodPut, asJSON(t, sent), settings.UpdateInstanceGrouping)
			var got refusal
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tt.status || asJSON(t, got) != asJSON(t, tt.want) {
				t.Errorf("got %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestUpdateInstanceGrouping_BothListsAreRequired(t *testing.T) {
	settings, _, g := newGroupingTest(t)
	groups := asJSON(t, g.Departments)
	put := func(lists string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"mode":"region","revision":%d%s}`, g.Revision, lists)
		return call(t, models.RoleSuperAdmin, http.MethodPut, body, settings.UpdateInstanceGrouping)
	}
	for _, lists := range []string{
		"",
		`,"departments":` + groups,
		`,"regions":[]`,
		`,"departments":` + groups + `,"regions":null`,
	} {
		if rec := put(lists); rec.Code != http.StatusBadRequest {
			t.Errorf("%q: got %d %s", lists, rec.Code, rec.Body)
		}
	}
	if rec := call(t, models.RoleSuperAdmin, http.MethodGet, "", settings.GetInstanceGrouping); rec.Body.String() != asJSON(t, g) {
		t.Errorf("a refused body changed the groups: %s", rec.Body)
	}
	// An empty list is one that was sent: its groups are to go.
	if rec := put(`,"departments":[],"regions":[]`); rec.Code != http.StatusOK {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestInstanceGroups(t *testing.T) {
	settings, h, g := newGroupingTest(t)
	department, other, region := g.Departments[0].ID, g.Departments[1].ID, g.Regions[0].ID
	held := func() [3]string {
		t.Helper()
		instance, err := h.instanceService.GetInstance(context.Background(), "i")
		if err != nil {
			t.Fatal(err)
		}
		return [3]string{instance.DepartmentID, instance.RegionID, instance.City}
	}
	update := func(body gin.H, status int, want [3]string) {
		t.Helper()
		if rec := updateInstance(t, h, "i", asJSON(t, body)); rec.Code != status {
			t.Fatalf("%v: got %d %s", body, rec.Code, rec.Body)
		}
		if got := held(); got != want {
			t.Errorf("%v: holds %q, want %q", body, got, want)
		}
	}

	update(gin.H{"description": "edited"}, http.StatusOK, [3]string{})
	update(gin.H{"department_id": department}, http.StatusOK, [3]string{department})
	update(gin.H{"region_id": region, "city": " Casablanca "}, http.StatusOK, [3]string{department, region, "Casablanca"})
	// What is not sent stays: the form sends the fields of the mode chosen.
	update(gin.H{"department_id": other}, http.StatusOK, [3]string{other, region, "Casablanca"})
	// A region is no department, and neither is what nobody gave.
	update(gin.H{"department_id": region}, http.StatusBadRequest, [3]string{other, region, "Casablanca"})
	update(gin.H{"region_id": "forged"}, http.StatusBadRequest, [3]string{other, region, "Casablanca"})
	update(gin.H{"city": strings.Repeat("c", 65)}, http.StatusBadRequest, [3]string{other, region, "Casablanca"})
	update(gin.H{"department_id": "", "region_id": "", "city": ""}, http.StatusOK, [3]string{})

	// In a group that is no more, it can still be edited.
	if err := h.instanceService.UpdateInstance(context.Background(), &models.Instance{
		ID: "i", Name: "old", AdminAPIURL: "http://127.0.0.1:1", DepartmentID: "gone",
	}); err != nil {
		t.Fatal(err)
	}
	update(gin.H{"department_id": "gone", "description": "x"}, http.StatusOK, [3]string{"gone"})

	create := func(name string, groups gin.H) *httptest.ResponseRecorder {
		groups["name"], groups["admin_api_url"], groups["admin_key"] = name, "http://127.0.0.1:2", "k"
		return call(t, models.RoleSuperAdmin, http.MethodPost, asJSON(t, groups), h.CreateInstance)
	}
	if rec := create("refused", gin.H{"department_id": "forged"}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"unknown_group"`) {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
	rec := create("new", gin.H{"department_id": department})
	var created models.Instance
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if created.DepartmentID != department {
		t.Errorf("created in %q", created.DepartmentID)
	}

	// It now holds the group.
	g.Departments = g.Departments[1:]
	if rec := call(t, models.RoleSuperAdmin, http.MethodPut, asJSON(t, g), settings.UpdateInstanceGrouping); rec.Code != http.StatusConflict {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

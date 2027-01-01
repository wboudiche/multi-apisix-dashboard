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
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// instancesIn is the instances a grouping is checked against.
type instancesIn []*models.Instance

func (i *instancesIn) ListInstances(context.Context) ([]*models.Instance, error) { return *i, nil }

func newGroupingTest() (*InstanceGroupingService, *instancesIn) {
	instances := &instancesIn{}
	return NewInstanceGroupingService(newMemStore(), instances), instances
}

func groups(names ...string) []models.InstanceGroup {
	out := make([]models.InstanceGroup, len(names))
	for i, name := range names {
		out[i].Name = name
	}
	return out
}

func namesOf(groups []models.InstanceGroup) []string {
	out := make([]string, len(groups))
	for i, group := range groups {
		out[i] = group.Name
	}
	return out
}

func mustSave(t *testing.T, s *InstanceGroupingService, g models.InstanceGrouping) models.InstanceGrouping {
	t.Helper()
	saved, err := s.Save(context.Background(), g)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	loaded, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Mode != saved.Mode || loaded.Revision != saved.Revision ||
		!slices.Equal(loaded.Departments, saved.Departments) || !slices.Equal(loaded.Regions, saved.Regions) {
		t.Fatalf("stored %+v, answered %+v", loaded, saved)
	}
	return saved
}

func refusal(t *testing.T, s *InstanceGroupingService, g models.InstanceGrouping) *GroupingError {
	t.Helper()
	before, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Save(context.Background(), g)
	var refused *GroupingError
	if !errors.As(err, &refused) {
		t.Fatalf("got %v, want a refusal", err)
	}
	after, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision {
		t.Error("refused, and saved all the same")
	}
	return refused
}

func TestInstanceGrouping_ByDepartmentWithNoGroupAtFirst(t *testing.T) {
	s, _ := newGroupingTest()
	g, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Lists and not null: the screens read their length.
	if g.Mode != models.GroupingModeDepartment || g.Departments == nil || g.Regions == nil || g.Revision != 0 {
		t.Errorf("got %+v", g)
	}
}

func TestInstanceGrouping_KeepsIdsAndOrder(t *testing.T) {
	s, _ := newGroupingTest()
	first := mustSave(t, s, models.InstanceGrouping{
		Mode:        models.GroupingModeDepartment,
		Departments: groups("  Payments ", "Retail"),
		// The same name in the other list is another group.
		Regions: groups("Retail"),
	})
	if got := namesOf(first.Departments); !slices.Equal(got, []string{"Payments", "Retail"}) {
		t.Errorf("names %q, want them trimmed", got)
	}
	payments, retail := first.Departments[0], first.Departments[1]
	if payments.ID == "" || payments.ID == retail.ID || retail.ID == first.Regions[0].ID {
		t.Errorf("each group has an id of its own: %+v", first)
	}

	retail.Name = "Shops"
	next := first
	next.Departments = []models.InstanceGroup{retail, payments}
	second := mustSave(t, s, next)
	if got := namesOf(second.Departments); !slices.Equal(got, []string{"Shops", "Payments"}) {
		t.Errorf("order %q", got)
	}
	if second.Departments[0].ID != retail.ID {
		t.Error("a renamed group is the same group")
	}
}

func TestInstanceGrouping_OneDefaultInEachList(t *testing.T) {
	s, _ := newGroupingTest()
	defaults := func(groups []models.InstanceGroup) (names []string) {
		for _, group := range groups {
			if group.Default {
				names = append(names, group.Name)
			}
		}
		return names
	}
	g := mustSave(t, s, models.InstanceGrouping{
		Mode: models.GroupingModeDepartment, Departments: groups("a", "b", "c"), Regions: groups("r"),
	})
	if got := defaults(g.Departments); !slices.Equal(got, []string{"a"}) {
		t.Errorf("the first one is the default when none is: %q", got)
	}
	if got := defaults(g.Regions); !slices.Equal(got, []string{"r"}) {
		t.Errorf("regions: %q", got)
	}

	// One just added can be it, though it has no id yet.
	g.Departments[0].Default = false
	g.Departments = append(g.Departments, models.InstanceGroup{Name: "d", Default: true})
	g = mustSave(t, s, g)
	if got := defaults(g.Departments); !slices.Equal(got, []string{"d"}) {
		t.Errorf("got %q", got)
	}

	// Deleted, it leaves its place to the first.
	g.Departments = g.Departments[:3]
	g = mustSave(t, s, g)
	if got := defaults(g.Departments); !slices.Equal(got, []string{"a"}) {
		t.Errorf("after its deletion: %q", got)
	}

	for i := range g.Departments {
		g.Departments[i].Default = true
	}
	g = mustSave(t, s, g)
	if got := defaults(g.Departments); !slices.Equal(got, []string{"a"}) {
		t.Errorf("never two: %q", got)
	}
}

func TestInstanceGrouping_ChangingModeLosesNothing(t *testing.T) {
	s, instances := newGroupingTest()
	first := mustSave(t, s, models.InstanceGrouping{
		Mode: models.GroupingModeDepartment, Departments: groups("Payments"), Regions: groups("Europe West"),
	})
	*instances = instancesIn{{ID: "i", Name: "pay", DepartmentID: first.Departments[0].ID}}

	next := first
	next.Mode = models.GroupingModeRegion
	second := mustSave(t, s, next)
	second.Mode = models.GroupingModeDepartment
	third := mustSave(t, s, second)
	if !slices.Equal(third.Departments, first.Departments) || !slices.Equal(third.Regions, first.Regions) {
		t.Errorf("got %+v, want %+v", third, first)
	}
}

func TestInstanceGrouping_Refusals(t *testing.T) {
	long := strings.Repeat("é", maxGroupNameLength)
	many := make([]string, maxGroupsPerList+1)
	for i := range many {
		many[i] = strings.Repeat("x", i%60+1) + string(rune('a'+i/60))
	}
	department := func(names ...string) models.InstanceGrouping {
		return models.InstanceGrouping{Mode: models.GroupingModeDepartment, Departments: groups(names...)}
	}
	for _, tt := range []struct {
		name string
		sent models.InstanceGrouping
		code string
		mode string
	}{
		{"no mode", models.InstanceGrouping{}, GroupingCodeInvalidMode, ""},
		{"another mode", models.InstanceGrouping{Mode: "city"}, GroupingCodeInvalidMode, ""},
		{"blank name", department("a", "  "), GroupingCodeNameRequired, models.GroupingModeDepartment},
		{"name too long", department(long + "é"), GroupingCodeNameTooLong, models.GroupingModeDepartment},
		{"same name but for case and spaces", department("Payments", " payments "), GroupingCodeNameDuplicate, models.GroupingModeDepartment},
		{"too many", department(many...), GroupingCodeTooMany, models.GroupingModeDepartment},
		{"an id nobody gave", models.InstanceGrouping{
			Mode: models.GroupingModeRegion, Regions: []models.InstanceGroup{{ID: "forged", Name: "a"}},
		}, GroupingCodeUnknownGroup, models.GroupingModeRegion},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := newGroupingTest()
			if got := refusal(t, s, tt.sent); got.Code != tt.code || got.Mode != tt.mode {
				t.Errorf("got %q about %q, want %q about %q", got.Code, got.Mode, tt.code, tt.mode)
			}
		})
	}

	t.Run("the longest name is counted in characters", func(t *testing.T) {
		s, _ := newGroupingTest()
		mustSave(t, s, department(long))
	})
	t.Run("the same id twice", func(t *testing.T) {
		s, _ := newGroupingTest()
		g := mustSave(t, s, department("a"))
		g.Departments = append(g.Departments, models.InstanceGroup{ID: g.Departments[0].ID, Name: "b"})
		if got := refusal(t, s, g); got.Code != GroupingCodeUnknownGroup {
			t.Errorf("got %q", got.Code)
		}
	})
}

func TestInstanceGrouping_KeepsAGroupInUse(t *testing.T) {
	s, instances := newGroupingTest()
	g := mustSave(t, s, models.InstanceGrouping{
		Mode: models.GroupingModeDepartment, Departments: groups("Payments", "Retail"), Regions: groups("Europe West"),
	})
	payments, europe := g.Departments[0], g.Regions[0]
	*instances = instancesIn{
		{ID: "i1", Name: "pay-casa", DepartmentID: payments.ID},
		{ID: "i2", Name: "pay-paris", DepartmentID: payments.ID, RegionID: europe.ID},
		// In a group that is no more: it holds no other.
		{ID: "i3", Name: "old", DepartmentID: "gone"},
	}

	without := g
	without.Departments = g.Departments[1:]
	refused := refusal(t, s, without)
	if refused.Code != GroupingCodeInUse || refused.Name != "Payments" || !slices.Equal(refused.Instances, []string{"pay-casa", "pay-paris"}) {
		t.Errorf("got %+v", refused)
	}

	// The list that is not shown is held to the same.
	without = g
	without.Regions = nil
	if refused = refusal(t, s, without); refused.Code != GroupingCodeInUse || refused.Mode != models.GroupingModeRegion {
		t.Errorf("got %+v", refused)
	}

	without = g
	without.Departments = g.Departments[:1]
	if got := namesOf(mustSave(t, s, without).Departments); !slices.Equal(got, []string{"Payments"}) {
		t.Errorf("a group with no instance can go: %q", got)
	}
}

// Two admins save what each read at the same time: one is told that the groups
// were changed, and what the other did stays.
func TestInstanceGrouping_NeverUndoesAnotherSave(t *testing.T) {
	s, _ := newGroupingTest()
	const admins = 8
	var wg sync.WaitGroup
	errs := make([]error, admins)
	for i := range admins {
		wg.Go(func() {
			_, errs[i] = s.Save(context.Background(), models.InstanceGrouping{
				Mode: models.GroupingModeDepartment, Departments: groups(string(rune('a' + i))),
			})
		})
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		var refused *GroupingError
		switch {
		case err == nil:
			saved++
		case !errors.As(err, &refused) || refused.Code != GroupingCodeChanged:
			t.Errorf("got %v", err)
		}
	}
	if saved != 1 {
		t.Errorf("%d saves went through, want 1", saved)
	}
}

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
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

const (
	maxGroupNameLength = 64
	maxGroupsPerList   = 100
	// MaxCityLength is how long an instance's city may be, in characters.
	MaxCityLength = 64
)

// Why a grouping is refused. The screens say it in the reader's language from
// the code.
const (
	GroupingCodeInvalidMode   = "invalid_grouping_mode"
	GroupingCodeNameRequired  = "group_name_required"
	GroupingCodeNameTooLong   = "group_name_too_long"
	GroupingCodeNameDuplicate = "group_name_duplicate"
	GroupingCodeTooMany       = "too_many_groups"
	GroupingCodeUnknownGroup  = "unknown_group"
	GroupingCodeInUse         = "group_in_use"
	GroupingCodeChanged       = "grouping_changed"
)

// GroupingError is a grouping that cannot be saved as it was sent.
type GroupingError struct {
	Code string
	// Mode is the list it is about, a GroupingMode* constant, empty when it is
	// about none.
	Mode string
	// Name is the group's.
	Name string
	// Limit is the bound crossed, 0 when there is none.
	Limit int
	// Instances are the names of those still in a group to be deleted.
	Instances []string
}

func (e *GroupingError) Error() string {
	switch e.Code {
	case GroupingCodeInvalidMode:
		return "mode must be department or region"
	case GroupingCodeNameRequired:
		return fmt.Sprintf("a %s must have a name", e.Mode)
	case GroupingCodeNameTooLong:
		return fmt.Sprintf("the name of a %s must be at most %d characters", e.Mode, e.Limit)
	case GroupingCodeNameDuplicate:
		return fmt.Sprintf("there is already a %s named %q", e.Mode, e.Name)
	case GroupingCodeTooMany:
		return fmt.Sprintf("there can be at most %d of each kind of group", e.Limit)
	case GroupingCodeUnknownGroup:
		return fmt.Sprintf("there is no such %s", e.Mode)
	case GroupingCodeInUse:
		return fmt.Sprintf("the %s %q still has instances: %s", e.Mode, e.Name, strings.Join(e.Instances, ", "))
	case GroupingCodeChanged:
		return "the groups were changed by someone else since they were read"
	}
	return e.Code
}

// InstanceGroupingService keeps how the instances are grouped. It is one
// record, so that its names, its order and its deletions are checked and
// written at once.
type InstanceGroupingService struct {
	store     NodeStore
	instances instanceLister
}

func NewInstanceGroupingService(store NodeStore, instances instanceLister) *InstanceGroupingService {
	return &InstanceGroupingService{store: store, instances: instances}
}

// readGrouping is a stored grouping, by department with no group when there is
// none yet.
func readGrouping(data []byte) (models.InstanceGrouping, error) {
	var g models.InstanceGrouping
	if len(data) > 0 {
		if err := json.Unmarshal(data, &g); err != nil {
			return g, err
		}
	}
	return withoutNil(g), nil
}

func withoutNil(g models.InstanceGrouping) models.InstanceGrouping {
	if g.Mode == "" {
		g.Mode = models.GroupingModeDepartment
	}
	if g.Departments == nil {
		g.Departments = []models.InstanceGroup{}
	}
	if g.Regions == nil {
		g.Regions = []models.InstanceGroup{}
	}
	return g
}

// Load is how the instances are grouped.
func (s *InstanceGroupingService) Load(ctx context.Context) (models.InstanceGrouping, error) {
	var g models.InstanceGrouping
	if err := s.store.GetJSON(ctx, models.ConfigKeyInstanceGrouping, &g); err != nil {
		return models.InstanceGrouping{}, err
	}
	return withoutNil(g), nil
}

// Save replaces the grouping and answers it as it is stored: names trimmed, new
// groups with their id, one default in each list. A group left out is deleted,
// unless an instance is in it. An error that is a GroupingError is the
// caller's to correct.
func (s *InstanceGroupingService) Save(ctx context.Context, next models.InstanceGrouping) (models.InstanceGrouping, error) {
	if next.Mode != models.GroupingModeDepartment && next.Mode != models.GroupingModeRegion {
		return next, &GroupingError{Code: GroupingCodeInvalidMode}
	}
	// Read before the write rather than with it. An instance put in a group
	// while it is deleted ends up in none, as one whose group is no more does.
	instances, err := s.instances.ListInstances(ctx)
	if err != nil {
		return next, err
	}

	var saved models.InstanceGrouping
	err = s.store.UpdateJSON(ctx, models.ConfigKeyInstanceGrouping, func(current []byte) (interface{}, error) {
		stored, err := readGrouping(current)
		if err != nil {
			return nil, err
		}
		if next.Revision != stored.Revision {
			return nil, &GroupingError{Code: GroupingCodeChanged}
		}
		departments, err := nextGroups(models.GroupingModeDepartment, stored.Departments, next.Departments, instances)
		if err != nil {
			return nil, err
		}
		regions, err := nextGroups(models.GroupingModeRegion, stored.Regions, next.Regions, instances)
		if err != nil {
			return nil, err
		}
		saved = models.InstanceGrouping{
			Mode:        next.Mode,
			Departments: departments,
			Regions:     regions,
			Revision:    stored.Revision + 1,
		}
		return saved, nil
	})
	if errors.Is(err, ErrWriteConflict) {
		return next, &GroupingError{Code: GroupingCodeChanged}
	}
	if err != nil {
		return next, err
	}
	return saved, nil
}

// nextGroups is a list as it is to be stored, from what is stored and what was
// sent.
func nextGroups(mode string, stored, sent []models.InstanceGroup, instances []*models.Instance) ([]models.InstanceGroup, error) {
	if len(sent) > maxGroupsPerList {
		return nil, &GroupingError{Code: GroupingCodeTooMany, Mode: mode, Limit: maxGroupsPerList}
	}
	left := make(map[string]bool, len(stored))
	for _, group := range stored {
		left[group.ID] = true
	}

	next := make([]models.InstanceGroup, 0, len(sent))
	names := make(map[string]bool, len(sent))
	hasDefault := false
	for _, group := range sent {
		group.Name = strings.TrimSpace(group.Name)
		if group.Name == "" {
			return nil, &GroupingError{Code: GroupingCodeNameRequired, Mode: mode}
		}
		if utf8.RuneCountInString(group.Name) > maxGroupNameLength {
			return nil, &GroupingError{Code: GroupingCodeNameTooLong, Mode: mode, Name: group.Name, Limit: maxGroupNameLength}
		}
		name := strings.ToLower(group.Name)
		if names[name] {
			return nil, &GroupingError{Code: GroupingCodeNameDuplicate, Mode: mode, Name: group.Name}
		}
		names[name] = true

		if group.ID == "" {
			group.ID = uuid.New().String()
		} else if left[group.ID] {
			// Kept, and once only: the same id again is one that is not left.
			delete(left, group.ID)
		} else {
			return nil, &GroupingError{Code: GroupingCodeUnknownGroup, Mode: mode, Name: group.Name}
		}

		group.Default = group.Default && !hasDefault
		hasDefault = hasDefault || group.Default
		next = append(next, group)
	}
	if !hasDefault && len(next) > 0 {
		next[0].Default = true
	}

	for _, group := range stored {
		if !left[group.ID] {
			continue
		}
		if in := namesIn(mode, group.ID, instances); len(in) > 0 {
			return nil, &GroupingError{Code: GroupingCodeInUse, Mode: mode, Name: group.Name, Instances: in}
		}
	}
	return next, nil
}

// namesIn are the names of the instances in a group.
func namesIn(mode, groupID string, instances []*models.Instance) []string {
	var names []string
	for _, instance := range instances {
		held := instance.DepartmentID
		if mode == models.GroupingModeRegion {
			held = instance.RegionID
		}
		if held == groupID {
			names = append(names, instance.Name)
		}
	}
	return names
}

// CheckGroup answers a GroupingError when the list of a mode has no such group.
func (s *InstanceGroupingService) CheckGroup(ctx context.Context, mode, id string) error {
	grouping, err := s.Load(ctx)
	if err != nil {
		return err
	}
	groups := grouping.Departments
	if mode == models.GroupingModeRegion {
		groups = grouping.Regions
	}
	for _, group := range groups {
		if group.ID == id {
			return nil
		}
	}
	return &GroupingError{Code: GroupingCodeUnknownGroup, Mode: mode}
}

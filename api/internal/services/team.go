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
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

type TeamService struct {
	etcd *EtcdClient
	// names orders the writes that name a team: a create, a rename. The check
	// that no other team has the name and the write that takes it are one step
	// under it, so two of them cannot both find the name free. It is this
	// backend's own, which is enough: the backend runs as one replica (see
	// deploy/kubernetes/dashboard.yaml).
	names sync.Mutex
}

// ErrTeamNameTaken is a create or a rename to a name another team has (#489).
var ErrTeamNameTaken = errors.New("team name already exists")

// sameTeamName reports whether two names are one to a reader: compared
// without case, and without the spaces around them. The header's team
// selector showed "dev-team" twice, and "Dev-Team" beside it would be no
// clearer.
func sameTeamName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// teamNameTaken reports whether a team other than exceptID has name. Teams
// that already share a name, from before #489, are left as they are: either
// may keep it, and be renamed away from it.
func teamNameTaken(teams []models.Team, name, exceptID string) bool {
	for _, team := range teams {
		if team.ID != exceptID && sameTeamName(team.Name, name) {
			return true
		}
	}
	return false
}

// claimName answers ErrTeamNameTaken when a team other than team has its
// name. Called with names held.
func (s *TeamService) claimName(ctx context.Context, team *models.Team) error {
	teams, err := s.ListTeams(ctx)
	if err != nil {
		return err
	}
	if teamNameTaken(teams, team.Name, team.ID) {
		return ErrTeamNameTaken
	}
	return nil
}

func NewTeamService(etcd *EtcdClient) *TeamService {
	return &TeamService{
		etcd: etcd,
	}
}

// CreateTeam creates a new team, refused with ErrTeamNameTaken when another
// has its name. The name is stored without the spaces around it.
func (s *TeamService) CreateTeam(ctx context.Context, team *models.Team) error {
	if team.ID == "" {
		team.ID = uuid.New().String()
	}
	team.Name = strings.TrimSpace(team.Name)

	s.names.Lock()
	defer s.names.Unlock()
	if err := s.claimName(ctx, team); err != nil {
		return err
	}
	return s.etcd.PutJSON(ctx, models.KeyPrefixTeams+team.ID, team)
}

// GetTeam retrieves a team by ID
func (s *TeamService) GetTeam(ctx context.Context, id string) (*models.Team, error) {
	var team models.Team
	err := s.etcd.GetJSON(ctx, models.KeyPrefixTeams+id, &team)
	if err != nil {
		return nil, err
	}
	if team.ID == "" {
		return nil, nil // Not found
	}
	return &team, nil
}

// ListTeams lists all teams
func (s *TeamService) ListTeams(ctx context.Context) ([]models.Team, error) {
	teamsMap, err := s.etcd.List(ctx, models.KeyPrefixTeams)
	if err != nil {
		return nil, err
	}

	teams := make([]models.Team, 0)
	for _, data := range teamsMap {
		var team models.Team
		if err := json.Unmarshal(data, &team); err == nil {
			teams = append(teams, team)
		}
	}
	return teams, nil
}

// UpdateTeam updates an existing team, refused with ErrTeamNameTaken when
// another has the name it is given. Its own name, in another case, is not
// another's.
func (s *TeamService) UpdateTeam(ctx context.Context, team *models.Team) error {
	team.Name = strings.TrimSpace(team.Name)

	s.names.Lock()
	defer s.names.Unlock()
	if err := s.claimName(ctx, team); err != nil {
		return err
	}
	return s.etcd.PutJSON(ctx, models.KeyPrefixTeams+team.ID, team)
}

// DeleteTeam removes a team
func (s *TeamService) DeleteTeam(ctx context.Context, id string) error {
	return s.etcd.Delete(ctx, models.KeyPrefixTeams+id)
}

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
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// Two teams called dev-team showed twice in the header's selector, with
// nothing to tell them apart (#489).
func TestTeamNameTaken(t *testing.T) {
	teams := []models.Team{
		{ID: "t1", Name: "dev-team"},
		{ID: "t2", Name: "Ops"},
	}
	cases := []struct {
		name, except string
		want         bool
	}{
		{"dev-team", "", true},
		{"Dev-Team", "", true},
		{"  dev-team ", "", true},
		{"ops", "", true},
		{"dev-team-2", "", false},
		{"qa", "", false},
		// A team keeps its own name, in another case too.
		{"dev-team", "t1", false},
		{"DEV-TEAM", "t1", false},
		{"ops", "t1", true},
	}
	for _, tc := range cases {
		if got := teamNameTaken(teams, tc.name, tc.except); got != tc.want {
			t.Errorf("%q except %q: %v, want %v", tc.name, tc.except, got, tc.want)
		}
	}
	if teamNameTaken(nil, "dev-team", "") {
		t.Error("no team holds no name")
	}
}

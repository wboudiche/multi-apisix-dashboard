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
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// The instances of /instances/health are checked side by side: one after
// another, a cluster whose servers did not answer took 5 s each, and the
// instances added up.
func TestConnectivityOf_SideBySide(t *testing.T) {
	instances := []*models.Instance{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	slow := func(ctx context.Context, _ *models.Instance) error {
		select {
		case <-time.After(300 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	start := time.Now()
	got := connectivityOf(context.Background(), instances, 5*time.Second, slow)
	took := time.Since(start)

	for i, err := range got {
		if err != nil {
			t.Errorf("%s: %v, want connected", instances[i].ID, err)
		}
	}
	// Three checks of 300 ms: 900 ms one after another.
	if took > 700*time.Millisecond {
		t.Errorf("took %v: the checks ran one after another", took)
	}
}

// A check the budget cuts short says nothing of its instance: Unknown, not
// Disconnected. What the others said stands.
func TestConnectivityOf_Budget(t *testing.T) {
	refused := errors.New("connection refused")
	instances := []*models.Instance{{ID: "up"}, {ID: "down"}, {ID: "silent"}}
	check := func(ctx context.Context, inst *models.Instance) error {
		switch inst.ID {
		case "up":
			return nil
		case "down":
			return refused
		}
		<-ctx.Done()
		return ctx.Err()
	}

	start := time.Now()
	got := connectivityOf(context.Background(), instances, 200*time.Millisecond, check)
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v: the budget did not end the check", took)
	}
	if got[0] != nil || !errors.Is(got[1], refused) || !errors.Is(got[2], errNotRead) {
		t.Fatalf("got %v, want [nil, refused, not read]", got)
	}

	var up, down, silent models.InstanceHealth
	setConnectivity(&up, got[0], true)
	setConnectivity(&down, got[1], true)
	setConnectivity(&silent, got[2], true)
	if up.Status != "Connected" || up.Code != "" {
		t.Errorf("up: %s %s", up.Status, up.Code)
	}
	if down.Status != "Disconnected" || down.Code != models.HealthCodeUnreachable || down.Error != "connection refused" {
		t.Errorf("down: %s %s %q", down.Status, down.Code, down.Error)
	}
	if silent.Status != "Unknown" || silent.Code != models.HealthCodeNotRead || silent.Error != "" {
		t.Errorf("silent: %s %s %q", silent.Status, silent.Code, silent.Error)
	}
}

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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/probe"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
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
	got := connectivityOf(context.Background(), new(singleflight.Group), instances, 5*time.Second, slow)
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
	got := connectivityOf(context.Background(), new(singleflight.Group), instances, 200*time.Millisecond, check)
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

// Every account signed in asks for the health: they share one check of each
// instance. With a check each, a few silent instances and a few accounts held
// every slot, and instances that were well read as Unknown.
func TestConnectivityOf_SharedByCallers(t *testing.T) {
	const callers = 5
	instances := []*models.Instance{}
	for i := range probe.HealthSlots - 1 {
		instances = append(instances, &models.Instance{ID: "silent" + string(rune('a'+i))})
	}
	instances = append(instances, &models.Instance{ID: "up"})
	var checks atomic.Int32
	check := func(ctx context.Context, inst *models.Instance) error {
		checks.Add(1)
		if inst.ID != "up" {
			<-ctx.Done()
			return ctx.Err()
		}
		// Long enough for every caller to find it under way.
		time.Sleep(200 * time.Millisecond)
		return nil
	}

	var group singleflight.Group
	var wg sync.WaitGroup
	for caller := range callers {
		wg.Go(func() {
			got := connectivityOf(context.Background(), &group, instances, time.Second, check)
			if up := got[len(got)-1]; up != nil {
				t.Errorf("caller %d: %v for the instance that is well", caller, up)
			}
			if !errors.Is(got[0], errNotRead) {
				t.Errorf("caller %d: %v for a silent one, want not read", caller, got[0])
			}
		})
	}
	wg.Wait()
	if got := int(checks.Load()); got != len(instances) {
		t.Errorf("%d checks for %d callers, want one for each of the %d instances", got, callers, len(instances))
	}
}

// A caller who leaves does not take the check away from the others.
func TestConnectivityOf_CallerLeaves(t *testing.T) {
	instances := []*models.Instance{{ID: "a"}}
	started, finish := make(chan struct{}), make(chan struct{})
	check := func(ctx context.Context, _ *models.Instance) error {
		close(started)
		select {
		case <-finish:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	var group singleflight.Group
	leaving, leave := context.WithCancel(context.Background())
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- connectivityOf(leaving, &group, instances, 5*time.Second, check)[0] }()
	<-started
	go func() { second <- connectivityOf(context.Background(), &group, instances, 5*time.Second, check)[0] }()
	// Time for the second to join: check closes started, and would panic if it
	// ran a second time.
	time.Sleep(100 * time.Millisecond)
	leave()
	if err := <-first; !errors.Is(err, errNotRead) {
		t.Errorf("the one who left: %v, want not read", err)
	}
	close(finish)
	if err := <-second; err != nil {
		t.Errorf("the one who stayed: %v, want connected", err)
	}
}

// An instance saved again is checked again: a check of its former address says
// nothing of the new one.
func TestConnectivityOf_EditedInstance(t *testing.T) {
	refused := errors.New("connection refused")
	before := &models.Instance{ID: "a", AdminAPIURL: "old", UpdatedAt: models.NullTime(time.Unix(1, 0))}
	after := &models.Instance{ID: "a", AdminAPIURL: "new", UpdatedAt: models.NullTime(time.Unix(2, 0))}
	started, finish := make(chan struct{}), make(chan struct{})
	check := func(_ context.Context, inst *models.Instance) error {
		if inst.AdminAPIURL == "old" {
			close(started)
			<-finish
			return refused
		}
		return nil
	}

	var group singleflight.Group
	old := make(chan error, 1)
	go func() {
		old <- connectivityOf(context.Background(), &group, []*models.Instance{before}, 5*time.Second, check)[0]
	}()
	<-started
	if err := connectivityOf(context.Background(), &group, []*models.Instance{after}, time.Second, check)[0]; err != nil {
		t.Errorf("the edited instance: %v, want connected", err)
	}
	close(finish)
	if err := <-old; !errors.Is(err, refused) {
		t.Errorf("the one before: %v, want refused", err)
	}
}

// The health takes none of the overview's slots, nor the overview its own: each
// keeps answering while the other waits on silent instances.
func TestConnectivityOf_NotOnTheOverviewsSlots(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for range probe.OverviewSlots {
		release, err := probe.AcquireOverview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
	}
	check := func(context.Context, *models.Instance) error { return nil }
	if err := connectivityOf(ctx, new(singleflight.Group), []*models.Instance{{ID: "a"}}, 300*time.Millisecond, check)[0]; err != nil {
		t.Errorf("%v, want connected with every slot of the overview taken", err)
	}
}

// A cluster of three servers and an address of its own, none answering, is
// Disconnected and not Unknown: the budget leaves the time to try the four,
// and ends before the header asks again, 30 s later.
func TestHealthBudget_FourSilentAddresses(t *testing.T) {
	if silent := 4 * services.AdminCheckTimeout; healthBudget <= silent {
		t.Errorf("a budget of %v cuts short a check of %v", healthBudget, silent)
	}
	if healthBudget >= 30*time.Second {
		t.Errorf("a budget of %v outlasts the 30 s between two reads", healthBudget)
	}
}

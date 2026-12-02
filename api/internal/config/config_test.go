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

package config

import (
	"net"
	"reflect"
	"testing"
)

func TestParseEnvList(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  []string
	}{
		{name: "unset falls back to the default", value: "", want: []string{"http://localhost:2379"}},
		{name: "single value", value: "http://etcd:2379", want: []string{"http://etcd:2379"}},
		{
			name:  "comma list with spaces and a trailing comma",
			value: "http://a:2379, http://b:2379 ,,http://c:2379,",
			want:  []string{"http://a:2379", "http://b:2379", "http://c:2379"},
		},
		{name: "only separators falls back to the default", value: " , ", want: []string{"http://localhost:2379"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEST_ENDPOINTS", tc.value)
			got := parseEnvList("TEST_ENDPOINTS", "http://localhost:2379")
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parseEnvList(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

// TestParseCIDRList — NODE_BLOCKED_CIDRS: a comma-separated list, empty
// entries skipped, and an entry that does not parse stops the start rather
// than being dropped (a range meant to be refused would otherwise be
// allowed).
func TestParseCIDRList(t *testing.T) {
	t.Setenv("NODE_BLOCKED_CIDRS", " 10.9.0.0/16, ,fd00::/8 ")
	got, err := parseCIDRList("NODE_BLOCKED_CIDRS")
	if err != nil || len(got) != 2 || got[0].String() != "10.9.0.0/16" || got[1].String() != "fd00::/8" {
		t.Fatalf("got %v, %v", got, err)
	}

	t.Setenv("NODE_BLOCKED_CIDRS", "")
	if got, err := parseCIDRList("NODE_BLOCKED_CIDRS"); err != nil || len(got) != 0 {
		t.Fatalf("unset must give no range: %v, %v", got, err)
	}

	// A single address is that address alone: the compose files write
	// fd00:ec2::254 so.
	t.Setenv("NODE_BLOCKED_CIDRS", "10.9.0.1, fd00:ec2::254")
	got, err = parseCIDRList("NODE_BLOCKED_CIDRS")
	if err != nil || len(got) != 2 || got[0].String() != "10.9.0.1/32" || got[1].String() != "fd00:ec2::254/128" {
		t.Fatalf("single addresses: got %v, %v", got, err)
	}
	if got[0].Contains(net.ParseIP("10.9.0.2")) || !got[1].Contains(net.ParseIP("fd00:ec2::254")) {
		t.Error("a single address must match itself and nothing else")
	}

	for _, value := range []string{"10.9.0.0/33", "10.9.0", "fd00::/129", "example.com"} {
		t.Setenv("NODE_BLOCKED_CIDRS", value)
		if _, err := parseCIDRList("NODE_BLOCKED_CIDRS"); err == nil {
			t.Errorf("%q must be refused", value)
		}
	}
}

// TestParseStrictBoolEnv — NODE_BLOCK_CGNAT: unset keeps the default, the
// usual spellings read, and anything else stops the start rather than
// falling back to "allowed".
func TestParseStrictBoolEnv(t *testing.T) {
	for value, want := range map[string]bool{"": false, "true": true, "TRUE": true, "1": true, "yes": true, " true ": true, "false": false, "0": false, "no": false} {
		t.Setenv("NODE_BLOCK_CGNAT", value)
		got, err := parseStrictBoolEnv("NODE_BLOCK_CGNAT", false)
		if err != nil || got != want {
			t.Errorf("%q: got %v, %v; want %v", value, got, err, want)
		}
	}
	for _, value := range []string{"ture", "on", "enabled", "2"} {
		t.Setenv("NODE_BLOCK_CGNAT", value)
		if _, err := parseStrictBoolEnv("NODE_BLOCK_CGNAT", false); err == nil {
			t.Errorf("%q must be refused", value)
		}
	}
}

// TestDisabledReminderDays — spec v3.0 §3.1, §9: NODE_DISABLED_REMINDER_DAYS,
// default 7, and a value that is not positive stops the start (0 would flag
// every disabled node at once).
func TestDisabledReminderDays(t *testing.T) {
	t.Setenv("NODE_DISABLED_REMINDER_DAYS", "")
	if got := parseIntEnv("NODE_DISABLED_REMINDER_DAYS", 7); got != 7 {
		t.Fatalf("default: got %d, want 7", got)
	}
	valid := NodeConfig{
		MaxPerInstance: 50, TestTimeoutSec: 10, DisabledReminderDays: 7,
		PollInterval: "30s", SyncInterval: "60s", SchemaInterval: "5m", PollTimeout: "3s",
		PollConcurrency: 10, MaxBodyBytes: 1, DriftConfirmations: 2,
	}
	if err := ValidateNodeConfig(valid); err != nil {
		t.Fatalf("valid config refused: %v", err)
	}
	for _, days := range []int{0, -1} {
		cfg := valid
		cfg.DisabledReminderDays = days
		if err := ValidateNodeConfig(cfg); err == nil {
			t.Errorf("%d reminder days must be refused", days)
		}
	}
}

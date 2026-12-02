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

	t.Setenv("NODE_BLOCKED_CIDRS", "10.9.0.0/16,10.9.0.1")
	if _, err := parseCIDRList("NODE_BLOCKED_CIDRS"); err == nil {
		t.Fatal("an address without a prefix length is not a CIDR and must be refused")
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

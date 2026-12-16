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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

func pairsString(pairs []indexPair) string {
	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, fmt.Sprintf("%s:%d", p.id, p.modifiedIndex))
	}
	return strings.Join(out, ",")
}

// TestStreamIndexPairs_Shapes — the streaming reader takes every shape the
// Admin API and the Control API answer with, and keeps what the whole-body
// reader kept: value.id (id as a fallback) and modifiedIndex, skipping
// entries that are not objects or have no string id.
func TestStreamIndexPairs_Shapes(t *testing.T) {
	cases := map[string]string{
		`[]`:                    "",
		`{}`:                    "",
		`{"list":[]}`:           "",
		`{"list":{}}`:           "",
		`{"list":null}`:         "",
		`{"total":0,"list":[]}`: "",
		`{"total":2,"list":[{"key":"/apisix/routes/r1","value":{"id":"r1","uri":"/a"},"modifiedIndex":5},{"value":{"id":"r2"},"modifiedIndex":7}]}`: "r1:5,r2:7",
		`{"list":[{"value":{"id":"r1"},"modifiedIndex":5}],"total":1}`:                                                                              "r1:5",
		`{"meta":{"a":[1,{"b":"]}"}],"c":null},"list":[{"id":"a","modifiedIndex":2}]}`:                                                              "a:2",
		`[{"key":"/apisix/routes/r1","value":{"id":"r1","plugins":{"p":{"x":[1,2,{"z":"}]"}]}}},"modifiedIndex":12,"orig_modifiedIndex":12}]`:       "r1:12",
		`[{"id":"s1","modifiedIndex":3}]`:                           "s1:3",
		`[{"value":{"id":""},"id":"s2","modifiedIndex":4}]`:         "s2:4",
		`[1,"x",null,true,[1],{"id":"a","modifiedIndex":1}]`:        "a:1",
		`[{"id":5,"modifiedIndex":1},{"id":"b","modifiedIndex":2}]`: "b:2",
		`[{"id":"c"}]`:                     "c:0",
		`[{"id":"d","modifiedIndex":"9"}]`: "d:0",
	}
	for body, want := range cases {
		got, err := streamIndexPairs(strings.NewReader(body))
		if err != nil {
			t.Errorf("%s: %v", body, err)
			continue
		}
		if pairsString(got) != want {
			t.Errorf("%s: got %q, want %q", body, pairsString(got), want)
		}
	}
	for _, body := range []string{``, `not json`, `"str"`, `42`, `[{"id":"a"`, `{"list":[{"id":"a"}`, `{"list":`} {
		if _, err := streamIndexPairs(strings.NewReader(body)); err == nil {
			t.Errorf("%q must be an error", body)
		}
	}
}

// TestCapReader — a body may end exactly at the limit; one byte past it is
// ErrTooLarge.
func TestCapReader(t *testing.T) {
	if b, err := io.ReadAll(&capReader{r: strings.NewReader("12345"), left: 5}); err != nil || string(b) != "12345" {
		t.Errorf("a body of exactly the limit must read whole: %q, %v", b, err)
	}
	if _, err := io.ReadAll(&capReader{r: strings.NewReader("123456"), left: 5}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("one byte past the limit must be ErrTooLarge, got %v", err)
	}
}

// TestFetchFingerprint_ChunkedTooLarge — a body sent without a length is
// counted as it is read: past the limit it is too_large, not a parse error.
func TestFetchFingerprint_ChunkedTooLarge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush() // no Content-Length: chunked
		io.WriteString(w, `[`)
		for i := 0; i < 200; i++ {
			if i > 0 {
				io.WriteString(w, ",")
			}
			fmt.Fprintf(w, `{"value":{"id":"r%d"},"modifiedIndex":%d}`, i, i)
		}
		io.WriteString(w, `]`)
	}))
	defer server.Close()

	if _, err := newTestPoller(t, 1024, 2).fetchRevMap(context.Background(), &models.Node{}, server.URL); !errors.Is(err, ErrTooLarge) {
		t.Errorf("want ErrTooLarge, got %v", err)
	}
	if list, err := newTestPoller(t, 1<<20, 2).fetchRevMap(context.Background(), &models.Node{}, server.URL); err != nil || len(list) != 200 || list.maxRevision() != 199 {
		t.Errorf("under the limit it must read whole: %d entries, %v", len(list), err)
	}
}

// TestFetchFingerprint_LargeListing — a listing far above the old 8 MiB
// default reads under the new one: 40 000 routes of about 1 KiB each.
func TestFetchFingerprint_LargeListing(t *testing.T) {
	const entries = 40000
	filler := strings.Repeat("x", 1000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"total":40000,"list":[`)
		for i := 0; i < entries; i++ {
			if i > 0 {
				io.WriteString(w, ",")
			}
			fmt.Fprintf(w, `{"key":"/apisix/routes/r%d","value":{"id":"r%d","desc":"%s","uri":"/r%d"},"modifiedIndex":%d,"createdIndex":%d}`, i, i, filler, i, i+1, i+1)
		}
		io.WriteString(w, `]}`)
	}))
	defer server.Close()

	poller := newTestPoller(t, 64<<20, 2)
	// Under the race detector, which CI runs the suite with, this many entries
	// take longer to decode than the test poller's three seconds.
	poller.guard.Timeout = 60 * time.Second
	list, err := poller.fetchRevMap(context.Background(), &models.Node{}, server.URL)
	if err != nil {
		t.Fatalf("a ~42 MiB listing must read under 64 MiB: %v", err)
	}
	if len(list) != entries || list.maxRevision() != entries {
		t.Errorf("%d entries, max revision %d", len(list), list.maxRevision())
	}
}

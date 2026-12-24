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
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/probe"
)

// peakThrough sends n requests at once to a server that answers after a
// pause, each through a client of its own built from guard, and gives the most
// the server was answering at once.
func peakThrough(t *testing.T, guard NodeGuard, n int) int64 {
	t.Helper()
	var serving, peak atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := serving.Add(1)
		for {
			top := peak.Load()
			if now <= top || peak.CompareAndSwap(top, now) {
				break
			}
		}
		time.Sleep(300 * time.Millisecond)
		serving.Add(-1)
	}))
	defer server.Close()

	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			resp, err := BuildHTTPClient(guard).Get(server.URL)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		})
	}
	wg.Wait()
	return peak.Load()
}

// TestBuildHTTPClient_ProbeSlots: the connections of a guard for the tests a
// caller waits on stay within the dashboard's ceiling, as the test on an
// instance's own gateway does (#330). Those of the poller's, which takes no
// slot, do not.
func TestBuildHTTPClient_ProbeSlots(t *testing.T) {
	guard := NodeGuard{AllowLoopback: true, Timeout: 10 * time.Second, ProbeSlots: true}
	if got := peakThrough(t, guard, probe.Slots+16); got > probe.Slots {
		t.Errorf("%d connections at once, want at most %d", got, probe.Slots)
	}

	guard.ProbeSlots = false
	if got := peakThrough(t, guard, probe.Slots+16); got <= probe.Slots {
		t.Errorf("without slots, %d at once: the ceiling above pins nothing", got)
	}
}

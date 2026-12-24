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
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// adminServer is an Admin API whose answers a test chooses. It counts the
// calls it gets.
type adminServer struct {
	*httptest.Server
	calls  atomic.Int32
	answer func(http.ResponseWriter, *http.Request)
}

func newAdminServer(t *testing.T, answer func(http.ResponseWriter, *http.Request)) *adminServer {
	t.Helper()
	s := &adminServer{answer: answer}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		s.answer(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func answers(status int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

// hangsUp closes the connection with the request read and unanswered.
func hangsUp(w http.ResponseWriter, _ *http.Request) {
	conn, _, _ := w.(http.Hijacker).Hijack()
	conn.Close()
}

// lists is an Admin API holding these routes, and no service or upstream.
func lists(routes string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apisix/admin/routes" {
			fmt.Fprintf(w, `{"total":1,"list":[%s]}`, routes)
			return
		}
		io.WriteString(w, `{"total":0,"list":[]}`)
	}
}

func route(id string, revision int) string {
	return fmt.Sprintf(`{"value":{"id":%q},"modifiedIndex":%d}`, id, revision)
}

func newTestClusterAdmin(store NodeStore, allowLoopback bool) *ClusterAdmin {
	return NewClusterAdmin(store, &config.Config{Node: config.NodeConfig{
		AllowLoopback: allowLoopback, TestTimeoutSec: 3, PollTimeout: "3s", MaxBodyBytes: 1 << 20,
	}})
}

// serverKey is the admin key of each server of testCluster: its own.
func serverKey(i int) string { return fmt.Sprintf("key-%d", i+1) }

// testCluster is a standard cluster of these servers, verified, added in this
// order; the first one's Admin API is the cluster's.
func testCluster(t *testing.T, urls ...string) (*models.Instance, *ClusterAdmin, *memStore) {
	t.Helper()
	store := newMemStore()
	instance := &models.Instance{ID: "inst-1", Name: "cluster", Type: models.InstanceTypeStandard, AdminAPIURL: urls[0], AdminKey: serverKey(0)}
	ctx := context.Background()
	if err := store.PutJSON(ctx, models.KeyPrefixInstances+instance.ID, instance); err != nil {
		t.Fatal(err)
	}
	added := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, u := range urls {
		id := fmt.Sprintf("gw%d", i+1)
		if err := store.PutJSON(ctx, nodeKey(instance.ID, id), models.Node{
			ID: id, InstanceID: instance.ID, Name: id, Enabled: true, ControlAPIURL: u,
			AdminAPIURL: u, VerifiedAdminAPIURL: u, VerifiedAgainst: urls[0], AdminKey: serverKey(i),
			CreatedAt: models.NullTime(added.Add(time.Duration(i) * time.Hour)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	admin := newTestClusterAdmin(store, true)
	UseClusterAdmin(admin)
	t.Cleanup(func() { UseClusterAdmin(nil) })
	return instance, admin, store
}

func editNode(t *testing.T, store *memStore, id string, edit func(*models.Node)) {
	t.Helper()
	var node models.Node
	if err := store.GetJSON(context.Background(), nodeKey("inst-1", id), &node); err != nil {
		t.Fatal(err)
	}
	edit(&node)
	if err := store.PutJSON(context.Background(), nodeKey("inst-1", id), node); err != nil {
		t.Fatal(err)
	}
}

// TestClusterAdmin_TargetOrder — clusters spec §4.3.
func TestClusterAdmin_TargetOrder(t *testing.T) {
	const gw1, gw2, gw3 = "http://gw1:9180", "http://gw2:9180", "http://gw3:9180"
	for _, tt := range []struct {
		name string
		set  func(*models.Instance, *ClusterAdmin, *memStore)
		want []string
	}{
		{"the cluster's, then the others as they were added", nil, []string{gw1, gw2, gw3}},
		{"not a disabled server's", func(_ *models.Instance, _ *ClusterAdmin, s *memStore) {
			editNode(t, s, "gw2", func(n *models.Node) { n.Enabled = false })
		}, []string{gw1, gw3}},
		{"not one that is not verified", func(_ *models.Instance, _ *ClusterAdmin, s *memStore) {
			editNode(t, s, "gw2", func(n *models.Node) { n.VerifiedAdminAPIURL = "" })
		}, []string{gw1, gw3}},
		{"not one verified at another address", func(_ *models.Instance, _ *ClusterAdmin, s *memStore) {
			editNode(t, s, "gw2", func(n *models.Node) { n.AdminAPIURL = "http://elsewhere:9180" })
		}, []string{gw1, gw3}},
		{"not a server's that has none", func(_ *models.Instance, _ *ClusterAdmin, s *memStore) {
			editNode(t, s, "gw2", func(n *models.Node) { n.AdminAPIURL, n.VerifiedAdminAPIURL = "", "" })
		}, []string{gw1, gw3}},
		{"not a server's whose key is not known", func(_ *models.Instance, _ *ClusterAdmin, s *memStore) {
			editNode(t, s, "gw2", func(n *models.Node) { n.AdminKey = "" })
		}, []string{gw1, gw3}},
		{"the cluster's last when it is a disabled server's", func(_ *models.Instance, _ *ClusterAdmin, s *memStore) {
			editNode(t, s, "gw1", func(n *models.Node) { n.Enabled = false })
		}, []string{gw2, gw3, gw1}},
		{"one that fails last", func(_ *models.Instance, a *ClusterAdmin, _ *memStore) {
			a.setFailing("inst-1", gw1+"/", true)
		}, []string{gw2, gw3, gw1}},
		{"in its place again once it answers", func(_ *models.Instance, a *ClusterAdmin, _ *memStore) {
			a.setFailing("inst-1", gw1, true)
			a.setFailing("inst-1", gw1, false)
		}, []string{gw1, gw2, gw3}},
		{"as usual when all fail", func(_ *models.Instance, a *ClusterAdmin, _ *memStore) {
			for _, u := range []string{gw3, gw1, gw2} {
				a.setFailing("inst-1", u, true)
			}
		}, []string{gw1, gw2, gw3}},
		{"the CP alone for a decoupled cluster", func(i *models.Instance, _ *ClusterAdmin, _ *memStore) {
			i.Type = models.InstanceTypeDecoupled
		}, []string{gw1}},
		{"its own alone for a gateway on its own", func(i *models.Instance, _ *ClusterAdmin, _ *memStore) {
			i.NodeSource = models.NodeSourceNone
		}, []string{gw1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			instance, admin, store := testCluster(t, gw1, gw2, gw3)
			if tt.set != nil {
				tt.set(instance, admin, store)
			}
			var got []string
			for _, target := range admin.targets(context.Background(), http.DefaultClient, instance) {
				got = append(got, target.url)
				if target.own != (target.url == gw1) || target.own != (target.client == http.DefaultClient) {
					t.Errorf("%s: own %v, with the caller's client %v", target.url, target.own, target.client == http.DefaultClient)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// TestCallAdminAPI_Failover — each line of the table of clusters spec §4.3.
func TestCallAdminAPI_Failover(t *testing.T) {
	ok := answers(http.StatusOK, "from gw2")
	for _, tt := range []struct {
		name string
		// nil is a server that is down.
		gw1, gw2 func(http.ResponseWriter, *http.Request)
		// What a read and a write get: a body, or an error.
		read, write       string
		readErr, writeErr string
	}{
		{name: "the first answers", gw1: answers(http.StatusOK, "from gw1"), gw2: ok, read: "from gw1", write: "from gw1"},
		{name: "it is down", gw2: ok, read: "from gw2", write: "from gw2"},
		{name: "it hangs up on the request", gw1: hangsUp, gw2: ok, read: "from gw2", writeErr: ErrWriteOutcomeUnknown.Error()},
		{name: "it answers 502", gw1: answers(502, "502 from gw1"), gw2: ok, read: "from gw2", write: "502 from gw1"},
		{name: "it answers 503", gw1: answers(503, "503 from gw1"), gw2: ok, read: "from gw2", write: "503 from gw1"},
		{name: "it answers 504", gw1: answers(504, "504 from gw1"), gw2: ok, read: "from gw2", write: "504 from gw1"},
		{name: "it answers 400", gw1: answers(400, "400 from gw1"), gw2: ok, read: "400 from gw1", write: "400 from gw1"},
		{name: "it refuses the key", gw1: answers(401, "401 from gw1"), gw2: ok, read: "401 from gw1", write: "401 from gw1"},
		{name: "it answers 500", gw1: answers(500, "500 from gw1"), gw2: ok, read: "500 from gw1", write: "500 from gw1"},
		{name: "both are down", readErr: "connection refused", writeErr: "connection refused"},
		{name: "it answers 503, the other is down", gw1: answers(503, "503 from gw1"), read: "503 from gw1", write: "503 from gw1"},
		{name: "it is down, the other answers 503", gw2: answers(503, "503 from gw2"), readErr: "connection refused", write: "503 from gw2"},
		{name: "it is down, the other hangs up", gw2: hangsUp, readErr: "connection refused", writeErr: ErrWriteOutcomeUnknown.Error()},
	} {
		for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
			t.Run(tt.name+" "+method, func(t *testing.T) {
				gw1, gw2 := newAdminServer(t, tt.gw1), newAdminServer(t, tt.gw2)
				if tt.gw1 == nil {
					gw1.Close()
				}
				if tt.gw2 == nil {
					gw2.Close()
				}
				instance, _, _ := testCluster(t, gw1.URL, gw2.URL)
				want, wantErr := tt.read, tt.readErr
				if method != "GET" {
					want, wantErr = tt.write, tt.writeErr
				}

				resp, err := CallAdminAPI(context.Background(), http.DefaultClient, instance, AdminCall{Method: method, Path: "/routes", Body: []byte("{}")})
				if wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), wantErr) {
						t.Fatalf("got error %v, want %q", err, wantErr)
					}
					if strings.Contains(err.Error(), gw2.URL) {
						t.Errorf("the error gives another server's address: %v", err)
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					body, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					if string(body) != want {
						t.Errorf("got %q, want %q", body, want)
					}
				}
				if method != "GET" && gw1.calls.Load()+gw2.calls.Load() > 1 {
					t.Error("a write was sent twice")
				}
			})
		}
	}
}

// TestCallAdminAPI_WriteOutcomeUnknown: for an instance on its own too.
func TestCallAdminAPI_WriteOutcomeUnknown(t *testing.T) {
	gw := newAdminServer(t, hangsUp)
	instance := &models.Instance{AdminAPIURL: gw.URL}
	_, err := CallAdminAPI(context.Background(), http.DefaultClient, instance, AdminCall{Method: "POST", Path: "/routes"})
	if !errors.Is(err, ErrWriteOutcomeUnknown) {
		t.Errorf("a write without an answer: got %v", err)
	}
	if _, err = CallAdminAPI(context.Background(), http.DefaultClient, instance, AdminCall{Path: "/routes"}); err == nil || errors.Is(err, ErrWriteOutcomeUnknown) {
		t.Errorf("a read without an answer: got %v", err)
	}
	gw.Close()
	if _, err = CallAdminAPI(context.Background(), http.DefaultClient, instance, AdminCall{Method: "POST", Path: "/routes"}); err == nil || errors.Is(err, ErrWriteOutcomeUnknown) {
		t.Errorf("a write that was never sent: got %v", err)
	}
}

// TestCallAdminAPI_RemembersFailures: a server that failed is tried last, until
// it answers again.
func TestCallAdminAPI_RemembersFailures(t *testing.T) {
	gw1 := newAdminServer(t, answers(503, ""))
	gw2 := newAdminServer(t, answers(200, ""))
	instance, admin, _ := testCluster(t, gw1.URL, gw2.URL)
	read := func() {
		t.Helper()
		resp, err := CallAdminAPI(context.Background(), http.DefaultClient, instance, AdminCall{Path: "/routes"})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	read()
	read()
	if gw1.calls.Load() != 1 || gw2.calls.Load() != 2 {
		t.Errorf("gw1 got %d calls, gw2 %d, want 1 and 2", gw1.calls.Load(), gw2.calls.Load())
	}
	gw1.answer = answers(200, `{"total":0}`)
	if state := admin.check(context.Background(), instance, nil); state != models.AdminAPIStateUp {
		t.Errorf("gw1 reads as %s", state)
	}
	read()
	if gw1.calls.Load() != 3 || gw2.calls.Load() != 2 {
		t.Errorf("gw1 got %d calls, gw2 %d, want 3 and 2", gw1.calls.Load(), gw2.calls.Load())
	}
}

// TestCallAdminAPI_ConnectTimeout: a server that does not even refuse is not
// waited for when there is another.
func TestCallAdminAPI_ConnectTimeout(t *testing.T) {
	was := adminConnectTimeout
	adminConnectTimeout = 50 * time.Millisecond
	t.Cleanup(func() { adminConnectTimeout = was })

	gw2 := newAdminServer(t, answers(201, "from gw2"))
	instance, _, _ := testCluster(t, "http://gw1:9180", gw2.URL)
	silent := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}}
	resp, err := CallAdminAPI(context.Background(), silent, instance, AdminCall{Method: "POST", Path: "/routes"})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Errorf("got %d", resp.StatusCode)
	}

	// With no other, the caller's own patience is what counts.
	silent.Timeout = 300 * time.Millisecond
	start := time.Now()
	alone := &models.Instance{ID: "alone", AdminAPIURL: "http://gw1:9180", NodeSource: models.NodeSourceNone}
	if _, err := CallAdminAPI(context.Background(), silent, alone, AdminCall{Path: "/routes"}); err == nil {
		t.Error("no error")
	}
	if time.Since(start) < 250*time.Millisecond {
		t.Error("gave up before the caller would have")
	}
}

// TestCallAdminAPI_BodyOutlivesCall: the answer can be read after the call.
func TestCallAdminAPI_BodyOutlivesCall(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	gw1 := newAdminServer(t, answers(200, big))
	instance, _, _ := testCluster(t, gw1.URL, "http://gw2:9180")
	resp, err := CallAdminAPI(context.Background(), http.DefaultClient, instance, AdminCall{Path: "/routes"})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, err := io.ReadAll(resp.Body); err != nil || len(body) != len(big) {
		t.Errorf("read %d bytes, %v", len(body), err)
	}
}

// TestCallAdminAPI_GuardsServers: the key is not sent to a server's address the
// node guard refuses. The cluster's own is not a node's.
func TestCallAdminAPI_GuardsServers(t *testing.T) {
	gw1 := newAdminServer(t, answers(503, "503 from gw1"))
	gw2 := newAdminServer(t, answers(200, ""))
	instance, _, store := testCluster(t, gw1.URL, gw2.URL)
	UseClusterAdmin(newTestClusterAdmin(store, false))
	resp, err := CallAdminAPI(context.Background(), http.DefaultClient, instance, AdminCall{Path: "/routes"})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gw1.calls.Load() != 1 || gw2.calls.Load() != 0 {
		t.Errorf("gw1 got %d calls, gw2 %d, want 1 and 0", gw1.calls.Load(), gw2.calls.Load())
	}
}

func TestClusterAdmin_Check(t *testing.T) {
	for _, tt := range []struct {
		name   string
		answer func(http.ResponseWriter, *http.Request)
		want   models.AdminAPIState
	}{
		{"an Admin API", answers(200, `{"total":0,"list":[]}`), models.AdminAPIStateUp},
		{"the key refused", answers(401, `{"error_msg":"failed to check token"}`), models.AdminAPIStateKeyRefused},
		{"something else", answers(200, "<html>"), models.AdminAPIStateDown},
		{"an error", answers(500, ""), models.AdminAPIStateDown},
		{"no answer", hangsUp, models.AdminAPIStateDown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			gw1, gw2 := newAdminServer(t, tt.answer), newAdminServer(t, tt.answer)
			instance, admin, _ := testCluster(t, gw1.URL, gw2.URL)
			for _, server := range []*models.Node{nil, {AdminAPIURL: gw1.URL}, {AdminAPIURL: gw2.URL, AdminKey: "k"}} {
				if got := admin.check(context.Background(), instance, server); got != tt.want {
					t.Errorf("got %s, want %s", got, tt.want)
				}
			}
		})
	}
}

// TestClusterAdmin_Compare — clusters spec §4.2.
func TestClusterAdmin_Compare(t *testing.T) {
	for _, tt := range []struct {
		name     string
		own      string
		server   func(http.ResponseWriter, *http.Request)
		want     ConfigMatch
		ownEmpty bool
	}{
		{name: "the same", own: route("r1", 7), server: lists(route("r1", 7)), want: ConfigSame},
		{name: "another revision", own: route("r1", 7), server: lists(route("r1", 8)), want: ConfigDifferent},
		{name: "a route missing", own: route("r1", 7), server: lists(""), want: ConfigDifferent},
		{name: "a route more", own: route("r1", 7), server: lists(route("r1", 7) + "," + route("r2", 9)), want: ConfigDifferent},
		{name: "both empty", server: lists(""), want: ConfigUnknown},
		{name: "only the cluster empty", server: lists(route("r1", 7)), want: ConfigDifferent},
		{name: "the key refused", own: route("r1", 7), server: answers(401, ""), want: ConfigUnknown},
		{name: "no answer", own: route("r1", 7), server: hangsUp, want: ConfigUnknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			own, server := newAdminServer(t, lists(tt.own)), newAdminServer(t, tt.server)
			instance, admin, _ := testCluster(t, own.URL)
			if got := admin.Compare(context.Background(), instance, &models.Node{AdminAPIURL: server.URL, AdminKey: "k"}); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("a stopped cluster", func(t *testing.T) {
		server := newAdminServer(t, lists(route("r1", 7)))
		instance, admin, _ := testCluster(t, "http://127.0.0.1:1")
		if got := admin.Compare(context.Background(), instance, &models.Node{AdminAPIURL: server.URL, AdminKey: "k"}); got != ConfigUnknown {
			t.Errorf("got %v", got)
		}
	})
	// What changes while it is read is not a difference.
	t.Run("being written", func(t *testing.T) {
		var revision atomic.Int32
		write := func(w http.ResponseWriter, r *http.Request) {
			n := revision.Add(1)
			lists(route("r1", 7)+","+route("r2", int(n)))(w, r)
		}
		own, server := newAdminServer(t, write), newAdminServer(t, write)
		instance, admin, _ := testCluster(t, own.URL)
		if got := admin.Compare(context.Background(), instance, &models.Node{AdminAPIURL: server.URL, AdminKey: "k"}); got != ConfigSame {
			t.Errorf("got %v", got)
		}
	})
}

// TestPoller_VerifiesServers: a server is taken in use when its configuration
// is seen to be the cluster's, and out of it after two differences in a row.
func TestPoller_VerifiesServers(t *testing.T) {
	ctx := context.Background()
	gw1, gw2 := newAdminServer(t, lists(route("r1", 7))), newAdminServer(t, lists(""))
	instance, admin, store := testCluster(t, gw1.URL, gw2.URL)
	nodes := NewNodeServiceWithStore(store, &config.Config{})
	poller := newTestPoller(t, 1<<20, 2)
	poller.store = store
	poller.WithClusterAdmin(admin, nodes)
	editNode(t, store, "gw2", func(n *models.Node) { n.VerifiedAdminAPIURL = "" })

	expect := func(step string, wantVerified bool, want models.AdminAPIState) {
		t.Helper()
		poller.runPollCycle(ctx, instance.ID)
		node, err := nodes.GetNode(ctx, instance.ID, "gw2")
		if err != nil {
			t.Fatal(err)
		}
		status, _ := poller.cache.Get(instance.ID, "gw2")
		if AdminAPIVerified(instance, node) != wantVerified || status.AdminAPIState != want {
			t.Errorf("%s: verified %v, state %s, want %v, %s", step, AdminAPIVerified(instance, node), status.AdminAPIState, wantVerified, want)
		}
		if status, _ := poller.cache.Get(instance.ID, "gw1"); status.AdminAPIState != models.AdminAPIStateUp {
			t.Errorf("%s: the cluster's own reads as %s", step, status.AdminAPIState)
		}
	}
	sync := func() { poller.runSyncCycle(ctx, instance.ID) }

	expect("never compared", false, models.AdminAPIStateNotVerified)
	sync()
	expect("one difference", false, models.AdminAPIStateNotVerified)
	sync()
	expect("two differences", false, models.AdminAPIStateDifferent)
	gw2.answer = lists(route("r1", 7))
	sync()
	expect("the same", true, models.AdminAPIStateUp)
	gw2.answer = lists(route("r1", 6))
	sync()
	expect("one difference once verified", true, models.AdminAPIStateUp)
	gw2.answer = lists(route("r1", 7))
	sync()
	gw2.answer = lists(route("r1", 6))
	sync()
	expect("two, but not in a row", true, models.AdminAPIStateUp)
	gw2.answer = answers(401, "")
	sync()
	expect("the key refused", true, models.AdminAPIStateKeyRefused)
	gw2.answer = lists(route("r1", 6))
	sync()
	expect("a second difference", false, models.AdminAPIStateDifferent)

	editNode(t, store, "gw2", func(n *models.Node) { n.AdminAPIURL, n.AdminKey = "", "" })
	expect("no Admin API", false, models.AdminAPIStateNotConfigured)
}

// TestPoller_OwnAdminAPIAnswersAgain: the cluster's own Admin API is checked
// even when it is no server's.
func TestPoller_OwnAdminAPIAnswersAgain(t *testing.T) {
	own, gw2 := newAdminServer(t, lists("")), newAdminServer(t, lists(""))
	instance, admin, store := testCluster(t, own.URL, gw2.URL)
	editNode(t, store, "gw1", func(n *models.Node) { n.AdminAPIURL = "" })
	poller := newTestPoller(t, 1<<20, 2)
	poller.store = store
	poller.WithClusterAdmin(admin, NewNodeServiceWithStore(store, &config.Config{}))
	admin.setFailing(instance.ID, own.URL, true)
	poller.runPollCycle(context.Background(), instance.ID)
	if got := admin.targets(context.Background(), http.DefaultClient, instance); !got[0].own {
		t.Errorf("still tried after %s", got[0].url)
	}
}

func TestNodeService_SetAdminAPIVerified(t *testing.T) {
	ctx := context.Background()
	instance, _, store := testCluster(t, "http://gw1:9180", "http://gw2:9180")
	svc := NewNodeServiceWithStore(store, &config.Config{})

	if err := svc.SetAdminAPIVerified(ctx, instance, "gw2", "http://gw2:9180", false); err != nil {
		t.Fatal(err)
	}
	if node, _ := svc.GetNode(ctx, "inst-1", "gw2"); AdminAPIVerified(instance, node) {
		t.Error("still verified")
	}
	if err := svc.SetAdminAPIVerified(ctx, instance, "gw2", "http://elsewhere:9180", true); err != nil {
		t.Fatal(err)
	}
	if node, _ := svc.GetNode(ctx, "inst-1", "gw2"); AdminAPIVerified(instance, node) {
		t.Error("verified at an address it no longer has")
	}
	if err := svc.DeleteNode(ctx, "inst-1", "gw2"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetAdminAPIVerified(ctx, instance, "gw2", "http://gw2:9180", true); err != nil {
		t.Fatal(err)
	}
	if nodes, _ := svc.ListNodes(ctx, "inst-1"); len(nodes) != 1 {
		t.Errorf("%d nodes: the deleted one came back", len(nodes))
	}
}

func TestNodeService_UpdateKeepsVerification(t *testing.T) {
	ctx := context.Background()
	instance, _, store := testCluster(t, "http://gw1:9180", "http://gw2:9180")
	svc := NewNodeServiceWithStore(store, &config.Config{})

	// Verified since the caller read it.
	node, _ := svc.GetNode(ctx, "inst-1", "gw2")
	node.VerifiedAdminAPIURL = ""
	node.Description = "edited"
	if err := svc.UpdateNode(ctx, "inst-1", node); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.GetNode(ctx, "inst-1", "gw2"); !AdminAPIVerified(instance, got) || got.Description != "edited" {
		t.Errorf("got %+v", got)
	}

	if err := svc.DropAdminAPIs(ctx, "inst-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.GetNode(ctx, "inst-1", "gw2"); got.AdminAPIURL != "" || got.AdminKey != "" {
		t.Errorf("got %+v", got)
	}
}

// TestNodeService_AdminAPIInUse — clusters spec §4.4.
func TestNodeService_AdminAPIInUse(t *testing.T) {
	ctx := context.Background()
	_, _, store := testCluster(t, "http://gw1:9180", "http://gw2:9180")
	if err := store.PutJSON(ctx, models.KeyPrefixInstances+"inst-2", models.Instance{ID: "inst-2", Name: "other", AdminAPIURL: "http://other:9180"}); err != nil {
		t.Fatal(err)
	}
	svc := NewNodeServiceWithStore(store, &config.Config{})
	for _, tt := range []struct {
		name, url, instance, node, want string
	}{
		{"a free one", "http://gw3:9180", "inst-1", "", ""},
		{"the cluster's own", "http://gw1:9180", "inst-1", "gw1", ""},
		{"its own again", "http://gw2:9180/", "inst-1", "gw2", ""},
		{"another instance's", "http://OTHER:9180/", "inst-1", "", "other"},
		{"another server's of the cluster", "http://gw2:9180", "inst-1", "", "cluster"},
		{"another cluster's server's", "http://gw2:9180", "inst-2", "", "cluster"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := svc.CheckAdminAPIFree(ctx, tt.url, tt.instance, tt.node)
			checkInUse(t, err, tt.want)
		})
	}
	const none, static, dns = models.NodeSourceNone, models.NodeSourceStatic, models.NodeSourceDNS
	for _, tt := range []struct{ name, url, instance, source, want string }{
		{"a new instance on a server", "http://gw2:9180", "", none, "cluster"},
		{"another instance on a server", "http://gw2:9180", "inst-2", none, "cluster"},
		{"the cluster on its own server", "http://gw2:9180", "inst-1", static, ""},
		// Which can be confirmed, and is another check's.
		{"a new instance on another", "http://other:9180", "", none, ""},
		{"a new cluster by DNS on another", "http://other:9180", "", dns, ""},
		// Its first server would be refused it.
		{"a new cluster on another", "http://other:9180/", "", static, "other"},
		{"an instance made a cluster", "http://other:9180", "inst-2", static, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkInUse(t, svc.CheckInstanceAdminAPIFree(ctx, &models.Instance{ID: tt.instance, AdminAPIURL: tt.url, NodeSource: tt.source}), tt.want)
		})
	}
}

func checkInUse(t *testing.T, err error, want string) {
	t.Helper()
	var inUse *AdminAPIInUseError
	switch {
	case want == "" && err != nil:
		t.Errorf("got %v", err)
	case want != "" && (!errors.As(err, &inUse) || !errors.Is(err, ErrAdminAPIInUse) || inUse.InstanceName != want):
		t.Errorf("got %v, want it used by %s", err, want)
	}
}

// TestCreateNode_MakesACluster — clusters spec §3.3: from its first node on, and
// for good.
func TestCreateNode_MakesACluster(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct{ source, instanceType, want string }{
		{"", models.InstanceTypeStandard, models.NodeSourceStatic},
		{models.NodeSourceNone, models.InstanceTypeStandard, models.NodeSourceStatic},
		{models.NodeSourceStatic, models.InstanceTypeStandard, models.NodeSourceStatic},
		{"", models.InstanceTypeDecoupled, ""},
	} {
		svc, store, id := newNodeTestService(t, tt.instanceType, 50)
		var instance models.Instance
		store.GetJSON(ctx, models.KeyPrefixInstances+id, &instance)
		instance.NodeSource, instance.AdminKey = tt.source, "k"
		store.PutJSON(ctx, models.KeyPrefixInstances+id, instance)

		if err := svc.CreateNode(ctx, id, nodeCreateInput("gw1", "http://gw1:9090")); err != nil {
			t.Fatal(err)
		}
		store.GetJSON(ctx, models.KeyPrefixInstances+id, &instance)
		if instance.NodeSource != tt.want || instance.AdminKey != "k" || instance.AdminAPIURL != "http://cp:9180" {
			t.Errorf("%+v: got %+v", tt, instance)
		}
	}
}

func TestInstanceSource(t *testing.T) {
	for _, tt := range []struct {
		instance models.Instance
		hasNodes bool
		want     string
	}{
		{models.Instance{}, false, models.NodeSourceNone},
		{models.Instance{Type: models.InstanceTypeStandard}, true, models.NodeSourceStatic},
		{models.Instance{Type: models.InstanceTypeDecoupled}, false, models.NodeSourceStatic},
		{models.Instance{NodeSource: models.NodeSourceStatic}, false, models.NodeSourceStatic},
		{models.Instance{NodeSource: models.NodeSourceNone}, true, models.NodeSourceNone},
	} {
		if got := tt.instance.Source(tt.hasNodes); got != tt.want {
			t.Errorf("%+v, nodes %v: got %s, want %s", tt.instance, tt.hasNodes, got, tt.want)
		}
	}
}

// TestNodeService_EnabledAgainIsVerifiedAgain: a server may have been given
// another etcd while it was disabled, when nothing read it. The cluster's
// routes are not to be written through it before it is compared again.
func TestNodeService_EnabledAgainIsVerifiedAgain(t *testing.T) {
	ctx := context.Background()
	for name, enable := range map[string]func(*NodeService) error{
		"by an edit": func(svc *NodeService) error {
			node, err := svc.GetNode(ctx, "inst-1", "gw2")
			if err != nil {
				return err
			}
			node.Enabled = true
			return svc.UpdateNode(ctx, "inst-1", node)
		},
		"on its own": func(svc *NodeService) error { return svc.EnableNode(ctx, "inst-1", "gw2") },
	} {
		t.Run(name, func(t *testing.T) {
			gw1 := newAdminServer(t, lists(route("r1", 5)))
			elsewhere := 0
			gw2 := newAdminServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					elsewhere++
				}
				lists(route("other", 99))(w, r)
			})
			instance, _, store := testCluster(t, gw1.URL, gw2.URL)
			svc := NewNodeServiceWithStore(store, &config.Config{})
			if err := svc.DisableNode(ctx, instance.ID, "gw2"); err != nil {
				t.Fatal(err)
			}
			if err := enable(svc); err != nil {
				t.Fatal(err)
			}
			if node, _ := svc.GetNode(ctx, instance.ID, "gw2"); !node.Enabled || AdminAPIVerified(instance, node) {
				t.Errorf("got %+v", node)
			}

			gw1.Close()
			resp, err := CallAdminAPI(ctx, &http.Client{Timeout: 2 * time.Second}, instance, AdminCall{Method: http.MethodPut, Path: "/routes/new", Body: []byte("{}")})
			if err == nil {
				resp.Body.Close()
				t.Errorf("the write was answered %d", resp.StatusCode)
			}
			if elsewhere != 0 {
				t.Error("the cluster's route was written to another etcd")
			}
		})
	}
}

// keyed answers as next does to the admin key it expects, and refuses any other,
// as a gateway with a key of its own.
func keyed(key string, next func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != key {
			answers(401, `{"error_msg":"wrong key"}`)(w, r)
			return
		}
		next(w, r)
	}
}

// TestServersHaveTheirOwnKey: each Admin API is sent its own server's key, to be
// used, checked and compared, and never another's (clusters spec §4.1).
func TestServersHaveTheirOwnKey(t *testing.T) {
	ctx := context.Background()
	gw1 := newAdminServer(t, keyed("key-1", lists(route("r1", 7))))
	gw2 := newAdminServer(t, keyed("key-2", lists(route("r1", 7))))
	instance, admin, store := testCluster(t, gw1.URL, gw2.URL)
	nodes, err := listStoredNodes(ctx, store, instance.ID)
	if err != nil || len(nodes) != 2 {
		t.Fatalf("%d nodes, %v", len(nodes), err)
	}
	for _, node := range nodes {
		if got := admin.check(ctx, instance, node); got != models.AdminAPIStateUp {
			t.Errorf("%s reads as %s", node.Name, got)
		}
		if got := admin.Compare(ctx, instance, node); got != ConfigSame {
			t.Errorf("%s compares as %v", node.Name, got)
		}
	}
	wrong := &models.Node{AdminAPIURL: gw2.URL, AdminKey: "key-1"}
	if got := admin.check(ctx, instance, wrong); got != models.AdminAPIStateKeyRefused {
		t.Errorf("another server's key reads as %s", got)
	}

	// The first one down, the second is configured with its own key.
	gw1.Close()
	for _, method := range []string{"GET", "PUT"} {
		resp, err := CallAdminAPI(ctx, http.DefaultClient, instance, AdminCall{Method: method, Path: "/routes"})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: got %d from the second server", method, resp.StatusCode)
		}
	}
}

// TestNodeService_GivesItsKey: the cluster's own Admin API is one of its servers',
// and has the key of that server.
func TestNodeService_GivesItsKey(t *testing.T) {
	ctx := context.Background()
	_, _, store := testCluster(t, "http://gw1:9180", "http://gw2:9180")
	svc := NewNodeServiceWithStore(store, &config.Config{Node: config.NodeConfig{MaxPerInstance: 50}})
	expect := func(step, want string) {
		t.Helper()
		var instance models.Instance
		store.GetJSON(ctx, models.KeyPrefixInstances+"inst-1", &instance)
		if instance.AdminKey != want || instance.AdminAPIURL != "http://gw1:9180" || instance.Name != "cluster" {
			t.Errorf("%s: got %+v, want the key %s", step, instance, want)
		}
	}
	setKey := func(id, key string) {
		t.Helper()
		node, err := svc.GetNode(ctx, "inst-1", id)
		if err != nil {
			t.Fatal(err)
		}
		node.AdminKey = key
		if err := svc.UpdateNode(ctx, "inst-1", node); err != nil {
			t.Fatal(err)
		}
	}
	setKey("gw2", "new-2")
	expect("another server's changed", "key-1")
	setKey("gw1", "new-1")
	expect("its server's changed", "new-1")

	// Deleted, the cluster goes on with the key it left.
	if err := svc.DeleteNode(ctx, "inst-1", "gw1"); err != nil {
		t.Fatal(err)
	}
	expect("its server deleted", "new-1")
	node := nodeCreateInput("gw1", "http://gw1:9090")
	node.AdminAPIURL, node.AdminKey = "http://GW1:9180/", "newer-1"
	if err := svc.CreateNode(ctx, "inst-1", node); err != nil {
		t.Fatal(err)
	}
	expect("its server added again", "newer-1")
}

// TestPoller_ClusterMovedDuringASync: a cluster is given another Admin API
// while one of its servers is compared with the one it had. That comparison
// says nothing of the new one: the server is not used until it is compared
// with it, or the cluster's routes would be written to the etcd it left.
func TestPoller_ClusterMovedDuringASync(t *testing.T) {
	ctx := context.Background()
	gw1, gw2 := newAdminServer(t, lists(route("r1", 7))), newAdminServer(t, lists(route("r1", 7)))
	next := newAdminServer(t, lists(route("r9", 3)))
	instance, admin, store := testCluster(t, gw1.URL, gw2.URL)
	nodes := NewNodeServiceWithStore(store, &config.Config{})
	poller := newTestPoller(t, 1<<20, 2)
	poller.store = store
	poller.WithClusterAdmin(admin, nodes)
	editNode(t, store, "gw2", func(n *models.Node) { n.VerifiedAdminAPIURL = "" })

	moved := *instance
	moved.AdminAPIURL = next.URL
	var once sync.Once
	gw2.answer = func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() {
			if err := store.PutJSON(ctx, models.KeyPrefixInstances+instance.ID, moved); err != nil {
				t.Error(err)
			}
		})
		lists(route("r1", 7))(w, r)
	}
	poller.runSyncCycle(ctx, instance.ID)

	for _, target := range admin.targets(ctx, http.DefaultClient, &moved) {
		if target.url == gw2.URL {
			t.Error("the cluster can be configured through a server of the etcd it left")
		}
	}
}

// TestPoller_ClusterMovedAndBack: a server is verified against one Admin API
// of its cluster. Given another, the cluster is not configured through it at
// once, and its mark goes when it is seen to differ: back on the first Admin
// API, it is compared again before it is used.
func TestPoller_ClusterMovedAndBack(t *testing.T) {
	ctx := context.Background()
	gw1, gw2 := newAdminServer(t, lists(route("r1", 7))), newAdminServer(t, lists(route("r1", 7)))
	next := newAdminServer(t, lists(route("r9", 3)))
	instance, admin, store := testCluster(t, gw1.URL, gw2.URL)
	nodes := NewNodeServiceWithStore(store, &config.Config{})
	poller := newTestPoller(t, 1<<20, 2)
	poller.store = store
	poller.WithClusterAdmin(admin, nodes)

	used := func(instance *models.Instance) bool {
		return slices.ContainsFunc(admin.targets(ctx, http.DefaultClient, instance), func(target adminTarget) bool { return target.url == gw2.URL })
	}
	move := func(instance *models.Instance) {
		if err := store.PutJSON(ctx, models.KeyPrefixInstances+instance.ID, instance); err != nil {
			t.Fatal(err)
		}
	}
	if !used(instance) {
		t.Fatal("a verified server is used")
	}
	moved := *instance
	moved.AdminAPIURL = next.URL
	move(&moved)
	if used(&moved) {
		t.Error("used for an Admin API it was never compared with")
	}
	poller.runSyncCycle(ctx, instance.ID)
	move(instance)
	if used(instance) {
		t.Error("used again without having been compared again")
	}
	poller.runSyncCycle(ctx, instance.ID)
	if !used(instance) {
		t.Error("compared again, and the same: it is used")
	}
}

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

package main

import (
	"io"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"
)

// freeAddr is an address nothing listens on, for a server to take.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// TestServe_WaitsForTheRequestsUnderWay: asked to stop, the server answers
// the requests it has, and only then returns, which ends the process. It used
// to return as soon as the listener closed, and a write sent on to APISIX was
// cut in the middle.
func TestServe_WaitsForTheRequestsUnderWay(t *testing.T) {
	started := make(chan struct{})
	srv := &http.Server{
		Addr: freeAddr(t),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			time.Sleep(300 * time.Millisecond)
			io.WriteString(w, "answered")
		}),
	}
	signals := make(chan os.Signal, 1)
	pollerStopped := false
	returned := make(chan error, 1)
	go func() {
		returned <- serve(srv, signals, func() { pollerStopped = true }, 5*time.Second)
	}()

	answered := make(chan string, 1)
	go func() {
		var resp *http.Response
		var err error
		for range 50 {
			if resp, err = http.Get("http://" + srv.Addr); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil {
			answered <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		answered <- string(body)
	}()

	<-started
	signals <- syscall.SIGTERM
	select {
	case err := <-returned:
		t.Fatalf("serve returned with a request under way: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	if got := <-answered; got != "answered" {
		t.Errorf("the request under way must be answered, got %q", got)
	}
	select {
	case err := <-returned:
		if err != nil {
			t.Errorf("a server that stopped as asked returns no error, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return once the request was answered")
	}
	if !pollerStopped {
		t.Error("the poller must be stopped")
	}
}

// TestServe_ReportsAServerThatCannotStart: an address already taken is the
// error, at once.
func TestServe_ReportsAServerThatCannotStart(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	srv := &http.Server{Addr: l.Addr().String(), Handler: http.NotFoundHandler()}
	if err := serve(srv, make(chan os.Signal), func() {}, time.Second); err == nil {
		t.Error("an address in use must be an error")
	}
}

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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// ErrWriteOutcomeUnknown: a write was sent and no answer came back. It may
// have been carried out, so it is never sent again.
var ErrWriteOutcomeUnknown = errors.New("the change was sent, but APISIX did not answer: it may or may not be saved")

// adminConnectTimeout is how long a connection is waited for when there is
// another server to turn to. A variable for the tests.
var adminConnectTimeout = 3 * time.Second

// AdminCall is one request to an instance's Admin API.
type AdminCall struct {
	// Method is GET when empty.
	Method string
	// Path is what follows /apisix/admin, query included: "/routes?page=1".
	Path string
	// Header is sent with the request, under the admin key.
	Header http.Header
	// Body is held whole rather than read from a stream, so that a request
	// can be sent again.
	Body []byte
}

// reads says the call changes nothing, so that it can be made twice.
func (c AdminCall) reads() bool {
	switch c.Method {
	case "", http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

// AdminURL is the address of a path of an instance's Admin API.
func AdminURL(instance *models.Instance, path string) string {
	return adminURLAt(instance.AdminAPIURL, path)
}

func adminURLAt(base, path string) string {
	return strings.TrimRight(base, "/") + "/apisix/admin" + path
}

// adminTarget is one address an instance can be configured through.
type adminTarget struct {
	url string
	// key is the admin key of that address, sent to no other.
	key    string
	client *http.Client
	// own says it is the instance's own Admin API, not another server's.
	own bool
}

// clusterAdmin knows the other servers of the standard clusters. Until
// UseClusterAdmin is called, an instance has its own Admin API and no other.
var clusterAdmin atomic.Pointer[ClusterAdmin]

// UseClusterAdmin has every call to the Admin API of a standard cluster go
// through another of its servers when the first does not answer.
func UseClusterAdmin(a *ClusterAdmin) { clusterAdmin.Store(a) }

// CallAdminAPI sends a request to an instance's Admin API, with the admin key
// of the address it goes to.
// Every call the dashboard makes to one goes through here. The client is the
// caller's: how long an answer is worth waiting for depends on what it is for.
//
// A standard cluster is configured through any of its servers: one that cannot
// be reached is passed over for the next (clusters spec §4.3). A write that
// was sent is not sent again, whatever became of it: ErrWriteOutcomeUnknown.
func CallAdminAPI(ctx context.Context, client *http.Client, instance *models.Instance, call AdminCall) (*http.Response, error) {
	targets := []adminTarget{ownAdminAPI(instance, client)}
	a := clusterAdmin.Load()
	if a != nil {
		targets = a.targets(ctx, client, instance)
	}
	alone := len(targets) == 1

	// What the instance's own Admin API answered, which is the answer when no
	// server has a better one.
	var ownResp *http.Response
	var ownErr error
	for i, target := range targets {
		connectTimeout := time.Duration(0)
		if i < len(targets)-1 {
			connectTimeout = adminConnectTimeout
		}
		resp, sent, err := sendAdminCall(ctx, target, call, connectTimeout)
		if err != nil && sent && !call.reads() {
			// Logged rather than returned: it names the server's address.
			log.Printf("[instance %s] the Admin API at %s did not answer a write: %v", instance.ID, target.url, err)
			err = ErrWriteOutcomeUnknown
		}
		if alone {
			return resp, err
		}
		failed := err != nil || gatewayFailure(resp.StatusCode)
		// A caller that went away says nothing of the server.
		if ctx.Err() == nil {
			a.setFailing(instance.ID, target.url, failed)
		}
		if !failed || (sent && !call.reads()) {
			closeResponse(ownResp)
			return resp, err
		}
		if target.own {
			ownResp, ownErr = resp, err
		} else {
			closeResponse(resp)
		}
		if ctx.Err() != nil {
			closeResponse(ownResp)
			return nil, ctx.Err()
		}
		log.Printf("[instance %s] the Admin API at %s is not answering", instance.ID, target.url)
	}
	return ownResp, ownErr
}

// ownAdminAPI is the instance's own Admin API, called with the caller's client.
func ownAdminAPI(instance *models.Instance, client *http.Client) adminTarget {
	return adminTarget{url: instance.AdminAPIURL, key: instance.AdminKey, client: client, own: true}
}

// gatewayFailure is an answer given for a server that is not there, by
// whatever stands in front of it.
func gatewayFailure(status int) bool {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func closeResponse(resp *http.Response) {
	if resp != nil {
		resp.Body.Close()
	}
}

// sendAdminCall sends the request to one address. sent says it may have left:
// from the moment there is a connection to send it on, which is a little
// before its first byte is written. A connection is waited for
// connectTimeout at most, or as long as the client waits when that is zero.
func sendAdminCall(ctx context.Context, target adminTarget, call AdminCall, connectTimeout time.Duration) (resp *http.Response, sent bool, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer func() {
		if resp == nil {
			cancel(nil)
		}
	}()

	var mayHaveLeft atomic.Bool
	var connecting *time.Timer
	if connectTimeout > 0 {
		connecting = time.AfterFunc(connectTimeout, func() {
			cancel(fmt.Errorf("no connection within %s", connectTimeout))
		})
		defer connecting.Stop()
	}
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		// The transport asks for another connection of its own accord only
		// when nothing was written on the last one, for a write.
		GetConn: func(string) { mayHaveLeft.Store(false) },
		GotConn: func(httptrace.GotConnInfo) {
			mayHaveLeft.Store(true)
			if connecting != nil {
				connecting.Stop()
			}
		},
	})

	req, err := http.NewRequestWithContext(ctx, call.Method, adminURLAt(target.url, call.Path), bytes.NewReader(call.Body))
	if err != nil {
		return nil, false, err
	}
	if call.Header != nil {
		req.Header = call.Header.Clone()
	}
	if target.key != "" {
		req.Header.Set("X-API-Key", target.key)
	}
	resp, err = target.client.Do(req)
	if err != nil {
		// A connection given up on reads as "context canceled" otherwise.
		if cause := context.Cause(ctx); cause != nil && errors.Is(err, context.Canceled) && !errors.Is(cause, context.Canceled) {
			err = fmt.Errorf("%s %q: %w", req.Method, req.URL, cause)
		}
		return nil, mayHaveLeft.Load(), err
	}
	// The context has to outlive this function, for the body to be read.
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, true, nil
}

// cancelOnClose ends a request's context when its answer has been read.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelCauseFunc
}

func (b *cancelOnClose) Close() error {
	err := b.ReadCloser.Close()
	b.cancel(nil)
	return err
}

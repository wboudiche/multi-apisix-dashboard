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
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// TestCallAdminAPI: the instance's address and key, the caller's method, path,
// header and body.
func TestCallAdminAPI(t *testing.T) {
	type seen struct{ method, uri, key, accept, body string }
	var got seen
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = seen{r.Method, r.RequestURI, r.Header.Get("X-API-Key"), r.Header.Get("Accept"), string(body)}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	callersHeader := http.Header{"Accept": {"text/plain"}, "X-Api-Key": {"the caller's"}}
	for _, tt := range []struct {
		name     string
		instance models.Instance
		call     AdminCall
		want     seen
	}{
		{"a read", models.Instance{AdminAPIURL: server.URL, AdminKey: "k"},
			AdminCall{Path: "/routes?page=1"}, seen{"GET", "/apisix/admin/routes?page=1", "k", "", ""}},
		{"an address ending with a slash", models.Instance{AdminAPIURL: server.URL + "/", AdminKey: "k"},
			AdminCall{Path: "/routes"}, seen{"GET", "/apisix/admin/routes", "k", "", ""}},
		{"a write, under the instance's own key", models.Instance{AdminAPIURL: server.URL, AdminKey: "k"},
			AdminCall{Method: "PUT", Path: "/routes/a%2Fb", Header: callersHeader, Body: []byte(`{"uri":"/x"}`)},
			seen{"PUT", "/apisix/admin/routes/a%2Fb", "k", "text/plain", `{"uri":"/x"}`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := CallAdminAPI(context.Background(), http.DefaultClient, &tt.instance, tt.call)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusCreated || got != tt.want {
				t.Errorf("status %d, sent %+v, want %+v", resp.StatusCode, got, tt.want)
			}
		})
	}
	if callersHeader.Get("X-API-Key") != "the caller's" {
		t.Error("the caller's header was changed")
	}

	if _, err := CallAdminAPI(context.Background(), http.DefaultClient, &models.Instance{AdminAPIURL: "http://%zz"}, AdminCall{}); err == nil {
		t.Error("an address that cannot be read must be an error")
	}
}

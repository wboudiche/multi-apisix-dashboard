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
	"net/http"
	"strings"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// AdminCall is one request to an instance's Admin API.
type AdminCall struct {
	// Method is GET when empty.
	Method string
	// Path is what follows /apisix/admin, query included: "/routes?page=1".
	Path string
	// Header is sent with the request, under the instance's admin key.
	Header http.Header
	// Body is held whole rather than read from a stream, so that a request
	// can be sent again.
	Body []byte
}

// AdminURL is the address of a path of an instance's Admin API.
func AdminURL(instance *models.Instance, path string) string {
	return strings.TrimRight(instance.AdminAPIURL, "/") + "/apisix/admin" + path
}

// CallAdminAPI sends a request to an instance's Admin API, with its admin key.
// Every call the dashboard makes to one goes through here. The client is the
// caller's: how long an answer is worth waiting for depends on what it is for.
func CallAdminAPI(ctx context.Context, client *http.Client, instance *models.Instance, call AdminCall) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, call.Method, AdminURL(instance, call.Path), bytes.NewReader(call.Body))
	if err != nil {
		return nil, err
	}
	if call.Header != nil {
		req.Header = call.Header.Clone()
	}
	if instance.AdminKey != "" {
		req.Header.Set("X-API-Key", instance.AdminKey)
	}
	return client.Do(req)
}

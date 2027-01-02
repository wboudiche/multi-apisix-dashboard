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
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// codeRefusedCode marks a write refused because it sets code the gateway
// runs, which only an admin of the instance may do (#503).
const codeRefusedCode = "code_admin_only"

const codeRefusedMsg = "Only an admin of the instance may set code the gateway runs: a route's script, a serverless function, a body-transformer template."

// codePlugins are the plugins of APISIX that run code given in their
// configuration, inside the gateway and with its rights: Lua functions for
// the serverless pair, a lua-resty-template (whose {{ }} and {% %} are Lua)
// for body-transformer. Such code picks any upstream, reads the whole
// configuration and calls the Admin API, past every team check the proxy
// makes on a body. A plugin of that kind APISIX adds is added here.
var codePlugins = []string{"serverless-pre-function", "serverless-post-function", "body-transformer"}

// codeOf answers the code a resource's body sets, by where it sits: the
// route's script, and the configuration of each of the codePlugins. Read from
// the body as canonicalObject re-marshalled, which is what APISIX gets.
func codeOf(body []byte) map[string]any {
	var resource map[string]json.RawMessage
	if json.Unmarshal(body, &resource) != nil {
		return nil
	}
	code := map[string]any{}
	if raw, ok := resource["script"]; ok {
		var v any
		if json.Unmarshal(raw, &v) == nil && v != nil {
			code["script"] = v
		}
	}
	var plugins map[string]json.RawMessage
	if json.Unmarshal(resource["plugins"], &plugins) != nil {
		return code
	}
	for _, name := range codePlugins {
		if raw, ok := plugins[name]; ok {
			var v any
			if json.Unmarshal(raw, &v) == nil && v != nil {
				code["plugins."+name] = v
			}
		}
	}
	return code
}

// storedCode reads the resource at path from the gateway and answers the code
// it holds: none when it does not exist. An answer it cannot read is an
// error: the caller fails closed.
func (h *ProxyHandler) storedCode(ctx context.Context, instance *models.Instance, path string) (map[string]any, error) {
	resp, err := adminGet(ctx, instance, path)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("admin API returned status %d", resp.StatusCode)
	}
	var stored struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&stored); err != nil {
		return nil, err
	}
	return codeOf(stored.Value), nil
}

// codeRefused reports whether a non-admin's write sets code the gateway runs
// that the resource it replaces did not hold as it is: new code, or code
// changed. Code an admin put there and sent back unchanged stays, so the rest
// of the resource can still be edited; taking it out is not refused either.
func (h *ProxyHandler) codeRefused(ctx context.Context, instance *models.Instance, method, resourceID, path string, body []byte) (bool, error) {
	code := codeOf(body)
	if len(code) == 0 {
		return false, nil
	}
	if method != http.MethodPut || resourceID == "" {
		return true, nil
	}
	stored, err := h.storedCode(ctx, instance, path)
	if err != nil {
		return false, err
	}
	for where, v := range code {
		if held, ok := stored[where]; !ok || !reflect.DeepEqual(held, v) {
			return true, nil
		}
	}
	return false, nil
}

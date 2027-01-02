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
	"net/http"
	"strings"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

const (
	preFn      = `{"phase":"rewrite","functions":["return function() ngx.say('hi') end"]}`
	otherPreFn = `{"phase":"rewrite","functions":["return function() ngx.exit(200) end"]}`
	template   = `{"request":{"template":"{% ngx.say('x') %}"}}`
	script     = `"local _M = {} return _M"`
	filterFn   = `"function(vars) return vars.arg_x == '1' end"`
	preMeta    = `{"count":1,"time_window":60,"_meta":{"pre_function":"return function() end"}}`
)

// Code the gateway runs acts with its rights, past every check the proxy
// makes on a body: only an admin of the instance sets it (#503).
func TestProxyRefusesCodeToNonAdmins(t *testing.T) {
	dev := devT1T2
	dev.team = "t1"
	instanceAdmin := proxyCaller{
		role: models.RoleDeveloper,
		ui:   &models.UserInstance{Role: models.RoleInstanceAdmin, TeamIDs: []string{"t1"}},
		team: "t1",
	}
	superAdmin := proxyCaller{role: models.RoleSuperAdmin, team: "t1"}
	plugin := func(name, conf string) string {
		return `{"uri":"/x/*","plugins":{"` + name + `":` + conf + `}}`
	}
	// r1 as an admin left it: a pre-function, a template and a script.
	held := `{"id":"r1","uri":"/x/*","script":` + script + `,"filter_func":` + filterFn + `,"plugins":{"serverless-pre-function":` + preFn + `,"body-transformer":` + template + `,"limit-count":` + preMeta + `}}`

	cases := []struct {
		name         string
		who          proxyCaller
		method, path string
		stored       string
		body         string
		status       int
	}{
		{"pre-function on a new route", dev, http.MethodPost, "/routes", "", plugin("serverless-pre-function", preFn), 403},
		{"post-function on a route", dev, http.MethodPut, "/routes/r1", "", plugin("serverless-post-function", preFn), 403},
		{"body-transformer template", dev, http.MethodPut, "/routes/r1", "", plugin("body-transformer", template), 403},
		{"script on a route", dev, http.MethodPut, "/routes/r1", "", `{"uri":"/x/*","script":` + script + `}`, 403},
		{"new route by PUT with a script", dev, http.MethodPut, "/routes/n1", "", `{"uri":"/x/*","script":` + script + `}`, 403},
		{"collection PUT naming r1", dev, http.MethodPut, "/routes", "", `{"id":"r1","uri":"/x/*","plugins":{"serverless-pre-function":` + preFn + `}}`, 403},
		{"pre-function on a service", dev, http.MethodPut, "/services/s1", "", `{"plugins":{"serverless-pre-function":` + preFn + `}}`, 403},
		{"pre-function on a consumer", dev, http.MethodPut, "/consumers", "", `{"username":"u1","plugins":{"serverless-pre-function":` + preFn + `}}`, 403},
		{"pre-function on a consumer group", dev, http.MethodPut, "/consumer_groups/g1", "", `{"plugins":{"serverless-pre-function":` + preFn + `}}`, 403},
		{"filter_func on a new route", dev, http.MethodPost, "/routes", "", `{"uri":"/x/*","filter_func":` + filterFn + `}`, 403},
		{"_meta.pre_function on an ordinary plugin", dev, http.MethodPut, "/routes/r1", "", plugin("limit-count", preMeta), 403},
		{"_meta.pre_function on a consumer's plugin", dev, http.MethodPut, "/consumers/u1", "", `{"username":"u1","plugins":{"limit-count":` + preMeta + `}}`, 403},
		{"_meta.pre_function on a new stream route", dev, http.MethodPost, "/stream_routes", "", `{"plugins":{"limit-conn":{"conn":1,"burst":0,"default_conn_delay":0.1,"key":"remote_addr","_meta":{"pre_function":"return function() end"}}}}`, 403},
		{"a stream route without code", dev, http.MethodPost, "/stream_routes", "", `{"plugins":{"limit-conn":{"conn":1,"burst":0,"default_conn_delay":0.1,"key":"remote_addr"}}}`, 201},
		{"ai-prompt-template", dev, http.MethodPut, "/routes/r1", "",
			plugin("ai-prompt-template", `{"templates":[{"name":"t","template":{"model":"m","messages":[{"role":"user","content":"{% os.exit() %}"}]}}]}`), 403},
		{"_meta beside a _META of another type", dev, http.MethodPut, "/routes/r1", "",
			plugin("limit-count", `{"count":1,"time_window":60,"_meta":{"pre_function":"return function() end"},"_META":1}`), 403},
		{"_META is not read as _meta", dev, http.MethodPut, "/routes/r1", "",
			plugin("limit-count", `{"count":1,"time_window":60,"_META":{"pre_function":"x"}}`), 200},
		{"_meta.filter is not code", dev, http.MethodPut, "/routes/r1", "", plugin("limit-count", `{"count":1,"time_window":60,"_meta":{"filter":[["arg_x","==","1"]]}}`), 200},
		{"other plugins only", dev, http.MethodPut, "/routes/r1", "", plugin("limit-count", `{"count":1,"time_window":60}`), 200},
		{"a null script", dev, http.MethodPut, "/routes/r1", "", `{"uri":"/x/*","script":null}`, 200},

		// What an admin put there, sent back as it is, keeps the route editable.
		{"held code sent back, uri changed", dev, http.MethodPut, "/routes/r1", held,
			`{"uri":"/y/*","script":` + script + `,"filter_func":` + filterFn + `,"plugins":{"serverless-pre-function":` + preFn + `,"body-transformer":` + template + `,"limit-count":` + preMeta + `}}`, 200},
		{"held pre_function moved to another plugin", dev, http.MethodPut, "/routes/r1", held,
			plugin("limit-req", `{"rate":1,"burst":1,"key":"remote_addr","_meta":{"pre_function":"return function() end"}}`), 403},
		{"held code taken out", dev, http.MethodPut, "/routes/r1", held, `{"uri":"/x/*"}`, 200},
		{"held function changed", dev, http.MethodPut, "/routes/r1", held, plugin("serverless-pre-function", otherPreFn), 403},
		{"held script changed", dev, http.MethodPut, "/routes/r1", held, `{"uri":"/x/*","script":"return {}"}`, 403},
		{"a code plugin added beside the held one", dev, http.MethodPut, "/routes/r1", held,
			`{"uri":"/x/*","plugins":{"serverless-pre-function":` + preFn + `,"serverless-post-function":` + preFn + `}}`, 403},
		{"held code, but a POST", dev, http.MethodPost, "/routes", held, plugin("serverless-pre-function", preFn), 403},

		{"instance admin", instanceAdmin, http.MethodPut, "/routes/r1", "", plugin("serverless-pre-function", preFn), 200},
		{"super admin", superAdmin, http.MethodPut, "/routes/r1", "", `{"uri":"/x/*","script":` + script + `}`, 200},
	}
	for _, tc := range cases {
		f := newOIDCProxyFixture(t)
		if tc.stored != "" {
			f.stored["routes/r1"] = tc.stored
		}
		w := f.send(t, tc.who, tc.method, tc.path, tc.body)
		if w.Code != tc.status {
			t.Errorf("%s: status %d, want %d: %s", tc.name, w.Code, tc.status, w.Body)
		}
		if tc.status == 403 {
			if len(f.forwarded) != 0 {
				t.Errorf("%s: the write reached the gateway: %v", tc.name, f.forwarded)
			}
			if !strings.Contains(w.Body.String(), codeRefusedCode) {
				t.Errorf("%s: not refused as code: %s", tc.name, w.Body)
			}
		}
	}
}

// Whether the stored code is there cannot be read: the write is not let
// through on a guess.
func TestProxyCodeCheckFailsClosed(t *testing.T) {
	dev := devT1T2
	dev.team = "t1"
	f := newOIDCProxyFixture(t)
	f.getFails["routes/r1"] = true
	w := f.send(t, dev, http.MethodPut, "/routes/r1", `{"uri":"/x/*","script":`+script+`}`)
	if w.Code != http.StatusBadGateway || len(f.forwarded) != 0 {
		t.Errorf("status %d, forwarded %v: %s", w.Code, f.forwarded, w.Body)
	}
}

func TestCodeOf(t *testing.T) {
	got := codeOf([]byte(`{"script":"s","filter_func":"f","plugins":{"serverless-post-function":{"functions":["f"]},"limit-count":{"count":1,"_meta":{"pre_function":"p","priority":1}},"cors":{}}}`))
	if len(got) != 4 || got["script"] != "s" || got["filter_func"] != "f" ||
		got["plugins.serverless-post-function"] == nil || got["plugins.limit-count._meta.pre_function"] != "p" {
		t.Errorf("codeOf: %v", got)
	}
	if got := codeOf([]byte(`{"uri":"/x"}`)); len(got) != 0 {
		t.Errorf("no code: %v", got)
	}
	if got := codeOf([]byte(`not json`)); len(got) != 0 {
		t.Errorf("not json: %v", got)
	}
}

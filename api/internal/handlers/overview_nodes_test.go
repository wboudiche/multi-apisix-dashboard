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
	"encoding/json"
	"strings"
	"testing"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
)

// TestOverviewFor_HidesNodesFromOtherRoles — the overview is shared by every
// reader (#330): only the super admin's copy carries the cluster fields and
// the nodes, and trimming it for others leaves the shared value untouched.
func TestOverviewFor_HidesNodesFromOtherRoles(t *testing.T) {
	withNodes := models.InstanceHealth{
		InstanceID:       "cp",
		Name:             "CP",
		Status:           "Connected",
		NodesActiveCount: 2,
		NodesUnreachable: 1,
		ClusterHealth:    models.ClusterHealthDegraded,
		ClusterReason:    models.ClusterReasonNodeDown,
		Nodes:            []models.InstanceNodeHealth{{ID: "n1", Name: "dp-secret-name", State: "unreachable"}},
	}
	shared := &models.OverviewData{
		TotalInstances:  1,
		CurrentInstance: &withNodes,
		AllInstances:    []models.InstanceHealth{withNodes},
	}

	for _, role := range []string{models.RoleInstanceAdmin, models.RoleDeveloper, models.RoleViewer, ""} {
		out := overviewFor(role, shared)
		body, _ := json.Marshal(out)
		for _, leak := range []string{"dp-secret-name", "cluster_health", "cluster_reason", "nodes_active_count", `"nodes"`} {
			if strings.Contains(string(body), leak) {
				t.Errorf("role %q: the overview must not carry %s, got %s", role, leak, body)
			}
		}
		if out.TotalInstances != 1 || len(out.AllInstances) != 1 || out.AllInstances[0].Status != "Connected" || out.CurrentInstance.Name != "CP" {
			t.Errorf("role %q: the rest of the overview must stay, got %+v", role, out)
		}
	}

	if got := overviewFor(models.RoleSuperAdmin, shared); got != shared {
		t.Error("the super admin reads the shared overview as is")
	}
	if len(shared.AllInstances[0].Nodes) != 1 || shared.CurrentInstance.ClusterHealth != models.ClusterHealthDegraded {
		t.Error("trimming for one reader must not change the value every reader shares")
	}
	if overviewFor(models.RoleViewer, nil) != nil {
		t.Error("a nil overview stays nil")
	}
}

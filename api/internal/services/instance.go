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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"

	"github.com/google/uuid"
)

// ErrDuplicateInstanceName is returned when a create/update would leave two
// instances sharing a name. Names are compared case-insensitively so the list
// never shows two visually identical rows.
var ErrDuplicateInstanceName = errors.New("an instance with this name already exists")

type InstanceService struct {
	etcd NodeStore
	// nodes holds the nodes of the instances, which go with them.
	nodes *NodeService
}

func NewInstanceService(etcd *EtcdClient, nodes *NodeService) *InstanceService {
	return NewInstanceServiceWithStore(etcd, nodes)
}

// NewInstanceServiceWithStore builds an InstanceService over any store, as
// NewNodeServiceWithStore does: the seam the handler tests use to run an
// update against an in-memory fake, with its nodes on the same one.
func NewInstanceServiceWithStore(store NodeStore, nodes *NodeService) *InstanceService {
	return &InstanceService{etcd: store, nodes: nodes}
}

// NormalizeInstanceName returns the form used to compare instance names.
func NormalizeInstanceName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// NormalizeAdminAPIURL collapses the cosmetic differences between two spellings
// of the same Admin API endpoint (trailing slashes, scheme/host casing, an
// explicitly written default port) so they compare equal.
func NormalizeAdminAPIURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return strings.ToLower(trimmed)
	}

	parsed.Scheme = strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Host)
	switch {
	case parsed.Scheme == "http" && strings.HasSuffix(host, ":80"):
		host = strings.TrimSuffix(host, ":80")
	case parsed.Scheme == "https" && strings.HasSuffix(host, ":443"):
		host = strings.TrimSuffix(host, ":443")
	}
	parsed.Host = host

	return parsed.String()
}

// FindInstanceByName returns the instance whose name collides with candidate,
// or nil. excludeID lets an update ignore the record being updated.
// An empty candidate never collides.
func FindInstanceByName(instances []*models.Instance, candidate string, excludeID string) *models.Instance {
	normalized := NormalizeInstanceName(candidate)
	if normalized == "" {
		return nil
	}
	for _, instance := range instances {
		if instance == nil || instance.ID == excludeID {
			continue
		}
		if NormalizeInstanceName(instance.Name) == normalized {
			return instance
		}
	}
	return nil
}

// FindInstanceByID returns the instance with the given ID, or nil.
func FindInstanceByID(instances []*models.Instance, id string) *models.Instance {
	for _, instance := range instances {
		if instance != nil && instance.ID == id {
			return instance
		}
	}
	return nil
}

// FindInstanceByAdminAPIURL returns the instance already pointing at the same
// Admin API endpoint as candidate, or nil. Unlike names this is not an error -
// two instances may legitimately address one gateway with different admin keys -
// so callers use it to warn rather than to reject.
func FindInstanceByAdminAPIURL(instances []*models.Instance, candidate string, excludeID string) *models.Instance {
	normalized := NormalizeAdminAPIURL(candidate)
	if normalized == "" {
		return nil
	}
	for _, instance := range instances {
		if instance == nil || instance.ID == excludeID {
			continue
		}
		if NormalizeAdminAPIURL(instance.AdminAPIURL) == normalized {
			return instance
		}
	}
	return nil
}

// FindNameConflict reports whether another instance already uses the given name.
func (s *InstanceService) FindNameConflict(ctx context.Context, name string, excludeID string) (*models.Instance, error) {
	instances, err := s.ListInstances(ctx)
	if err != nil {
		return nil, err
	}
	return FindInstanceByName(instances, name, excludeID), nil
}

// FindAdminAPIURLConflict reports whether another instance already uses the
// given Admin API URL.
func (s *InstanceService) FindAdminAPIURLConflict(ctx context.Context, adminAPIURL string, excludeID string) (*models.Instance, error) {
	instances, err := s.ListInstances(ctx)
	if err != nil {
		return nil, err
	}
	return FindInstanceByAdminAPIURL(instances, adminAPIURL, excludeID), nil
}

// CreateInstance persists a new instance, rejecting a name already in use.
//
// The uniqueness check is read-then-write rather than an etcd transaction, here
// and in UpdateInstance. Only super_admins create instances, so a racing
// duplicate is unlikely, and the consequence is cosmetic: nothing is keyed on
// the name. If that ever changes, both need a compare-and-swap on a name-index
// key — and note UpdateInstance already tolerates pre-existing duplicates on
// purpose, so it cannot simply start rejecting them.
func (s *InstanceService) CreateInstance(ctx context.Context, instance *models.Instance) error {
	existing, err := s.ListInstances(ctx)
	if err != nil {
		return err
	}
	if conflict := FindInstanceByName(existing, instance.Name, ""); conflict != nil {
		return ErrDuplicateInstanceName
	}

	instance.Name = strings.TrimSpace(instance.Name)
	instance.ID = uuid.New().String()
	now := time.Now()
	instance.CreatedAt = models.NullTime(now)
	instance.UpdatedAt = models.NullTime(now)
	return s.etcd.PutJSON(ctx, models.KeyPrefixInstances+instance.ID, instance)
}

func (s *InstanceService) GetInstance(ctx context.Context, id string) (*models.Instance, error) {
	var instance models.Instance
	err := s.etcd.GetJSON(ctx, models.KeyPrefixInstances+id, &instance)
	if err != nil {
		return nil, err
	}
	if instance.ID == "" {
		return nil, nil
	}
	return &instance, nil
}

func (s *InstanceService) ListInstances(ctx context.Context) ([]*models.Instance, error) {
	instancesData, err := s.etcd.List(ctx, models.KeyPrefixInstances)
	if err != nil {
		return nil, err
	}

	instances := make([]*models.Instance, 0, len(instancesData))
	for _, data := range instancesData {
		var instance models.Instance
		if err := json.Unmarshal(data, &instance); err != nil {
			continue
		}
		instances = append(instances, &instance)
	}

	// Registration order, newest first (etcd.List returns a map, whose
	// iteration order is random — without the sort the list would reorder on
	// every read). Unknown dates last, id as the tie-break.
	sort.Slice(instances, func(i, j int) bool {
		return instanceListLess(instances[i], instances[j])
	})

	return instances, nil
}

// instanceListLess orders two instances newest-first by creation time, unknown
// dates last, id as the tie-break.
func instanceListLess(a, b *models.Instance) bool {
	az, bz := a.CreatedAt.IsZero(), b.CreatedAt.IsZero()
	if az != bz {
		return !az
	}
	if !az && !a.CreatedAt.Time().Equal(b.CreatedAt.Time()) {
		return a.CreatedAt.Time().After(b.CreatedAt.Time())
	}
	return a.ID < b.ID
}

// UpdateInstance persists changes to an instance, rejecting a rename onto a
// name another instance already holds.
//
// A save that leaves the name as it was is never rejected, even when the name
// does collide: uniqueness is newer than the data, so colliding records can
// already exist, and refusing to save them would leave them permanently
// un-editable with no way out. See the matching note in the update handler.
func (s *InstanceService) UpdateInstance(ctx context.Context, instance *models.Instance) error {
	existing, err := s.ListInstances(ctx)
	if err != nil {
		return err
	}

	stored := FindInstanceByID(existing, instance.ID)
	renaming := stored == nil ||
		NormalizeInstanceName(stored.Name) != NormalizeInstanceName(instance.Name)

	if renaming {
		if conflict := FindInstanceByName(existing, instance.Name, instance.ID); conflict != nil {
			return ErrDuplicateInstanceName
		}
	}

	instance.Name = strings.TrimSpace(instance.Name)
	// The creation date is the stored record's, as it is for a user: a caller
	// that built this from a request body carries none, and writing that over a
	// real date would erase it for good.
	if instance.CreatedAt.IsZero() {
		stored, err := s.GetInstance(ctx, instance.ID)
		if err != nil {
			return fmt.Errorf("instance %s not updated: its stored record could not be read: %w", instance.ID, err)
		}
		if stored != nil {
			instance.CreatedAt = stored.CreatedAt
		}
	}
	instance.UpdatedAt = models.NullTime(time.Now())
	return s.etcd.PutJSON(ctx, models.KeyPrefixInstances+instance.ID, instance)
}

// GetInstanceDependencies reports everything that still references the instance:
// the resources living on its gateway plus the dashboard's own records that
// point at it. Used to describe the blast radius before a delete.
func (s *InstanceService) GetInstanceDependencies(ctx context.Context, instance *models.Instance) (*models.InstanceDependencies, error) {
	deps := &models.InstanceDependencies{}

	// Gateway-side resources. A single failing probe means the counts cannot be
	// trusted, so all of them are reported as unknown rather than zero - a zero
	// here would tell the operator the instance is safe to delete.
	//
	// The probe order is fixed rather than ranging over the map: map iteration is
	// random, so a failure would otherwise report a different resource type (and
	// a different error) on each run.
	counts := []struct {
		resource string
		target   *int
	}{
		{"routes", &deps.Routes},
		{"services", &deps.Services},
		{"upstreams", &deps.Upstreams},
		{"consumers", &deps.Consumers},
		{"stream_routes", &deps.StreamRoutes},
	}
	deps.Reachable = true
	for _, c := range counts {
		count, err := s.countAdminResource(ctx, instance, c.resource)
		if err != nil {
			deps.Reachable = false
			// Keep the reason: "connection refused", "status 401" and "status
			// 404" lead an operator to completely different actions, and
			// collapsing them into a bare false has them guessing.
			deps.Error = fmt.Sprintf("%s: %v", c.resource, err)
			log.Printf("[instance %s] dependency probe failed against %s: %v",
				instance.ID, instance.AdminAPIURL, deps.Error)
			break
		}
		*c.target = count
	}
	if !deps.Reachable {
		deps.Routes, deps.Services, deps.Upstreams, deps.Consumers, deps.StreamRoutes = 0, 0, 0, 0, 0
	}

	// Dashboard-side records that would be orphaned.
	userAssignments, err := s.etcd.List(ctx, models.KeyPrefixUserInstances)
	if err != nil {
		return nil, err
	}
	for key := range userAssignments {
		if strings.HasSuffix(key, "/"+instance.ID) {
			deps.UserAssignments++
		}
	}

	ownership, err := s.etcd.List(ctx, models.KeyPrefixOwnership+instance.ID+"/")
	if err != nil {
		return nil, err
	}
	deps.OwnershipRecords = len(ownership)

	nodes, err := s.nodes.StoredNodes(ctx, instance.ID)
	if err != nil {
		return nil, err
	}
	deps.Nodes = len(nodes)

	return deps, nil
}

// countAdminResource returns how many resources of the given type the instance's
// Admin API reports. An error means the Admin API could not be read at all.
func (s *InstanceService) countAdminResource(ctx context.Context, instance *models.Instance, resource string) (int, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := CallAdminAPI(ctx, client, instance, AdminCall{Path: "/" + resource})
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// APISIX answers 400 "stream mode is disabled, can not add stream
		// routes" on a gateway whose config does not enable stream_proxy:
		// the resource type does not apply there at all. That is a count of
		// zero, not a broken gateway — reporting it as unknown made every
		// delete of a stream-less instance ask for a blind confirmation.
		if resp.StatusCode == http.StatusBadRequest && resource == "stream_routes" {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			return 0, nil
		}
		return 0, fmt.Errorf("APISIX returned status %d for %s", resp.StatusCode, resource)
	}

	// A body we cannot read a total out of must be an error, never a zero. The
	// caller turns any error into "counts unknown"; returning 0 instead would
	// tell the operator that nothing references the instance and let an
	// unforced delete through - the silent deletion this whole check prevents.
	// *total is a pointer so a response that simply omits the field is caught
	// too, not just one that fails to decode.
	var body struct {
		Total *int `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("unreadable %s response from the Admin API: %w", resource, err)
	}
	if body.Total == nil {
		return 0, fmt.Errorf("%s response from the Admin API carried no total", resource)
	}
	return *body.Total, nil
}

// DeleteInstance removes the instance together with the dashboard records that
// point at it. Without this cascade the /ownership/<instanceID>/... and
// /user_instances/<userID>/<instanceID> keys would linger in etcd forever.
//
// Resources on the gateway itself are deliberately left alone - they stay live
// on APISIX and are not the dashboard's to destroy. Callers are expected to have
// surfaced GetInstanceDependencies to the operator first.
// The three deletes are not a transaction, so the order matters: the instance
// record goes FIRST, because it is what makes the instance usable at all.
//
// Deleting the ownership records first would be actively dangerous. The proxy
// authorizes a non-admin write with
//
//	if ownerTeamID != "" && ownerTeamID != effectiveTeamID { deny }
//
// so a resource with no ownership record is writable by every team. If the
// cascade failed after wiping ownership but before removing the instance, the
// instance would still be live and selectable with every resource on it
// unowned — any developer could then edit or delete another team's routes.
// Removing the instance record first makes the same partial failure inert: the
// proxy rejects the instance outright, and the leftover keys are harmless
// orphans that a retry cleans up.
func (s *InstanceService) DeleteInstance(ctx context.Context, id string) error {
	if err := s.etcd.Delete(ctx, models.KeyPrefixInstances+id); err != nil {
		return err
	}

	// Cascade delete nodes
	if err := s.nodes.CascadeDeleteNodes(ctx, id); err != nil {
		return fmt.Errorf("instance %s deleted, but its nodes remain: %w", id, err)
	}

	if err := s.etcd.DeletePrefix(ctx, models.KeyPrefixOwnership+id+"/"); err != nil {
		return fmt.Errorf("instance %s deleted, but its ownership records remain: %w", id, err)
	}

	userAssignments, err := s.etcd.List(ctx, models.KeyPrefixUserInstances)
	if err != nil {
		return fmt.Errorf("instance %s deleted, but its user assignments remain: %w", id, err)
	}
	for key := range userAssignments {
		if strings.HasSuffix(key, "/"+id) {
			if err := s.etcd.Delete(ctx, key); err != nil {
				return fmt.Errorf("instance %s deleted, but user assignment %s remains: %w", id, key, err)
			}
		}
	}

	return nil
}

// maxProbeResponseBytes caps what the connection test reads. The address is
// one the dashboard was given rather than one it verified, and an answer
// without an end would otherwise be read without one. The probe asks for ten
// rows, so a gateway that needs more than this is answering something else.
const maxProbeResponseBytes = 1 << 20 // 1 MiB

// adminProbePath is what a connection test asks for.
//
// Paged deliberately: the probe wants the shape of the answer and the total,
// not the services themselves. Unpaged, this downloaded every service on the
// gateway - on a poll every thirty seconds, per reader - and a list past the
// read cap came back truncated, which reads as "not an Admin API" for a
// gateway that is perfectly well (#288).
const adminProbePath = "/services?page=1&page_size=10"

// TestConnection tests whether the instance's own Admin API answers.
func (s *InstanceService) TestConnection(ctx context.Context, instance *models.Instance) error {
	if instance.AdminAPIURL == "" {
		return fmt.Errorf("admin API URL is empty")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, _, err := sendAdminCall(ctx, ownAdminAPI(instance, client), AdminCall{Path: adminProbePath}, 0)
	return probeOutcome(resp, err, instance)
}

// AdminCheckTimeout is how long CheckConnected waits for each Admin API it
// tries.
const AdminCheckTimeout = 5 * time.Second

// CheckConnected tests whether the instance can be configured: through its own
// Admin API, or another server's for a standard cluster.
func (s *InstanceService) CheckConnected(ctx context.Context, instance *models.Instance) error {
	if instance.AdminAPIURL == "" {
		return fmt.Errorf("admin API URL is empty")
	}
	client := &http.Client{Timeout: AdminCheckTimeout}
	resp, err := CallAdminAPI(ctx, client, instance, AdminCall{Path: adminProbePath})
	return probeOutcome(resp, err, instance)
}

func probeOutcome(resp *http.Response, err error, instance *models.Instance) error {
	if err != nil {
		return fmt.Errorf("connection failed: %w", err)
	}
	defer resp.Body.Close()
	return readAdminProbe(resp, instance.AdminAPIURL)
}

// readAdminProbe says whether the answer to adminProbePath is an Admin API's.
func readAdminProbe(resp *http.Response, adminURL string) error {
	targetURL := adminURLAt(adminURL, adminProbePath)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("APISIX returned status %d", resp.StatusCode)
	}

	// A status is not an answer. This is the probe an operator presses to find
	// out whether the address they typed is the right one, and anything with a
	// catch-all handler says 2xx here: this dashboard's own URL serves its
	// index for a path it does not know, and so does any single-page app or
	// portal in front of a gateway. Confirming such an address is the one
	// thing this test must not do (#288).
	//
	// The shape asked for is the one the counting paths already require, so a
	// gateway that passes this test is one whose resources can be counted:
	// countAdminResource and OverviewService.fetchResourceCount both read
	// `total` and treat an absent one as unknown.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProbeResponseBytes+1))
	if err != nil {
		return fmt.Errorf("could not read the answer from %s: %w", targetURL, err)
	}
	// Said apart from a malformed answer: a body this long is a gateway this
	// probe cannot check, not a gateway that failed it. Reading one byte past
	// the cap is what tells the two apart at all.
	if len(body) > maxProbeResponseBytes {
		return fmt.Errorf("the answer from %s was too large to check", targetURL)
	}
	var probe struct {
		Total *int `json:"total"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || probe.Total == nil {
		return fmt.Errorf("%s answered, but not as an APISIX Admin API", targetURL)
	}

	return nil
}

func NewEtcdClientFromEndpoint(endpoint string) (*EtcdClient, error) {
	// This is a simple wrapper for testing connection
	// In production, you'd want proper TLS and authentication
	return &EtcdClient{}, nil
}

// CheckConnection is a placeholder for instance connectivity testing
func (e *EtcdClient) TestInstanceConnection(ctx context.Context, endpoint string) error {
	// Placeholder - implement actual connection test
	return nil
}

/*
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"

	"github.com/gin-gonic/gin"
)

// ownerReader reads which team owns a resource. *services.OwnershipService
// satisfies it; a test does not need etcd to, as middleware.InstanceReader
// already does for the permission check.
type ownerReader interface {
	GetOwner(ctx context.Context, instanceID, resourceType, resourceID string) (string, error)
}

// nodeReader reads nodes for targeted route tests.
type nodeReader interface {
	GetNode(ctx context.Context, instanceID, nodeID string) (*models.Node, error)
	ListNodes(ctx context.Context, instanceID string) ([]*models.Node, error)
}

// configReader reads configuration values.
type configReader interface {
	GetNodePollConcurrency() int
	GetNodeAllowLoopback() bool
	GetNodePollTimeout() int
	GetNodeBlockedCIDRs() []*net.IPNet
	GetNodeBlockCGNAT() bool
}

// The refusals this endpoint has of its own, named so the UI can say them in
// the operator's language rather than showing the sentence below (#311).
const (
	routeTestBadPathCode        = "route_test_bad_path"
	routeTestOtherTeamCode      = "route_test_other_team"
	routeTestNoSuchRouteCode    = "route_test_no_such_route"
	routeTestNotMatchedCode     = "route_test_path_not_matched"
	routeTestHostNotMatchedCode = "route_test_host_not_matched"
	routeTestUnverifiedCode     = "route_test_unverified"
)

// httpClientBuilder builds an HTTP client for route testing.
// Production code uses the real guard; tests inject a mock that allows loopback.
type httpClientBuilder interface {
	BuildClient(allowLoopback bool, timeoutSec int) *http.Client
}

// realClientBuilder wraps the production node guard, with the ranges
// NODE_BLOCK_CGNAT and NODE_BLOCKED_CIDRS add.
type realClientBuilder struct {
	blockCGNAT bool
	blocked    []*net.IPNet
}

func (r *realClientBuilder) BuildClient(allowLoopback bool, timeoutSec int) *http.Client {
	guard := services.NodeGuard{
		AllowLoopback: allowLoopback,
		Timeout:       time.Duration(timeoutSec) * time.Second,
		BlockCGNAT:    r.blockCGNAT,
		BlockedCIDRs:  r.blocked,
		// Within the dashboard's ceiling, as the test on the instance's own
		// gateway is (#330).
		ProbeSlots: true,
	}
	return services.BuildHTTPClient(guard)
}

type RouteTestHandler struct {
	ownershipService ownerReader
	nodeService      nodeReader
	config           configReader
	clientBuilder    httpClientBuilder
}

// The instance comes from middleware.RequireResourcePermission, on the route.
// The ownership store is read here, to answer whose route is being tested
// (#311).
func NewRouteTestHandler(ownershipService ownerReader, nodeService nodeReader, config configReader) *RouteTestHandler {
	return &RouteTestHandler{
		ownershipService: ownershipService,
		nodeService:      nodeService,
		config:           config,
		clientBuilder: &realClientBuilder{
			blockCGNAT: config.GetNodeBlockCGNAT(),
			blocked:    config.GetNodeBlockedCIDRs(),
		},
	}
}

type TestRouteRequest struct {
	// RouteID names the route being tested. Required: the endpoint used to take
	// any path and send it, so a developer in one team could send a DELETE to a
	// route of another team's that they cannot even see in the list (#311).
	RouteID string            `json:"route_id" binding:"required"`
	Method  string            `json:"method" binding:"required"`
	Path    string            `json:"path" binding:"required"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// Query is a map, as the drawer sends it. It was a string, which no client
	// ever sent: a test carrying a parameter was refused where it was bound,
	// before it could reach the gateway (#256).
	Query map[string]string `json:"query"`
	// Target optionally specifies where to send the test request.
	// When nil: uses instance.gateway_url and returns legacy single-object response.
	// When present: returns array format RouteTestResponse.
	Target *models.RouteTestTarget `json:"target,omitempty"`
}

type TestRouteResponse struct {
	Status     int               `json:"status"`
	StatusText string            `json:"status_text"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
	DurationMs int64             `json:"duration_ms"`
}

// TestRoute forwards a test request to the instance's gateway URL and returns the response
func (h *RouteTestHandler) TestRoute(c *gin.Context) {
	instance := middleware.GetInstance(c)
	if instance == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Instance not resolved"})
		return
	}

	var req TestRouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// If Target is present, use new targeted testing logic
	if req.Target != nil {
		h.testRouteTargeted(c, instance, &req)
		return
	}

	// Legacy path: Target is nil, use existing behavior
	if instance.GatewayURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instance has no gateway_url configured"})
		return
	}

	// Construct the target URL from the instance's GatewayURL. The user-supplied
	// path must be an absolute path and must not be able to redirect the request
	// to a different host/scheme (e.g. "@evil.com/" abusing URL userinfo parsing,
	// which would turn this into a readable SSRF against internal services).
	if !strings.HasPrefix(req.Path, "/") || strings.HasPrefix(req.Path, "//") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "path must be an absolute path beginning with '/'"})
		return
	}
	base, err := url.Parse(strings.TrimRight(instance.GatewayURL, "/"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "instance gateway_url is invalid"})
		return
	}
	parsed, perr := url.Parse(strings.TrimRight(instance.GatewayURL, "/") + req.Path)
	if perr != nil || parsed.Scheme != base.Scheme || parsed.Host != base.Host || parsed.User != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid path"})
		return
	}
	// A "." or ".." segment is refused before anything reads the path: nginx and
	// APISIX collapse them, so /mine/../victim is checked against the route's
	// uri as written and sent as the gateway resolves it, which is how a path
	// bound to one route reached another (#311). invalidProxyPath refuses the
	// same shapes on the Admin API side, for the same reason (#191).
	if invalidProxyPath(parsed.Path) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "path must not contain a '.', '..' or empty segment",
			"code":  routeTestBadPathCode,
		})
		return
	}
	// A fragment is never sent, and a path carrying one would quietly drop the
	// parameters with it.
	if parsed.Fragment != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "path must not carry a fragment"})
		return
	}
	// Whose route this is, and whether the path belongs to it. The gateway is
	// the data plane and would answer anybody who can reach it - but it is the
	// dashboard that sits on its network, and an account that may write routes
	// on this instance is not thereby entitled to send traffic at another
	// team's (#311).
	scope := callerTeamScope(c)
	isAdmin, teamID := scope.isAdmin, scope.acting
	if scope.foreign {
		c.JSON(http.StatusForbidden, gin.H{
			"error": teamNotAssignedMsg,
			"code":  teamNotAssignedCode,
		})
		return
	}
	if !isAdmin {
		owner, err := h.ownershipService.GetOwner(c.Request.Context(), instance.ID, "routes", req.RouteID)
		// For the record below: the team this caller was let through as. With
		// several teams and none named there is no acting team, and the line
		// would read like a teamless account's.
		teamID = owner
		if err != nil {
			// Fail closed: a route whose owner cannot be read is not a route to
			// send a request to.
			c.JSON(http.StatusBadGateway, gin.H{
				"error": couldNotVerifyMsg,
				"code":  routeTestUnverifiedCode,
			})
			return
		}
		if !scope.mayAccess(owner) {
			c.JSON(http.StatusForbidden, gin.H{
				"error": otherTeamMsg,
				"code":  routeTestOtherTeamCode,
			})
			return
		}
		if !scope.mayWrite(owner) {
			c.JSON(http.StatusForbidden, gin.H{
				"error": teamReadOnlyMsg,
				"code":  teamReadOnlyCode,
			})
			return
		}
	}

	route, err := h.readRoute(c.Request.Context(), instance, req.RouteID)
	if err != nil {
		if errors.Is(err, errRouteNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "No such route on this instance",
				"code":  routeTestNoSuchRouteCode,
			})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{
			"error": couldNotVerifyMsg,
			"code":  routeTestUnverifiedCode,
		})
		return
	}
	// The path is checked after parsing, so a query string travels with the
	// request without taking part in the match.
	if !routeMatchesPath(route, parsed.Path) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "The path is not one this route matches",
			"code":  routeTestNotMatchedCode,
		})
		return
	}
	if !isAdmin && refusesHost(c, instance, &req) {
		return
	}

	// Quoted, so that a method or a path carrying a newline cannot write a line
	// of its own into the record of who tested what.
	log.Printf("[route-test] user=%q instance=%q route=%q team=%q admin=%t %q %q",
		middleware.GetUserID(c), instance.ID, req.RouteID, teamID, isAdmin, req.Method, parsed.Path)

	// Merged into whatever the path already asks for, rather than appended
	// behind a second "?", which left the last parameter of the path holding
	// the rest of the query and the gateway matching nothing (#256).
	parsed.RawQuery = queryFor(parsed.Query(), req.Query)
	targetURL := parsed.String()

	// Build the outgoing request
	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = bytes.NewBufferString(req.Body)
	}

	proxyReq, err := http.NewRequest(req.Method, targetURL, bodyReader)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to create request: " + err.Error()})
		return
	}

	setTestHeaders(proxyReq, req.Headers)

	// Execute with a 10 second timeout
	client := &http.Client{
		Timeout: 10 * time.Second,
		// Within the dashboard's ceiling on outbound connections, like the
		// connection test and the WSDL fetch: this dials the gateway from the
		// dashboard's own address (#330).
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         guardedDial,
			TLSHandshakeTimeout: 5 * time.Second,
			DisableKeepAlives:   true,
		},
	}

	start := time.Now()
	resp, err := client.Do(proxyReq)
	durationMs := time.Since(start).Milliseconds()

	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Request failed: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Failed to read response body: " + err.Error()})
		return
	}

	// Collect response headers
	respHeaders := make(map[string]string)
	for key, values := range resp.Header {
		if len(values) > 0 {
			respHeaders[key] = values[0]
		}
	}

	c.JSON(http.StatusOK, TestRouteResponse{
		Status:     resp.StatusCode,
		StatusText: http.StatusText(resp.StatusCode),
		Headers:    respHeaders,
		Body:       string(respBody),
		DurationMs: durationMs,
	})
}

// testRouteTargeted handles route testing with a specific target (node, instance, or all_nodes)
func (h *RouteTestHandler) testRouteTargeted(c *gin.Context, instance *models.Instance, req *TestRouteRequest) {
	// Validate target type
	switch req.Target.Type {
	case "instance", "node", "all_nodes":
		// Valid types
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid target type, must be instance, node, or all_nodes"})
		return
	}

	// all_nodes sends the request to every node at once: super admin only
	// (spec v3.0 §5.3, §7.2), and safe methods only, read from an allow-list -
	// a list of the unsafe ones let TRACE, CONNECT or any custom method fan
	// out N times.
	if req.Target.Type == "all_nodes" {
		if middleware.GetRole(c) != models.RoleSuperAdmin {
			c.JSON(http.StatusForbidden, gin.H{
				"error": "testing a route on all nodes is reserved to the super admin",
				"code":  models.ErrorCodeAllNodesSuperAdminOnly,
			})
			return
		}
		safeMethods := map[string]bool{
			http.MethodGet: true, http.MethodHead: true, http.MethodOptions: true,
		}
		if !safeMethods[strings.ToUpper(req.Method)] {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "unsafe method for all_nodes target",
				"code":  models.ErrorCodeUnsafeMethodForAllNodes,
			})
			return
		}
	}

	// For node target, validate node exists and is enabled BEFORE other checks
	var targetNode *models.Node
	if req.Target.Type == "node" {
		if req.Target.NodeID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "node_id is required when target type is node"})
			return
		}

		// Fetch the node
		node, err := h.nodeService.GetNode(c.Request.Context(), instance.ID, req.Target.NodeID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "node not found",
				"code":  models.ErrorCodeNodeNotFound,
			})
			return
		}

		targetNode = node

		// Check if node is enabled - 409 as per spec
		if !node.Enabled {
			c.JSON(http.StatusConflict, gin.H{
				"error": "node is disabled",
				"code":  models.ErrorCodeNodeDisabled,
			})
			return
		}

		// A test aimed at one node needs that node's traffic address: without
		// one there is nothing to send to, which the caller asked for by name,
		// so it is refused rather than answered with an empty result (spec
		// v3.1 §7). all_nodes still lists such nodes as skipped.
		if strings.TrimSpace(node.GatewayURL) == "" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"error": "this node has no gateway URL to test through",
				"code":  models.ErrorCodeNodeHasNoGateway,
			})
			return
		}
	}

	// Validate and perform RBAC checks (reused from legacy path)
	if !strings.HasPrefix(req.Path, "/") || strings.HasPrefix(req.Path, "//") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "path must be an absolute path beginning with '/'"})
		return
	}

	// Parse path and validate
	parsedPath, err := url.Parse(req.Path)
	if err != nil || parsedPath.User != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid path"})
		return
	}
	if invalidProxyPath(parsedPath.Path) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "path must not contain a '.', '..' or empty segment",
			"code":  routeTestBadPathCode,
		})
		return
	}
	if parsedPath.Fragment != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "path must not carry a fragment"})
		return
	}

	// RBAC and route ownership checks
	scope := callerTeamScope(c)
	isAdmin, teamID := scope.isAdmin, scope.acting
	if scope.foreign {
		c.JSON(http.StatusForbidden, gin.H{
			"error": teamNotAssignedMsg,
			"code":  teamNotAssignedCode,
		})
		return
	}
	if !isAdmin {
		owner, err := h.ownershipService.GetOwner(c.Request.Context(), instance.ID, "routes", req.RouteID)
		teamID = owner
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"error": couldNotVerifyMsg,
				"code":  routeTestUnverifiedCode,
			})
			return
		}
		if !scope.mayAccess(owner) {
			c.JSON(http.StatusForbidden, gin.H{
				"error": otherTeamMsg,
				"code":  routeTestOtherTeamCode,
			})
			return
		}
		if !scope.mayWrite(owner) {
			c.JSON(http.StatusForbidden, gin.H{
				"error": teamReadOnlyMsg,
				"code":  teamReadOnlyCode,
			})
			return
		}
	}

	// Read and validate route
	route, err := h.readRoute(c.Request.Context(), instance, req.RouteID)
	if err != nil {
		if errors.Is(err, errRouteNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "No such route on this instance",
				"code":  routeTestNoSuchRouteCode,
			})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{
			"error": couldNotVerifyMsg,
			"code":  routeTestUnverifiedCode,
		})
		return
	}
	if !routeMatchesPath(route, parsedPath.Path) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "The path is not one this route matches",
			"code":  routeTestNotMatchedCode,
		})
		return
	}
	if !isAdmin && refusesHost(c, instance, req) {
		return
	}

	// Log the test
	log.Printf("[route-test] user=%q instance=%q route=%q team=%q admin=%t target=%s %q %q",
		middleware.GetUserID(c), instance.ID, req.RouteID, teamID, isAdmin, req.Target.Type, req.Method, parsedPath.Path)

	// Dispatch based on target type
	var results []models.RouteTestResult

	switch req.Target.Type {
	case "instance":
		results = h.testRouteOnInstance(c.Request.Context(), instance, req, parsedPath)
	case "node":
		results = h.testRouteOnNode(c.Request.Context(), instance, req, parsedPath)
	case "all_nodes":
		results = h.testRouteOnAllNodes(c.Request.Context(), instance, req, parsedPath)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid target type"})
		return
	}

	// The address of a node is the super admin's to read.
	if targetNode != nil && middleware.GetRole(c) != models.RoleSuperAdmin {
		for i := range results {
			hideNodeAddress(&results[i], targetNode)
		}
	}

	c.JSON(http.StatusOK, models.RouteTestResponse{Results: results})
}

// hideNodeAddress takes a node's address out of the result of a test on it:
// the error, which quotes it, leaving its code, and a redirect to the host the
// request named, which is the node's own.
func hideNodeAddress(result *models.RouteTestResult, node *models.Node) {
	if result.Error != "" && result.ErrorCode == "" {
		result.ErrorCode = models.RouteTestErrorUnreachable
	}
	result.Error = ""

	location, err := url.Parse(result.Headers["Location"])
	if err != nil {
		delete(result.Headers, "Location")
		return
	}
	gateway, err := url.Parse(node.GatewayURL)
	if location.Host != "" && (err != nil || strings.EqualFold(location.Hostname(), gateway.Hostname())) {
		location.Scheme, location.Host = "", ""
		result.Headers["Location"] = location.String()
	}
}

// routeTestErrorCode says why a request got no answer, without its address.
func routeTestErrorCode(err error) string {
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return models.RouteTestErrorTimeout
	}
	return models.RouteTestErrorUnreachable
}

// maxRouteTestBody is how much of an answer a targeted test keeps. The page
// previews a hundred characters of it, and a test on all nodes holds one
// answer per node.
const maxRouteTestBody = 1 << 20 // 1 MiB

// testRouteOnInstance tests the route against the instance gateway
func (h *RouteTestHandler) testRouteOnInstance(ctx context.Context, instance *models.Instance, req *TestRouteRequest, parsedPath *url.URL) []models.RouteTestResult {
	if instance.GatewayURL == "" {
		return []models.RouteTestResult{{
			Target:        "instance",
			SkippedReason: models.ErrorCodeNoGatewayURL,
		}}
	}

	result := h.executeRouteTest(ctx, instance.GatewayURL, req, parsedPath)
	result.Target = "instance"
	return []models.RouteTestResult{result}
}

// testRouteOnNode tests the route against a specific node
// Note: validation (node exists, is enabled) is done in testRouteTargeted
func (h *RouteTestHandler) testRouteOnNode(ctx context.Context, instance *models.Instance, req *TestRouteRequest, parsedPath *url.URL) []models.RouteTestResult {
	// Fetch the node (already validated to exist and be enabled)
	node, err := h.nodeService.GetNode(ctx, instance.ID, req.Target.NodeID)
	if err != nil {
		// Should not happen since we validated earlier, but defensive
		return []models.RouteTestResult{{
			Target: "node",
			NodeID: req.Target.NodeID,
			Error:  fmt.Sprintf("node not found: %v", err),
		}}
	}

	// Check if node has gateway_url
	if node.GatewayURL == "" {
		return []models.RouteTestResult{{
			Target:        "node",
			NodeID:        node.ID,
			NodeName:      node.Name,
			SkippedReason: models.ErrorCodeNoGatewayURL,
		}}
	}

	result := h.executeRouteTest(ctx, node.GatewayURL, req, parsedPath)
	result.Target = "node"
	result.NodeID = node.ID
	result.NodeName = node.Name
	return []models.RouteTestResult{result}
}

// testRouteOnAllNodes tests the route against all enabled nodes with gateway_url,
// and lists the enabled ones without it as skipped (spec v3.0 §7, rule 5).
// Note: method safety validation is done in testRouteTargeted
func (h *RouteTestHandler) testRouteOnAllNodes(ctx context.Context, instance *models.Instance, req *TestRouteRequest, parsedPath *url.URL) []models.RouteTestResult {
	// Fetch all nodes
	nodes, err := h.nodeService.ListNodes(ctx, instance.ID)
	if err != nil {
		return []models.RouteTestResult{{
			Target: "all_nodes",
			Error:  fmt.Sprintf("failed to list nodes: %v", err),
		}}
	}

	// Left out of the results, an untested node would read as one that passed.
	var targetNodes []*models.Node
	var skipped []models.RouteTestResult
	for _, node := range nodes {
		switch {
		case !node.Enabled:
		case node.GatewayURL != "":
			targetNodes = append(targetNodes, node)
		default:
			skipped = append(skipped, models.RouteTestResult{
				Target:        "node",
				NodeID:        node.ID,
				NodeName:      node.Name,
				SkippedReason: models.ErrorCodeNoGatewayURL,
			})
		}
	}

	if len(targetNodes) == 0 {
		return []models.RouteTestResult{{
			Target:        "all_nodes",
			SkippedReason: models.ErrorCodeNoTestableNode,
		}}
	}

	// Fan out to all nodes with concurrency control
	concurrency := h.config.GetNodePollConcurrency()
	sem := make(chan struct{}, concurrency)
	resultsChan := make(chan models.RouteTestResult, len(targetNodes))
	var wg sync.WaitGroup

	for _, node := range targetNodes {
		wg.Add(1)
		sem <- struct{}{} // Acquire
		go func(n *models.Node) {
			defer wg.Done()
			defer func() { <-sem }() // Release

			result := h.executeRouteTest(ctx, n.GatewayURL, req, parsedPath)
			result.Target = "node"
			result.NodeID = n.ID
			result.NodeName = n.Name
			resultsChan <- result
		}(node)
	}

	// Close resultsChan after all goroutines complete
	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect results
	var results []models.RouteTestResult
	for result := range resultsChan {
		results = append(results, result)
	}

	return append(results, skipped...)
}

// executeRouteTest performs the actual HTTP request to a gateway URL
func (h *RouteTestHandler) executeRouteTest(ctx context.Context, gatewayURL string, req *TestRouteRequest, parsedPath *url.URL) models.RouteTestResult {
	// Construct target URL from the stored address's scheme, host and path
	// prefix only: a query or fragment kept in an older record must not shift
	// the path the test requests (spec v3.0 §5.4.2).
	baseURL, err := services.NodeBaseURL(gatewayURL)
	if err != nil {
		return models.RouteTestResult{
			Error: fmt.Sprintf("invalid gateway_url: %v", err),
		}
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return models.RouteTestResult{
			Error: fmt.Sprintf("invalid gateway_url: %v", err),
		}
	}

	// The path as it was typed, escapes included. Decoded here, it was decoded
	// once more by the gateway: "%252e%252e" passed the checks above as a name
	// and left as "..", which reaches a route that is not the caller's (#311).
	fullURL, err := url.Parse(baseURL + parsedPath.EscapedPath())
	if err != nil || fullURL.Scheme != base.Scheme || fullURL.Host != base.Host || fullURL.User != nil {
		return models.RouteTestResult{
			Error: "failed to construct target URL",
		}
	}

	// Merge query parameters
	fullURL.RawQuery = queryFor(parsedPath.Query(), req.Query)
	targetURL := fullURL.String()

	// Build request body
	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = bytes.NewBufferString(req.Body)
	}

	httpReq, err := http.NewRequestWithContext(ctx, req.Method, targetURL, bodyReader)
	if err != nil {
		return models.RouteTestResult{
			Error: fmt.Sprintf("failed to create request: %v", err),
		}
	}

	setTestHeaders(httpReq, req.Headers)

	// Build HTTP client with node guard
	client := h.clientBuilder.BuildClient(
		h.config.GetNodeAllowLoopback(),
		h.config.GetNodePollTimeout(),
	)

	// Execute request
	start := time.Now()
	resp, err := client.Do(httpReq)
	durationMs := time.Since(start).Milliseconds()

	if err != nil {
		return models.RouteTestResult{
			DurationMs: durationMs,
			Error:      fmt.Sprintf("request failed: %v", err),
			ErrorCode:  routeTestErrorCode(err),
		}
	}
	defer resp.Body.Close()

	// Read response body
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxRouteTestBody))
	if err != nil {
		return models.RouteTestResult{
			Status:     resp.StatusCode,
			StatusText: http.StatusText(resp.StatusCode),
			DurationMs: durationMs,
			Error:      fmt.Sprintf("failed to read response body: %v", err),
			ErrorCode:  routeTestErrorCode(err),
		}
	}

	// Collect response headers
	headers := make(map[string]string)
	for key, values := range resp.Header {
		if len(values) > 0 {
			headers[key] = values[0]
		}
	}

	return models.RouteTestResult{
		Status:     resp.StatusCode,
		StatusText: http.StatusText(resp.StatusCode),
		DurationMs: durationMs,
		Headers:    headers,
		Body:       string(respBody),
	}
}

// setTestHeaders puts the headers of a route test on its request. A Host
// header becomes the request's Host: Go's client never sends Header["Host"],
// it sends r.Host, or else the host of the URL, which is the gateway's address
// (an IP or an internal name for a node). A route bound to a host then
// answered 404 on every node, which read as a route not propagated.
func setTestHeaders(r *http.Request, headers map[string]string) {
	for key, value := range headers {
		if strings.EqualFold(key, "Host") {
			r.Host = value
			continue
		}
		r.Header.Set(key, value)
	}
}

// queryFor is the query string of a test: what its path already carries, plus
// the parameters it was given, each escaped so a value cannot reshape the URL
// it lands in. A parameter replaces one of the same name in the path.
func queryFor(existing url.Values, query map[string]string) string {
	for key, value := range query {
		if key == "" {
			continue
		}
		existing.Set(key, value)
	}
	return existing.Encode()
}

// errRouteNotFound says the instance has no such route, which is a 404 for the
// caller rather than a failure to check.
var errRouteNotFound = errors.New("route not found")

// apisixRoute is the part of a route this handler reads. APISIX answers a
// detail read as {"value": {...}}, and has answered it flat in the past, so
// both shapes are accepted - a route that decodes to neither would otherwise
// read as one that matches nothing.
type apisixRoute struct {
	URI  string   `json:"uri"`
	URIs []string `json:"uris"`
}

// routeLookupTimeout bounds the read of the route being tested. It runs inside
// the probe slot middleware.LimitProbes holds for this request, and
// proxyClient's own timeout is thirty seconds: an Admin API that accepts a
// connection and never answers would hold that slot for all of it (#310).
const routeLookupTimeout = 5 * time.Second

func (h *RouteTestHandler) readRoute(ctx context.Context, instance *models.Instance, routeID string) (apisixRoute, error) {
	ctx, cancel := context.WithTimeout(ctx, routeLookupTimeout)
	defer cancel()

	resp, err := adminGet(ctx, instance, "/routes/"+url.PathEscape(routeID))
	if err != nil {
		return apisixRoute{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return apisixRoute{}, errRouteNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return apisixRoute{}, fmt.Errorf("admin API returned status %d", resp.StatusCode)
	}

	var body struct {
		Value *apisixRoute `json:"value"`
		apisixRoute
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return apisixRoute{}, err
	}
	if body.Value != nil {
		return *body.Value, nil
	}
	return body.apisixRoute, nil
}

// refusesHost answers the request, and reports true, when a Host header of the
// test is not one the route answers for. The gateway chooses the route by its
// host as well as by its path: with the same path on two hosts, the Host of a
// test sent it at the route of another team, which is what the check of the
// path closes for paths (#311). For a non-admin only: an admin may test any
// route.
func refusesHost(c *gin.Context, instance *models.Instance, req *TestRouteRequest) bool {
	var asked []string
	for key, value := range req.Headers {
		// Every spelling of it: setTestHeaders keeps any one of them. An empty
		// one leaves the gateway's own address.
		if strings.EqualFold(key, "Host") && value != "" {
			asked = append(asked, value)
		}
	}
	if len(asked) == 0 {
		return false
	}
	// Its own hosts, or its service's when it has none.
	route, err := readRoute(c.Request.Context(), instance, req.RouteID)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"error": couldNotVerifyMsg,
			"code":  routeTestUnverifiedCode,
		})
		return true
	}
	for _, host := range asked {
		if !hostMatches(route.Hosts, host) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "The Host header is not a host this route answers for",
				"code":  routeTestHostNotMatchedCode,
			})
			return true
		}
	}
	return false
}

// hostMatches reports whether a Host header names one of the hosts, read as
// APISIX reads them: whatever the case and the port, and "*.example.com" for
// any name under example.com, at any depth.
func hostMatches(hosts []string, header string) bool {
	name, port, _ := strings.Cut(strings.ToLower(header), ":")
	// Only what every reader after this one takes for the same host.
	if strings.Trim(port, "0123456789") != "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-._") != "" {
		return false
	}
	for _, host := range hosts {
		host = strings.ToLower(host)
		if suffix, wildcard := strings.CutPrefix(host, "*"); wildcard {
			if len(name) > len(suffix) && strings.HasSuffix(name, suffix) {
				return true
			}
		} else if name == host {
			return true
		}
	}
	return false
}

// routeMatchesPath reports whether path is one the route accepts.
//
// It reads APISIX's uri forms - lua-resty-radixtree's - and not APISIX's
// matching: a route also selects on host, method, vars and priority, so a
// request can still reach a route this did not name. What it closes is naming
// one route and sending the request at another, which is what the endpoint was
// open to (#311).
//
//	/a/b        exactly that path
//	/a/:name    one segment, whatever it holds
//	/a/*        the rest of the path, and /a/*name the same with a name
func routeMatchesPath(route apisixRoute, path string) bool {
	for _, uri := range append([]string{route.URI}, route.URIs...) {
		if uriMatchesPath(uri, path) {
			return true
		}
	}
	return false
}

func uriMatchesPath(uri, path string) bool {
	// A uri that names no absolute path matches nothing here. APISIX stores any
	// non-empty string, so "*" alone is storable - and would otherwise read as
	// a catch-all that matches every path there is.
	if !strings.HasPrefix(uri, "/") {
		return false
	}

	want := strings.Split(uri, "/")
	got := strings.Split(path, "/")
	for i, segment := range want {
		// A catch-all takes the rest, and needs a rest to take.
		if strings.HasPrefix(segment, "*") {
			return i < len(got)
		}
		if i >= len(got) {
			return false
		}
		// A parameter takes one segment, and an empty one is not a segment.
		if strings.HasPrefix(segment, ":") {
			if got[i] == "" {
				return false
			}
			continue
		}
		if got[i] != segment {
			return false
		}
	}
	return len(got) == len(want)
}

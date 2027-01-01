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
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/cache"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/config"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/handlers"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/middleware"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/models"
	"github.com/wboudiche/multi-apisix-dashboard/api/internal/services"
)

const (
	legacyDefaultJWTSecret = "your-secret-key-change-in-production"
	defaultAdminPassword   = "admin"
	minJWTSecretLength     = 32
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	if cfg.JWT.Secret == "" || cfg.JWT.Secret == legacyDefaultJWTSecret {
		log.Fatal("JWT_SECRET is required and must not be the documented default. Generate one with: openssl rand -hex 32")
	}
	if len(cfg.JWT.Secret) < minJWTSecretLength {
		log.Fatalf("JWT_SECRET must be at least %d bytes; got %d", minJWTSecretLength, len(cfg.JWT.Secret))
	}
	if cfg.Security.AdminPassword == defaultAdminPassword {
		log.Println("WARNING: ADMIN_PASSWORD is the documented default. Change the admin password from the UI immediately.")
	}

	etcdClient, err := services.NewEtcdClient(cfg.Etcd)
	if err != nil {
		log.Fatalf("Failed to connect to etcd: %v", err)
	}

	// Initialize services
	authService := services.NewAuthService(etcdClient, *cfg)
	nodeService := services.NewNodeService(etcdClient, cfg)
	instanceService := services.NewInstanceService(etcdClient, nodeService)
	teamService := services.NewTeamService(etcdClient)
	ownershipService := services.NewOwnershipService(etcdClient)
	// Once per etcd, before anything is served: plugin configs, SSLs and protos
	// became team-owned in #455, and the records old writes left for them named
	// a team nobody chose. Fatal: served without it, those records would go on
	// deciding who sees what, and a backend that cannot reach etcd here serves
	// nothing anyway. The next start tries again - the marker is set last.
	// Bounded: the etcd client retries an unreachable endpoint forever, so
	// without a deadline the start hung here instead of failing.
	migrateCtx, cancelMigrate := context.WithTimeout(context.Background(), 30*time.Second)
	dropped, err := ownershipService.DropRecordsFromBeforeTeamOwnership(migrateCtx)
	cancelMigrate()
	if err != nil {
		log.Fatalf("Could not drop the ownership records written before #455: %v", err)
	}
	if dropped > 0 {
		log.Printf("Dropped %d ownership record(s) of plugin configs, SSLs or protos written before they were team-owned (#455)", dropped)
	}
	labelService := services.NewLabelService(etcdClient)
	maintenanceService := services.NewMaintenanceService(etcdClient)
	overviewService := services.NewOverviewService(instanceService, ownershipService)
	policyService := services.NewPolicyService(etcdClient)
	groupingService := services.NewInstanceGroupingService(etcdClient, instanceService)

	// Initialize node polling infrastructure
	nodeStatusCache := cache.NewNodeStatusCache()
	// A state whose last check is older than three poll intervals reads as
	// unknown (spec v3.0 §3.2): a stuck poller must not leave a stale
	// "healthy" on screen. The interval was validated by config.Load.
	if pollInterval, err := time.ParseDuration(cfg.Node.PollInterval); err == nil {
		nodeStatusCache.SetStaleAfter(3 * pollInterval)
	}
	// The servers of a standard cluster, through which it is configured when
	// its own Admin API does not answer.
	clusterAdmin := services.NewClusterAdmin(etcdClient, cfg)
	services.UseClusterAdmin(clusterAdmin)
	nodePoller := services.NewNodePoller(etcdClient, cfg, nodeStatusCache).WithClusterAdmin(clusterAdmin, nodeService).WithDNS(nodeService.DNS())

	// The overview reads the poller's cache for the decoupled instances'
	// cluster fields (spec v3.0 §6.9) — wired here, where both sides exist.
	overviewService.WithNodeSupervision(nodeService, nodeStatusCache)

	// Start poller in background
	pollerCtx, cancelPoller := context.WithCancel(context.Background())
	defer cancelPoller()
	go nodePoller.Start(pollerCtx)

	// Initialize handlers
	authHandler := handlers.NewAuthHandler(authService, teamService, policyService)
	nodeHandler := handlers.NewNodeHandler(nodeService, instanceService, cfg, nodeStatusCache, nodePoller).WithClusterAdmin(clusterAdmin)
	teamHandler := handlers.NewTeamHandler(teamService, ownershipService, authService)
	overviewHandler := handlers.NewOverviewHandler(overviewService)
	upstreamHandler := handlers.NewUpstreamHandler()
	routeTestHandler := handlers.NewRouteTestHandler(ownershipService, nodeService, cfg)
	labelHandler := handlers.NewLabelHandler(labelService, authService)
	wsdlHandler := handlers.NewWsdlHandler()
	settingsHandler := handlers.NewSettingsHandler(policyService, groupingService)
	maintenanceHandler := handlers.NewMaintenanceHandler(maintenanceService)
	idpService := services.NewIdPService(etcdClient)
	instanceHandler := handlers.NewInstanceHandler(instanceService, authService, teamService, nodeService, nodeStatusCache, idpService, groupingService)
	proxyHandler := handlers.NewProxyHandler(instanceService, ownershipService, idpService)
	readRouteHosts, listRoutes := handlers.NewIdPRouteReaders()
	// One Keycloak client per connection, so its service-account token is
	// fetched once per expiry rather than on every request.
	keycloakClients := services.NewKeycloakClients(func(p *models.IdentityProvider) services.KeycloakAPI {
		return services.NewKeycloakClient(p, nil)
	})
	idpHandler := handlers.NewIdPHandler(idpService, ownershipService, instanceService,
		keycloakClients.For, readRouteHosts, listRoutes)

	// Check for default admin creation
	if etcdClient != nil {
		if err := createDefaultData(etcdClient, authService, teamService, cfg.Security.AdminPassword); err != nil {
			log.Printf("Warning: Failed to create default data: %v", err)
		}
	}

	// Setup router
	router := setupRouter(authService, instanceService, authHandler, instanceHandler, nodeHandler, teamHandler, overviewHandler, proxyHandler, upstreamHandler, routeTestHandler, labelHandler, wsdlHandler, settingsHandler, maintenanceHandler, idpHandler, cfg.Server.UIDir)

	port := os.Getenv("PORT")
	if port == "" {
		port = cfg.Server.Port
	}

	addr := net.JoinHostPort(cfg.Server.Host, port)
	log.Printf("Server starting on %s", addr)
	// Timeouts rather than router.Run's none. A client that stops reading its
	// response otherwise holds whatever the handler held for the life of the
	// socket - a probe slot, in the case of the endpoints that take one (#310).
	// The write timeout is generous because a WSDL bundle can be 20 MiB.
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stopPoller := func() {
		cancelPoller()
		nodePoller.Stop()
	}
	if err := serve(srv, signals, stopPoller, shutdownGrace); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}

// shutdownGrace is how long the requests under way have to finish once the
// process is asked to stop: within the 30 s Kubernetes gives a pod by default.
const shutdownGrace = 25 * time.Second

// serve runs srv until a signal comes, then stops what stop stops and lets
// the requests under way finish, for grace at most. It returns once they
// have: ListenAndServe returns as soon as the listener is closed, and main
// returning then ended the requests the shutdown was there to wait for. The
// error is the server's, when it could not start.
func serve(srv *http.Server, signals <-chan os.Signal, stop func(), grace time.Duration) error {
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-signals
		log.Println("Shutting down gracefully...")
		stop()
		ctx, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("Requests still under way after %s were cut short: %v", grace, err)
		}
	}()

	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	<-stopped
	return nil
}

func setupRouter(authService *services.AuthService, instanceService *services.InstanceService, authHandler *handlers.AuthHandler, instanceHandler *handlers.InstanceHandler, nodeHandler *handlers.NodeHandler, teamHandler *handlers.TeamHandler, overviewHandler *handlers.OverviewHandler, proxyHandler *handlers.ProxyHandler, upstreamHandler *handlers.UpstreamHandler, routeTestHandler *handlers.RouteTestHandler, labelHandler *handlers.LabelHandler, wsdlHandler *handlers.WsdlHandler, settingsHandler *handlers.SettingsHandler, maintenanceHandler *handlers.MaintenanceHandler, idpHandler *handlers.IdPHandler, uiDir string) *gin.Engine {
	router := gin.Default()

	// CORS
	router.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With, X-Instance-ID")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	})

	// Role management (pre-init)
	roleHandler := handlers.NewRoleHandler()

	// Health check
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "premium_dashboard_ready"})
	})

	// Built frontend, only when the deployment ships one (the docker image
	// sets UI_DIR=/app/ui). Registered as NoRoute so every API route wins.
	if uiDir != "" {
		// Fail at startup, not on the first request: a wrong UI_DIR would
		// otherwise pass the healthcheck and answer every /ui page with a
		// bare 404.
		index := filepath.Join(uiDir, "index.html")
		if _, err := os.Stat(index); err != nil {
			log.Fatalf("UI_DIR=%q is not a built frontend: %v", uiDir, err)
		}
		log.Printf("Serving UI from %s under %s", uiDir, "/ui")
		router.NoRoute(handlers.NewSPAHandler(uiDir))
	}

	// API v1 routes
	v1 := router.Group("/api/v1")
	{
		// Public routes
		v1.POST("/login", authHandler.Login)
		v1.POST("/refresh", authHandler.Refresh)

		// Protected routes
		protected := v1.Group("/")
		protected.Use(middleware.AuthMiddleware(authService))
		protected.Use(middleware.ForcePasswordChange(func(ctx context.Context, userID string) (bool, error) {
			user, err := authService.GetUser(ctx, userID)
			if err != nil {
				return false, err
			}
			return user.MustChangePassword, nil
		}))
		{
			protected.POST("/logout", authHandler.Logout)
			protected.GET("/user", authHandler.GetCurrentUser)
			protected.POST("/user/password", authHandler.ChangePassword)

			// Dashboard Overview
			protected.GET("/overview", overviewHandler.GetOverview)

			// The three probes below have the dashboard open connections
			// from its own network on the caller's behalf, so each is for
			// the callers who configure that resource on the instance
			// (#307). RBACMiddleware resolves their assignment;
			// RequireResourcePermission refuses everyone else, and any
			// request naming no instance or an inactive one.
			rbac := middleware.RBACMiddleware(authService)
			mayWriteUpstreams := middleware.RequireResourcePermission(instanceService, "upstreams", "write")
			mayWriteRoutes := middleware.RequireResourcePermission(instanceService, "routes", "write")

			// How many of the endpoints that have the dashboard open
			// connections from its own address run at once (#310), as they
			// share who may ask (#307). The connection test and the route test
			// share a bucket; the WSDL fetch, which can legitimately hold one
			// for minutes, has its own so that it cannot refuse the others.
			limitProbes := middleware.LimitProbes(middleware.MaxConcurrentProbes, middleware.ProbeRetryAfter)
			limitWsdl := middleware.LimitProbes(middleware.MaxConcurrentWsdlFetches, middleware.WsdlRetryAfter)

			// Upstream connectivity test
			protected.POST("/test-upstream", rbac, mayWriteUpstreams, limitProbes, upstreamHandler.TestConnection)

			// Route testing via gateway
			protected.POST("/test-route", rbac, mayWriteRoutes, limitProbes, routeTestHandler.TestRoute)

			// Cluster and node states of one instance, for every role on it (spec
			// v3.1 §5.2): no address, no last_error. The handler holds the path's
			// instance to the one rbac checked.
			protected.GET("/instances/:id/cluster", rbac, nodeHandler.GetCluster)

			// WSDL fetch (server-side, SSRF-guarded) for the WSDL importer
			protected.GET("/wsdl/fetch", rbac, mayWriteRoutes, limitWsdl, wsdlHandler.Fetch)

			// Password policy (readable by any authenticated user)
			protected.GET("/settings/password-policy", settingsHandler.GetPasswordPolicy)

			// How the instances are grouped (readable by any authenticated user)
			protected.GET("/settings/instance-grouping", settingsHandler.GetInstanceGrouping)

			// Connections linked to an instance: its admins and developers.
			protected.GET("/instances/:id/idps", rbac, idpHandler.ListLinkedIdPs)
			protected.POST("/idps/:id/clients", rbac, idpHandler.CreateClient)
			protected.GET("/instances/:id/oidc-clients", rbac, idpHandler.ListClients)
			protected.POST("/instances/:id/oidc-clients/:uuid/use", rbac, idpHandler.UseClient)
			protected.DELETE("/instances/:id/oidc-clients/:uuid", rbac, idpHandler.DeleteClient)

			// Label taxonomy
			protected.GET("/labels", labelHandler.ListLabels)
			protected.POST("/labels", labelHandler.CreateLabel)
			protected.PUT("/labels/:key", labelHandler.UpdateLabel)
			protected.DELETE("/labels/:key", labelHandler.DeleteLabel)

			// Admin routes (super_admin only)
			admin := protected.Group("")
			{
				// User management
				admin.POST("/users", authHandler.CreateUser)
				admin.GET("/users", authHandler.ListUsers)
				admin.PUT("/users/:id", authHandler.UpdateUser)
				admin.PUT("/users/:id/password", authHandler.ResetPassword)
				admin.DELETE("/users/:id", authHandler.DeleteUser)

				// User-Instance role management
				admin.POST("/user-access/:user_id/instances/:instance_id/role", instanceHandler.SetUserInstanceRole)
				admin.DELETE("/user-access/:user_id/instances/:instance_id/role", instanceHandler.DeleteUserInstanceRole)
				admin.GET("/user-access/:user_id/instances", instanceHandler.GetUserInstances)

				// Instance management
				admin.POST("/instances", instanceHandler.CreateInstance)
				admin.GET("/instances", instanceHandler.ListInstances)
				admin.GET("/instances/health", instanceHandler.ListInstancesHealth)
				admin.GET("/instances/:id", instanceHandler.GetInstance)
				admin.PUT("/instances/:id", instanceHandler.UpdateInstance)
				admin.GET("/instances/:id/dependencies", instanceHandler.GetInstanceDependencies)
				admin.DELETE("/instances/:id", instanceHandler.DeleteInstance)
				admin.GET("/instances/:id/test", instanceHandler.TestConnection)

				// Node management
				admin.GET("/instances/:id/nodes", nodeHandler.ListNodes)
				admin.POST("/instances/:id/nodes", nodeHandler.CreateNode)
				admin.GET("/instances/:id/nodes/:nodeId", nodeHandler.GetNode)
				admin.PUT("/instances/:id/nodes/:nodeId", nodeHandler.UpdateNode)
				admin.DELETE("/instances/:id/nodes/:nodeId", nodeHandler.DeleteNode)
				admin.POST("/instances/:id/nodes/:nodeId/test", nodeHandler.TestNodeConnection)
				admin.POST("/nodes/resolve", nodeHandler.ResolveNodes)

				// Identity provider connections (each handler checks super_admin)
				admin.GET("/idps", idpHandler.ListIdPs)
				admin.POST("/idps", idpHandler.CreateIdP)
				admin.GET("/idps/:id", idpHandler.GetIdP)
				admin.PUT("/idps/:id", idpHandler.UpdateIdP)
				admin.DELETE("/idps/:id", idpHandler.DeleteIdP)
				admin.POST("/idps/:id/test", idpHandler.TestIdP)

				// Team management
				admin.POST("/teams", teamHandler.CreateTeam)
				admin.GET("/teams", teamHandler.ListTeams)
				admin.GET("/teams/:id", teamHandler.GetTeam)
				admin.PUT("/teams/:id", teamHandler.UpdateTeam)
				admin.DELETE("/teams/:id", teamHandler.DeleteTeam)
				admin.GET("/teams/:id/members", teamHandler.GetTeamMembers)

				// Role management
				admin.GET("/roles", roleHandler.ListRoles)

				// Password policy (super_admin only write)
				admin.PUT("/settings/password-policy", settingsHandler.UpdatePasswordPolicy)

				// Departments and regions (super_admin only write)
				admin.PUT("/settings/instance-grouping", settingsHandler.UpdateInstanceGrouping)

				// Data nothing refers to any more: a dry run, and a purge of
				// exactly the keys it is sent
				admin.GET("/maintenance/orphans", maintenanceHandler.ListOrphans)
				admin.POST("/maintenance/orphans/purge", maintenanceHandler.PurgeOrphans)
			}

			// APISIX Proxy routes - forward requests to the selected instance
			proxy := protected.Group("/apisix")
			proxy.Use(middleware.RBACMiddleware(authService))
			{
				proxy.GET("/admin/*path", proxyHandler.ProxyRequest)
				proxy.POST("/admin/*path", proxyHandler.ProxyRequest)
				proxy.PUT("/admin/*path", proxyHandler.ProxyRequest)
				proxy.DELETE("/admin/*path", proxyHandler.ProxyRequest)

				// Convenience routes for common resources
				proxy.GET("/routes", proxyHandler.ListRoutes)
				proxy.GET("/services", proxyHandler.ListServices)
				proxy.GET("/upstreams", proxyHandler.ListUpstreams)

				// Ownership reassignment (admin only)
				proxy.PUT("/ownership/:resource_type/:resource_id", proxyHandler.ReassignOwnership)
			}
		}
	}

	return router
}

func createDefaultData(etcdClient *services.EtcdClient, authService *services.AuthService, teamService *services.TeamService, defaultPassword string) error {
	ctx := context.Background()

	// Check if data already exists
	users, _ := authService.ListUsers(ctx)
	if len(users) > 0 {
		return nil
	}

	// 1. Create default "Platform Team"
	platformTeam := &models.Team{
		ID:          uuid.New().String(),
		Name:        "Platform Team",
		Description: "Global administrators and platform engineers",
	}
	if err := teamService.CreateTeam(ctx, platformTeam); err != nil {
		return err
	}
	log.Printf("Default team created: %s", platformTeam.Name)

	// 2. Hash password
	hash, err := authService.HashPassword(defaultPassword)
	if err != nil {
		return err
	}

	// 3. Create default admin
	admin := &models.User{
		ID:           uuid.New().String(),
		Username:     "admin",
		PasswordHash: hash,
		Email:        "admin@localhost",
		Role:         models.RoleSuperAdmin,
	}

	if err := authService.CreateUser(ctx, admin); err != nil {
		return err
	}

	log.Println("Default admin user created")
	return nil
}

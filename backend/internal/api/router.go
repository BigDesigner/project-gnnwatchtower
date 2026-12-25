package api

import (
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/version"
)

// MaxBodySizeMiddleware limits request body size to mitigate DoS/OOM attacks
func MaxBodySizeMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		}
		c.Next()
	}
}

// CORSMiddleware restricts cross-origin access to same-origin requests and local loopback development.
// Untrusted third-party origins are blocked from reading API responses (defense against intranet probing).
func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if isAllowedOrigin(origin, c.Request.Host) {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-Agent-Token, X-Enrollment-Key")
				c.Header("Access-Control-Max-Age", "43200")
			} else if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

func isAllowedOrigin(originHeader, reqHost string) bool {
	if originHeader == "" {
		return false
	}
	u, err := url.Parse(originHeader)
	if err != nil || u.Host == "" {
		return false
	}
	hostname := u.Hostname()
	// Allow loopback on any port for local dev and CLI tooling
	if hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1" {
		return true
	}
	// Allow same host (with or without port)
	if strings.EqualFold(u.Host, reqHost) {
		return true
	}
	reqHostname := reqHost
	if h, _, err := net.SplitHostPort(reqHost); err == nil {
		reqHostname = h
	}
	return strings.EqualFold(hostname, reqHostname)
}

// SecurityHeadersMiddleware attaches baseline HTTP security headers to all responses.
func SecurityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		if c.Request.TLS != nil {
			c.Header("Strict-Transport-Security", "max-age=31536000")
		}
		c.Next()
	}
}

func isSafeRedirectHost(host string) bool {
	if host == "" || len(host) > 255 {
		return false
	}
	for _, r := range host {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == ':' || r == '-' || r == '[' || r == ']') {
			return false
		}
	}
	return true
}

// SetupRouter configures all REST routes, middleware, and web UI handlers
func SetupRouter(webFS fs.FS) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(SecurityHeadersMiddleware())
	r.Use(func(c *gin.Context) {
		if c.Request.TLS != nil {
			c.Next()
			return
		}
		if c.Request.Method == "GET" && c.Request.URL.Path == "/api/agent/signer-key" {
			c.Next()
			return
		}
		if c.Request.Method == "GET" && !strings.HasPrefix(c.Request.URL.Path, "/api/") {
			if !isSafeRedirectHost(c.Request.Host) {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Geçersiz Host başlığı"})
				return
			}
			c.Redirect(308, "https://"+c.Request.Host+c.Request.URL.RequestURI())
			c.Abort()
			return
		}
		c.AbortWithStatusJSON(426, gin.H{"error": "HTTPS gerekli; adresin https:// karşılığını kullanın"})
	})
	// Fix R04: Do not trust arbitrary X-Forwarded-For headers from untrusted direct connections
	_ = r.SetTrustedProxies(nil)

	// Context-aware origin validation
	r.Use(CORSMiddleware())

	api := r.Group("/api")
	// Global 2MB payload ceiling for general API routes. Nested limits only shrink, so the
	// larger administrator-only backup ceiling is chosen here instead of on the route.
	general, backupImport := MaxBodySizeMiddleware(2*1024*1024), MaxBodySizeMiddleware(50*1024*1024)
	api.Use(func(c *gin.Context) {
		if c.FullPath() == "/api/backup/import" {
			backupImport(c)
			return
		}
		general(c)
	})
	{
		// Public Health, Auth & Agent Endpoints
		api.GET("/health", func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			var setupRequired *bool
			if database.DB != nil {
				var pending bool
				if err := database.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE username='admin' AND must_change_password=1)").Scan(&pending); err == nil {
					setupRequired = &pending
				}
			}
			c.JSON(http.StatusOK, gin.H{
				"setup_required": setupRequired,
				"status":         "healthy",
				"service":        "gnnwatchtower",
				"version":        version.Get(),
				"port":           3800,
			})
		})
		api.POST("/auth/login", MaxBodySizeMiddleware(64*1024), Login)
		api.POST("/agent/enroll", ingestionGate(8, 20, 40, 5, 20), MaxBodySizeMiddleware(256*1024), AgentEnroll)
		api.POST("/agent/report", ingestionGate(32, 200, 400, 50, 100), MaxBodySizeMiddleware(1024*1024), AgentHeartbeat)
		api.GET("/agent/download/:platform", DownloadAgentBinary)
		api.GET("/agent/signer-key", GetAgentSignerKey)

		// Every signed-in account may read monitoring state and manage its own session.
		protected := api.Group("")
		protected.Use(AuthMiddleware(), AuditMiddleware())
		{
			protected.GET("/auth/me", GetCurrentUser)
			protected.POST("/auth/logout", Logout)
			protected.POST("/auth/change-password", ChangePassword)
			protected.GET("/dashboard/stats", GetDashboardStats)
			protected.GET("/devices", GetDevices)
			protected.GET("/devices/:id/telemetry", GetDeviceTelemetry)
			protected.GET("/system/gateway-health", GetGatewayHealth)
			protected.GET("/incidents", GetIncidents)
		}

		// Changes, secrets, installers and backups require the administrator role.
		admin := protected.Group("")
		admin.Use(RequireAdmin())
		{
			// Fix R01: Protect installation scripts containing fleet enrollment keys
			admin.GET("/agent/install/linux", GenerateLinuxAgentScript)
			admin.GET("/agent/install/windows", GenerateWindowsAgentScript)

			// Agent Remote Upgrade Orchestration
			admin.POST("/agent/:id/upgrade", TriggerAgentUpgrade)
			admin.POST("/agent/upgrade-all", TriggerAllAgentsUpgrade)
			admin.GET("/agent/versions", GetAgentVersions)

			admin.POST("/devices", CreateDevice)
			admin.PUT("/devices/:id", UpdateDevice)
			admin.DELETE("/devices/:id", DeleteDevice)
			admin.POST("/devices/:id/services", AddServiceToDevice)
			admin.DELETE("/devices/:id/services/:serviceId", DeleteService)
			admin.PUT("/incidents/:id/classify", ClassifyIncident)

			admin.GET("/backup/export", ExportBackup)
			admin.POST("/backup/import", ImportBackup)

			admin.GET("/settings", GetSettings)
			admin.PUT("/settings", UpdateSettings)
			admin.POST("/settings/test-alert", TestAlert)

			admin.GET("/users", ListUsers)
			admin.POST("/users", CreateUser)
			admin.POST("/users/:id/reset-password", ResetUserPassword)
			admin.DELETE("/users/:id", DeleteUser)
			admin.GET("/activity", GetActivity)
		}
	}

	// Serve Frontend (Embedded Web UI or SPA fallback)
	if webFS != nil {
		fileServer := http.FileServer(http.FS(webFS))
		setStaticCacheHeaders := func(c *gin.Context, cleanPath string) {
			if cleanPath == "" || cleanPath == "index.html" {
				c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
				c.Header("Pragma", "no-cache")
				c.Header("Expires", "0")
			} else if strings.HasPrefix(cleanPath, "assets/") {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				c.Header("Cache-Control", "no-cache")
			}
		}
		r.NoRoute(func(c *gin.Context) {
			path := c.Request.URL.Path
			if strings.HasPrefix(path, "/api") {
				c.JSON(http.StatusNotFound, gin.H{"error": "API yolu bulunamadı"})
				return
			}

			// Check if file exists in webFS
			cleanPath := strings.TrimPrefix(path, "/")
			if cleanPath == "" {
				cleanPath = "index.html"
			}

			f, err := webFS.Open(cleanPath)
			if err == nil {
				_ = f.Close()
				setStaticCacheHeaders(c, cleanPath)
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}

			// SPA fallback: serve index.html
			indexFile, err := webFS.Open("index.html")
			if err == nil {
				_ = indexFile.Close()
				setStaticCacheHeaders(c, "index.html")
				c.Request.URL.Path = "/"
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}

			c.String(http.StatusOK, "GNNwatchtower Core is running on port 3800. Web UI assets not embedded yet.")
		})
	}

	return r
}

package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"

	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/ai"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/config"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"

	// Sub-packages dashboard
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/armada_perangkat_dan_printer"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/autentikasi_dan_otp"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/obrolan_operator_dan_klien"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/manajemen_insiden"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/metrics"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/topology"
	wsPkg "go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
)

// runPortal adalah fungsi inisialisasi utama portal.
// Dipanggil dari main.go yang merupakan entry point bersih.
// Mengembalikan error agar main() dapat menangani fatal error.
func Run() error {
	cfg, err := config.GetConfig()
	if err != nil {
		fmt.Printf("[ERROR] Failed to load config: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[BOOT 1] Config loaded successfully")

	dbConn, err := database.InitDatabase()
	if err != nil {
		fmt.Printf("[ERROR] Database initialization failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[BOOT 2] Database initialized successfully")
	api.EnsureFeedbackSchema(dbConn)
	incident.EnsureEvidenceSchema(dbConn)

	// Clean up stale or mock FLAT_LINE rows from incidents table so database has zero lingering hallucinations
	dbConn.Exec(`UPDATE incidents SET status = 'RESOLVED' WHERE flag = 'FLAT_LINE' OR (status IS NULL AND flag LIKE '%FLAT_LINE%')`)
	dbConn.Exec(`DELETE FROM incidents WHERE flag = 'FLAT_LINE'`)

	// Seed operational baseline data across all 26 modules if empty
	if seedErr := core.SeedProductionBaselineData(dbConn); seedErr != nil {
		fmt.Printf("[WARN] Baseline data seeding encountered non-fatal error: %v\n", seedErr)
	}

	// Seed default SOPs if empty
	var sopCount int64
	dbConn.Model(&database.GovernanceSOP{}).Count(&sopCount)
	fmt.Println("[BOOT 3] Governance SOP count checked:", sopCount)
	if sopCount == 0 {
		defaultSOPs := []database.GovernanceSOP{
			{
				Name:        "SOP Restart Spooler",
				Title:       "SOP Restart Spooler",
				Description: "Standard procedure to restart print spooler service on failure.",
				Desc:        "Standard procedure to restart print spooler service on failure.",
				Symptoms:    "spooler stopped",
				Trigger:     "spooler stopped",
				Remediation: "RESTART_SPOOLER",
				Status:      "ACTIVE",
				Confidence:  0.95,
				Meta:        "ACTIVE · Remediation: RESTART_SPOOLER",
			},
			{
				Name:        "SOP Clear Print Spooler",
				Title:       "SOP Clear Print Spooler",
				Description: "Delete corrupted spooler files and restart the service.",
				Desc:        "Delete corrupted spooler files and restart the service.",
				Symptoms:    "print queue stuck / spooler error",
				Trigger:     "print queue stuck / spooler error",
				Remediation: "CLEAR_SPOOLER",
				Status:      "ACTIVE",
				Confidence:  0.88,
				Meta:        "ACTIVE · Remediation: CLEAR_SPOOLER",
			},
		}
		for _, sop := range defaultSOPs {
			dbConn.Create(&sop)
		}
		fmt.Println("[INFO] Seeded default governance SOPs.")
	}

	// Initialize Redis client for Dashboard Chat Pub/Sub
	redisHost := os.Getenv("REDIS_HOST")
	if redisHost == "" {
		redisHost = "redis"
	}
	redisPort := os.Getenv("REDIS_PORT")
	if redisPort == "" {
		redisPort = "6379"
	}
	dashboardRedisClient = redis.NewClient(&redis.Options{
		Addr:     redisHost + ":" + redisPort,
		Password: cfg.RedisPass,
	})
	if pingErr := dashboardRedisClient.Ping(dashboardCtx).Err(); pingErr != nil {
		fmt.Printf("[WARN] Dashboard server cannot reach Redis: %v. Fallback in-memory active.\n", pingErr)
	} else {
		fmt.Println("[BOOT 4] Redis connected for Dashboard Chat Pub/Sub")
	}

	// Initialize NATS connection for real-time telemetry streaming
	token := os.Getenv("NATS_TOKEN")
	if token == "" {
		token = os.Getenv("OSI_SECURITY_KEY")
	}
	if token == "" {
		token = cfg.NatsToken
	}

	natsHost := os.Getenv("NATS_HOST")
	if natsHost == "" {
		natsHost = "nats"
	}
	natsPort := os.Getenv("NATS_PORT")
	if natsPort == "" {
		natsPort = "4222"
	}
	endpoints := []string{
		fmt.Sprintf("nats://%s@%s:%s", token, natsHost, natsPort),
		fmt.Sprintf("nats://%s@127.0.0.1:%s", token, natsPort),
		fmt.Sprintf("nats://%s@localhost:%s", token, natsPort),
		fmt.Sprintf("nats://%s:%s", natsHost, natsPort),
		"nats://127.0.0.1:4222",
		"nats://localhost:4222",
	}

	for _, ep := range endpoints {
		if conn, err := nats.Connect(ep, nats.Timeout(2*time.Second), nats.MaxReconnects(-1), nats.ReconnectWait(2*time.Second)); err == nil {
			dashboardNatsConn = conn
			fmt.Printf("[BOOT 5] NATS connected successfully to %s\n", ep)
			break
		}
	}

	// Start Background Workers & Subscribers
	StartDashboardChatRedisSubscriber()
	StartTelemetryRedisSubscriber()
	startSystemAuditor(context.Background(), dbConn)
	startEndToEndHealthCheck(context.Background(), dbConn)
	startRLOFDecayWorker(context.Background(), dbConn)
	startAgentHeartbeatWorker(context.Background(), dbConn)

	// Resolve frontend directories (canonical 01_tampilan_web/ or legacy fallback)
	baseDir, err := os.Getwd()
	if err != nil {
		baseDir = "."
	}
	wl := resolveWebLayout(baseDir)
	templatesDir := wl.templatesDir
	otaBinariesDir := wl.otaDir
	audioDir := wl.audioDir
	settingsFile := wl.settingsFile

	// Gin Engine configuration
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	// Logging & Security Middleware
	r.Use(security.SecurityHeadersMiddleware())
	r.Use(security.WAFMiddleware())
	r.Use(security.NewIPRateLimiter().Limit())
	r.Use(middleware.CORSMiddleware())
	r.Use(middleware.AuthMiddleware(dbConn, dashboardRedisClient))
	r.Use(middleware.CSRFMiddleware())

	// Force no-cache headers for all static HTML/JS/CSS assets to prevent browser disk caching
	r.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		c.Next()
	})

	// Static & Template Assets (disable directory listing on mutable/distribution directories [T-03])
	if wl.isAtomic {
		r.StaticFS("/web", gin.Dir(wl.webDir, false))
		r.GET("/static/*filepath", wl.serveStaticAsset)
		r.HEAD("/static/*filepath", wl.serveStaticAsset)
	} else {
		r.Static("/static", wl.staticDir)
	}
	r.StaticFS("/ota_binaries", gin.Dir(otaBinariesDir, false))
	r.StaticFS("/audio", gin.Dir(audioDir, false))

	uploadDir := filepath.Join(baseDir, "uploads")
	downloadsDir := filepath.Join(filepath.Dir(baseDir), "02_program_siap_jalan_apps", "paket_siap_sebar_dist")
	if runtime.GOOS != "windows" {
		uploadDir = "/app/uploads"
		downloadsDir = "/app/workspace/02_program_siap_jalan_apps/paket_siap_sebar_dist"
	}
	r.StaticFS("/uploads", gin.Dir(uploadDir, false))
	r.StaticFS("/downloads", gin.Dir(downloadsDir, false) /* [T-03] no directory listing */)

	serveIndex := func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		c.File(filepath.Join(templatesDir, "index.html"))
	}

	r.GET("/", serveIndex)
	r.HEAD("/", serveIndex)
	r.GET("/portal", func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.File(filepath.Join(templatesDir, "portal.html"))
	})

	// Server-side authorization check for role-based landing pages
	r.GET("/dashboard/executive", func(c *gin.Context) {
		roleVal, _ := c.Get("role")
		role, _ := roleVal.(string)
		if role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Akses ke dashboard eksekutif ditolak"})
			c.Abort()
			return
		}
		serveIndex(c)
	})
	r.GET("/dashboard/admin", func(c *gin.Context) {
		roleVal, _ := c.Get("role")
		role, _ := roleVal.(string)
		if role != "admin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Akses ke dashboard admin ditolak"})
			c.Abort()
			return
		}
		serveIndex(c)
	})
	r.GET("/dashboard/monitoring", func(c *gin.Context) {
		roleVal, _ := c.Get("role")
		role, _ := roleVal.(string)
		if role != "noc_engineering" && role != "admin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Akses ke dashboard monitoring ditolak"})
			c.Abort()
			return
		}
		serveIndex(c)
	})
	r.GET("/dashboard/operator", func(c *gin.Context) {
		roleVal, _ := c.Get("role")
		role, _ := roleVal.(string)
		if role != "operator" && role != "admin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Akses ke dashboard operator ditolak"})
			c.Abort()
			return
		}
		serveIndex(c)
	})
	r.GET("/dashboard/viewer", func(c *gin.Context) {
		roleVal, _ := c.Get("role")
		role, _ := roleVal.(string)
		if role != "viewer" && role != "operator" && role != "noc_engineering" && role != "admin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Akses ke dashboard viewer ditolak"})
			c.Abort()
			return
		}
		serveIndex(c)
	})

	// Instantiate handlers from modular sub-packages
	apiHandler := api.NewHandler(dbConn, dashboardRedisClient, dashboardNatsConn, baseDir, settingsFile)
	// ⚡ Inject JARVIS Proactive Alert Voice callback — bridges main package func into api sub-package
	apiHandler.ProactiveAlertFn = TriggerJarvisProactiveAnnounce
	authHandler := auth.NewHandler(dbConn, dashboardRedisClient)
	incidentHandler := incident.NewHandler(dbConn, dashboardRedisClient, dashboardNatsConn, baseDir)
	topologyHandler := topology.NewHandler(dbConn)
	metricsHandler := metrics.NewHandler(dbConn, dashboardRedisClient)
	websocketHandler := wsPkg.NewHandler(dbConn)

	// Register sub-package routes
	apiHandler.RegisterRoutes(r)
	authHandler.RegisterRoutes(r)
	incidentHandler.RegisterRoutes(r)
	topologyHandler.RegisterRoutes(r)
	metricsHandler.RegisterRoutes(r)
	websocketHandler.RegisterRoutes(r)

	// Legacy WS Chat
	r.GET("/ws/chat", func(c *gin.Context) {
		handleDashboardWebSocket(c, dbConn)
	})

	// Unified Enterprise & Legacy Chat Engine + AI Assist
	supervisor := ai.NewAISupervisor(dbConn)
	chatHandler := chat.NewHandler(dbConn, dashboardRedisClient, dashboardNatsConn, supervisor, func(evType, clientID, sender string, data interface{}) {
		publishDashboardChatEvent(DashboardChatEvent{
			Type:     evType,
			ClientID: clientID,
			Sender:   sender,
			Data:     data,
		})
	})
	chatHandler.RegisterRoutes(r)

	// Module 11: Enterprise Asset Graph APIs
	RegisterAssetRoutes(r, dbConn)

	// Sprint B: Predictive Intelligence APIs
	RegisterPredictiveRoutes(r, dbConn)

	// Multi-Agent Consensus (Sprint N)
	RegisterMultiAgentRoutes(r, dbConn)

	// Cognitive Memory & Knowledge Graph (Sprint M)
	RegisterCognitiveMemoryRoutes(r, dbConn)

	// Sprint O: AI Governance Dashboard APIs (READ-ONLY)
	registerSprintORoutes(r, dbConn)

	// FIX-1B: JARVIS Voice API Proxy Routes (bridges browser → Python JarvisVoiceAPIServer)
	RegisterJarvisAPIRoutes(r)

	// Start server
	port := "9999"
	if envPort := os.Getenv("PORT"); envPort != "" {
		port = envPort
	}
	fmt.Printf("[DASHBOARD] Starting NOC HTTP Server on 0.0.0.0:%s...\n", port)
	if err = r.Run("0.0.0.0:" + port); err != nil {
		return fmt.Errorf("[ERROR] Server failed: %w", err)
	}
	return nil
}

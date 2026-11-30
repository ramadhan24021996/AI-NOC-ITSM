package ingestion

import (
	"encoding/json"
	"fmt"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/config"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/hardening"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"net"
	"os"
	"time"
)

// StartIngestionServer sets up worker pools, starts monitors and TCP listeners
func StartIngestionServer() {
	var err error
	appConfig, err = config.GetConfig()
	if err != nil {
		fmt.Printf(" [INGESTOR FATAL] Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	// 1. Initialize security key
	sm, err := security.GetSecurityManager()
	// [K-01/K-03] Fail-closed: never fall back to a hardcoded literal key (P8).
	if err != nil || sm == nil || len(sm.GetKey()) == 0 {
		fmt.Printf(" [INGESTOR FATAL] Security key unavailable (%v); refusing to start.\n", err)
		os.Exit(1)
	}
	securityKey = sm.GetKey()

	// 2. Initialize Redis
	redisClient = redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%d", appConfig.RedisHost, appConfig.RedisPort),
		Password: appConfig.RedisPass,
	})
	if err := redisClient.Ping(ctx).Err(); err == nil {
		fmt.Println(" [INGESTOR] Connected to local Redis broker on 127.0.0.1:6379")
		_ = redisClient.ConfigSet(ctx, "stop-writes-on-bgsave-error", "no").Err()
	} else {
		fmt.Printf(" [INGESTOR WARNING] Redis client unavailable: %v\n", err)
		redisClient = nil
	}

	normalizer = NewNormalizationEngine(redisClient)

	// 3. Initialize NATS with Token Authentication
	natsURL := fmt.Sprintf("nats://%s:%d", appConfig.NatsHost, appConfig.NatsPort)
	if appConfig.NatsToken != "" {
		natsURL = fmt.Sprintf("nats://%s@%s:%d", appConfig.NatsToken, appConfig.NatsHost, appConfig.NatsPort)
	}
	natsConn, err = nats.Connect(natsURL)
	if err == nil {
		fmt.Printf(" [INGESTOR] Connected to NATS broker on %s:%d\n", appConfig.NatsHost, appConfig.NatsPort)
		// Upgrade connection to JetStream for guaranteed persistence and backpressure (Phase 2 hardening)
		js, jsErr := natsConn.JetStream()
		if jsErr != nil {
			fmt.Printf(" [INGESTOR FATAL] JetStream initialization failed: %v\n", jsErr)
			os.Exit(1)
		}
		natsJS = js
		// Ensure Enterprise JetStream Named Streams are provisioned (No. 4 Stream Isolation)
		initJetStreamStreams(natsJS)

		// Subscribe to dynamic AI agent status heartbeats to persist to agent_heartbeats
		natsConn.Subscribe("agent.status.site.>", func(m *nats.Msg) {
			if database.DB == nil {
				return
			}
			type HBPayload struct {
				Agent      string  `json:"agent"`
				Status     string  `json:"status"`
				Uptime     int64   `json:"uptime"`
				QueueDepth int64   `json:"queue_depth"`
				CPU        float64 `json:"cpu"`
			}
			var hb HBPayload
			if err := json.Unmarshal(m.Data, &hb); err == nil && hb.Agent != "" {
				database.DB.Exec(`
					INSERT INTO agent_heartbeats (agent, status, uptime, queue_depth, cpu, last_seen)
					VALUES (?, ?, ?, ?, ?, NOW())
					ON CONFLICT (agent) DO UPDATE SET
						status = EXCLUDED.status,
						uptime = EXCLUDED.uptime,
						queue_depth = EXCLUDED.queue_depth,
						cpu = EXCLUDED.cpu,
						last_seen = NOW()
				`, hb.Agent, hb.Status, hb.Uptime, hb.QueueDepth, hb.CPU)
			}
		})
	} else {
		fmt.Printf(" [INGESTOR WARNING] NATS broker unavailable: %v\n", err)
		natsConn = nil
		natsJS = nil
	}

	// 4. Initialize Database connection
	_, err = database.InitDatabase()
	if err != nil {
		fmt.Printf(" [INGESTOR FATAL] Database connection failed: %v\n", err)
		os.Exit(1)
	}

	// Initialize chat Redis subscriber
	StartChatRedisSubscriber()

	// Start Syslog Aggregator for Nginx/Network diagnostic ingestion
	StartSyslogAggregator()

	// Start resource monitoring & pprof (Fase 12 Hardening)
	sqlDB, _ := database.DB.DB()
	hardening.StartPprofServer()
	hardening.MonitorResources(sqlDB, redisClient, nil, func(cat, msg string) {
		fmt.Printf("[%s] %s\n", cat, msg)
	}, 30*time.Second)

	// Start async verification worker pool
	startVerifyWorkerPool()

	// 5. Start parallel processor workers with panic safety
	for i := 1; i <= 4; i++ {
		id := i
		hardening.GoSafe(func() { metricProcessorWorker(id) }, func(cat, msg string) {
			fmt.Printf("[%s] Worker panic: %s\n", cat, msg)
		})
	}
	for i := 1; i <= 2; i++ {
		id := i
		hardening.GoSafe(func() { logProcessorWorker(id) }, func(cat, msg string) {
			fmt.Printf("[%s] Worker panic: %s\n", cat, msg)
		})
		hardening.GoSafe(func() { eventProcessorWorker(id) }, func(cat, msg string) {
			fmt.Printf("[%s] Worker panic: %s\n", cat, msg)
		})
	}

	// Start queue monitoring loop
	startQueueMonitorLoop()

	// Start Dead Man Switch
	startDeadManSwitch()

	// Phase 2: Flat-line Detector (frozen metric probe detection)
	startFlatLineDetector()

	// Phase 2: Stale Telemetry Detector (silent device detection)
	startStaleTelemetryDetector()

	// Phase 3: Adaptive RoC Anomaly Model (spike/drop detection)
	startAdaptiveRoCDetector()

	// Phase 3: State Hash Drift Detector (gradual drift detection)
	startStateHashDriftDetector()

	// Fix P0.2: Load persisted anomaly baselines from Redis (eliminates warm-up blind window)
	loadAnomalyStateFromRedis()

	// Fix P0.2: Start periodic anomaly state persistence to Redis (every 30s)
	startAnomalyStatePersistor()

	// Register Distributed Scheduler NATS subscriptions
	StartSchedulerSubscriptions()

	// Start multiplexed HTTP Server in background
	hardening.GoSafe(func() { serveHTTPDispatcher() }, func(cat, msg string) {
		fmt.Printf("[%s] HTTP dispatcher panic: %s\n", cat, msg)
	})

	// Start TCP listener pipelines with SO_REUSEPORT (8 workers for high load ports)
	for i := 1; i <= 8; i++ {
		workerID := i
		hardening.GoSafe(func() { startListenerPipeline(18800, fmt.Sprintf("OPERATIONAL_WORKER_%d", workerID)) }, func(cat, msg string) {
			fmt.Printf("[%s] TCP listener panic: %s\n", cat, msg)
		})
		hardening.GoSafe(func() { startListenerPipeline(18802, fmt.Sprintf("REMEDIATION_RCA_WORKER_%d", workerID)) }, func(cat, msg string) {
			fmt.Printf("[%s] TCP listener panic: %s\n", cat, msg)
		})
	}
	// Netdata telemetry is lower volume, 2 workers is plenty
	for i := 1; i <= 2; i++ {
		workerID := i
		hardening.GoSafe(func() { startListenerPipeline(19999, fmt.Sprintf("NETDATA_TELEMETRY_WORKER_%d", workerID)) }, func(cat, msg string) {
			fmt.Printf("[%s] TCP listener panic: %s\n", cat, msg)
		})
	}

	fmt.Println(" [INGESTOR INIT] All Ingestion Server pipelines running.")
	select {}
}

func startListenerPipeline(port int, pipelineName string) {
	listener, err := listenSOReuseport("tcp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		fmt.Printf(" [INGESTOR ERROR] Port %d (%s): Failed to listen with SO_REUSEPORT: %v\n", port, pipelineName, err)
		// Fallback to standard net.Listen in case OS doesn't support SO_REUSEPORT
		listener, err = net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
		if err != nil {
			fmt.Printf(" [INGESTOR ERROR] Port %d (%s): Failed fallback listen: %v\n", port, pipelineName, err)
			return
		}
	}
	defer listener.Close()

	fmt.Printf(" [INGESTOR SUCCESS] %s Pipeline listening on Port %d (SO_REUSEPORT)\n", pipelineName, port)

	for {
		conn, err := listener.Accept()
		if err != nil {
			continue
		}
		hardening.GoSafe(func() { handleTCPConnection(conn) }, func(cat, msg string) {
			fmt.Printf("[%s] TCP connection handler panic: %s\n", cat, msg)
		})
	}
}

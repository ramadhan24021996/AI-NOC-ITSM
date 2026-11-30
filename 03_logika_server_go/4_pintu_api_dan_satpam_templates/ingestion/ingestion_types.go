package ingestion

import (
	"fmt"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/config"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/hardening"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// TelemetryItem represents the unmarshaled payload item queued in worker channels
type TelemetryItem struct {
	Type          string                 `json:"type"`
	EventType     string                 `json:"event_type"`
	Status        string                 `json:"status"`
	Description   string                 `json:"description"`
	Layer         interface{}            `json:"layer"`
	SiteID        string                 `json:"site_id"`
	Location      string                 `json:"location"`
	PCName        string                 `json:"pc_name"`
	Agent         string                 `json:"agent"`
	Timestamp     string                 `json:"timestamp"`
	Token         string                 `json:"token"`
	SchemaVersion string                 `json:"schema_version"`
	TraceID       string                 `json:"trace_id,omitempty"`       // OpenTelemetry Trace ID
	SpanID        string                 `json:"span_id,omitempty"`        // OpenTelemetry Span ID
	CorrelationID string                 `json:"correlation_id,omitempty"` // Enterprise Correlation ID
	N8NWebhookID  string                 `json:"n8n_webhook_id,omitempty"` // n8n Webhook Deduplication ID
	Metadata      map[string]interface{} `json:"metadata"`
	Data          map[string]interface{} `json:"data"`
	IPAddress     string                 `json:"ip_address,omitempty"`
	IsNoise       bool                   `json:"is_noise,omitempty"`
	Priority      string                 `json:"priority,omitempty"`
}

// metricSnapshot holds a telemetry value and the time it was last seen changed
type metricSnapshot struct {
	Value     float64
	LastAt    time.Time
	AlertedAt time.Time // last time a flat-line alert was fired
}

// ── Phase 3 structs ──────────────────────────────────────────────────────────

// rocEntry holds a single Rate-of-Change sample for adaptive anomaly modelling
type rocEntry struct {
	RoC float64   // abs(current_value - previous_value)
	At  time.Time // when this sample was recorded
}

// rocWindow is a sliding window of recent RoC samples for one device+metric key
type rocWindow struct {
	Samples   []rocEntry
	PrevValue float64
	AlertedAt time.Time
}

// stateRing is a circular buffer of per-device state hashes used for drift detection
type stateRing struct {
	Hashes    []string  // circular ring of SHA256 hashes (up to maxRingSize)
	BaseHash  string    // oldest / baseline hash
	Head      int       // insertion pointer
	AlertedAt time.Time // last drift alert
}

// Queue channel boundaries
var (
	metricQueue = make(chan TelemetryItem, 20000)
	logQueue    = make(chan TelemetryItem, 10000)
	eventQueue  = make(chan TelemetryItem, 10000)
)

type SiteQueue struct {
	siteID      string
	metricQueue chan TelemetryItem
	logQueue    chan TelemetryItem
	eventQueue  chan TelemetryItem
}

var (
	siteQueues   = make(map[string]*SiteQueue)
	siteQueuesMu sync.RWMutex
)

func getOrCreateSiteQueue(siteID string) *SiteQueue {
	siteID = strings.ToLower(strings.TrimSpace(siteID))
	if siteID == "" {
		siteID = "global"
	}

	siteQueuesMu.RLock()
	sq, exists := siteQueues[siteID]
	siteQueuesMu.RUnlock()
	if exists {
		return sq
	}

	siteQueuesMu.Lock()
	defer siteQueuesMu.Unlock()

	sq, exists = siteQueues[siteID]
	if exists {
		return sq
	}

	sq = &SiteQueue{
		siteID:      siteID,
		metricQueue: make(chan TelemetryItem, 20000),
		logQueue:    make(chan TelemetryItem, 10000),
		eventQueue:  make(chan TelemetryItem, 10000),
	}
	siteQueues[siteID] = sq

	// Spawn site-specific workers (2 metric, 1 log, 1 event worker per site)
	for i := 1; i <= 2; i++ {
		workerID := i
		hardening.GoSafe(func() { shardedMetricWorker(sq, workerID) }, func(cat, msg string) {
			fmt.Printf("[%s] Sharded Metric Worker %d for site %s panic: %s\n", cat, workerID, siteID, msg)
		})
	}
	hardening.GoSafe(func() { shardedLogWorker(sq, 1) }, func(cat, msg string) {
		fmt.Printf("[%s] Sharded Log Worker 1 for site %s panic: %s\n", cat, siteID, msg)
	})
	hardening.GoSafe(func() { shardedEventWorker(sq, 1) }, func(cat, msg string) {
		fmt.Printf("[%s] Sharded Event Worker 1 for site %s panic: %s\n", cat, siteID, msg)
	})

	fmt.Printf(" [INGESTOR INIT] Spawning sharded queue and workers for Site: %s\n", siteID)
	return sq
}

type verifyTask struct {
	conn   net.Conn
	text   string
	ipAddr string
}

var verifyQueue = make(chan verifyTask, 20000)

// Caches & synchronization
var (
	registeredDevicesCache   = make(map[string]bool)
	registeredDevicesCacheMu sync.RWMutex

	deviceStatusCache   = make(map[string]string)
	deviceStatusCacheMu sync.RWMutex

	deviceLastSeen   = make(map[string]time.Time)
	deviceLastSeenMu sync.Mutex

	deviceLocks   = make(map[string]*sync.RWMutex)
	deviceLocksMu sync.Mutex

	// Phase 2 — Flat-line Detector: tracks last (value, timestamp) per device+metric
	deviceMetricHistory   = make(map[string]metricSnapshot) // key: "device::metric_type"
	deviceMetricHistoryMu sync.Mutex

	// Phase 2 — Stale Telemetry Detector: tracks last telemetry packet time per device
	// (separate from deviceLastSeen which tracks ANY packet including non-metric)
	deviceLastTelemetry   = make(map[string]time.Time)
	deviceLastTelemetryMu sync.Mutex

	// Phase 3 — Adaptive RoC (Rate of Change) Anomaly Model
	// key: "device::metric_type" — sliding window of RoC samples for each metric
	rocWindows   = make(map[string]*rocWindow)
	rocWindowsMu sync.Mutex

	// Phase 3 — State Hash Drift Detection
	// key: device name — ring of recent state hashes for drift comparison
	deviceStateRings   = make(map[string]*stateRing)
	deviceStateRingsMu sync.Mutex
)

// Internal metrics counters
var (
	metricsProcessedCount int64
	metricsErrorsCount    int64
	metricsDLQCount       int64
	metricsLatencySum     float64
	metricsMu             sync.Mutex
)

var (
	redisClient *redis.Client
	natsConn    *nats.Conn
	natsJS      nats.JetStreamContext
	securityKey []byte
	normalizer  *NormalizationEngine
	appConfig   *config.Config
)

// HTTP channel listener for multiplexing HTTP requests sharing raw TCP ports
type channelListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newChannelListener() *channelListener {
	return &channelListener{
		conns:  make(chan net.Conn, 1024),
		closed: make(chan struct{}),
	}
}

func (l *channelListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, io.EOF
	}
}

func (l *channelListener) Close() error {
	l.once.Do(func() {
		close(l.closed)
	})
	return nil
}

func (l *channelListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("0.0.0.0"), Port: 18800}
}

type BufferedConn struct {
	net.Conn
	r io.Reader
}

func (b *BufferedConn) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

var httpDispatcher = newChannelListener()

func incrementInternalMetrics(processed, errors, dlq int, latency float64) {
	metricsMu.Lock()
	metricsProcessedCount += int64(processed)
	metricsErrorsCount += int64(errors)
	metricsDLQCount += int64(dlq)
	metricsLatencySum += latency
	metricsMu.Unlock()
}

func getDeviceLock(deviceName string) *sync.RWMutex {
	deviceLocksMu.Lock()
	defer deviceLocksMu.Unlock()
	if lock, exists := deviceLocks[deviceName]; exists {
		return lock
	}
	lock := &sync.RWMutex{}
	deviceLocks[deviceName] = lock
	return lock
}

// initJetStreamStreams ensures dedicated enterprise streams exist with appropriate retention and persistence policies
func initJetStreamStreams(js nats.JetStreamContext) {
	if js == nil {
		return
	}
	streamConfigs := []*nats.StreamConfig{
		{
			Name:        "OSI_INCIDENTS",
			Description: "OSI NOC Incident Lifecycle and Escalation Stream",
			Subjects:    []string{"incident.site.>"},
			Storage:     nats.FileStorage,
			Retention:   nats.LimitsPolicy,
			MaxAge:      7 * 24 * time.Hour,
			Duplicates:  1 * time.Minute,
		},
		{
			Name:        "OSI_REMEDIATION",
			Description: "OSI NOC Remediation Commands and Execution Results",
			Subjects:    []string{"remediation.>"},
			Storage:     nats.FileStorage,
			Retention:   nats.LimitsPolicy,
			MaxAge:      3 * 24 * time.Hour,
		},
		{
			Name:        "OSI_TELEMETRY",
			Description: "OSI NOC Real-time Telemetry Stream",
			Subjects:    []string{"telemetry.>"},
			Storage:     nats.MemoryStorage,
			Retention:   nats.LimitsPolicy,
			MaxAge:      24 * time.Hour,
			Duplicates:  30 * time.Second,
		},
	}

	for _, cfg := range streamConfigs {
		info, err := js.StreamInfo(cfg.Name)
		if err != nil || info == nil {
			_, err = js.AddStream(cfg)
			if err != nil {
				fmt.Printf(" [JETSTREAM WARNING] Could not add stream %s: %v\n", cfg.Name, err)
			} else {
				fmt.Printf(" [JETSTREAM] Successfully registered stream: %s (Subjects: %v)\n", cfg.Name, cfg.Subjects)
			}
		} else {
			_, err = js.UpdateStream(cfg)
			if err != nil {
				fmt.Printf(" [JETSTREAM] Stream %s verified active\n", cfg.Name)
			} else {
				fmt.Printf(" [JETSTREAM] Updated stream config: %s\n", cfg.Name)
			}
		}
	}
}

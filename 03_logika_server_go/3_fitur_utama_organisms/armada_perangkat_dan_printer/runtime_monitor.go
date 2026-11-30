package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"
)

func readAIConfigFile(path string) (map[string]map[string]interface{}, error) {
	var cfg map[string]map[string]interface{}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// runtimeMonitorProcessStart records portal process start for real uptime reporting.
var runtimeMonitorProcessStart = time.Now()

// GetRuntimeMonitor returns LIVE runtime status of platform engines.
// [AUDIT C1] All values are measured: Go runtime stats, real DB/Redis/NATS probes,
// and AI engine heartbeats from agent_heartbeats. No static/fabricated metrics.
// Engines without telemetry are reported as NO_HEARTBEAT / UNAVAILABLE ("—" values).
func (h *Handler) GetRuntimeMonitor(c *gin.Context) {
	type RuntimeEngineItem struct {
		Engine       string `json:"engine"`
		Status       string `json:"status"`
		Latency      string `json:"latency"`
		Memory       string `json:"memory"`
		CPU          string `json:"cpu"`
		Queue        string `json:"queue"`
		LastRun      string `json:"last_run"`
		Caller       string `json:"caller"`
		Subscriber   string `json:"subscriber"`
		PublishCount int    `json:"publish_count"`
		ErrorCount   int    `json:"error_count"`
		RestartCount int    `json:"restart_count"`
	}
	const na = "—"
	fmtAgo := func(t time.Time) string {
		if t.IsZero() {
			return na
		}
		d := time.Since(t)
		switch {
		case d < 2*time.Second:
			return "Just now"
		case d < time.Minute:
			return fmt.Sprintf("%ds ago", int(d.Seconds()))
		case d < time.Hour:
			return fmt.Sprintf("%dm ago", int(d.Minutes()))
		default:
			return fmt.Sprintf("%dh ago", int(d.Hours()))
		}
	}
	fmtLatency := func(d time.Duration) string {
		return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000.0)
	}

	engines := make([]RuntimeEngineItem, 0, 16)

	// 1. Dashboard server (this process) — Go runtime stats
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	engines = append(engines, RuntimeEngineItem{
		Engine:     "osi-dashboard-server",
		Status:     "ACTIVE",
		Latency:    na,
		Memory:     fmt.Sprintf("%d MB", m.Alloc/1024/1024),
		CPU:        na,
		Queue:      fmt.Sprintf("%d goroutines", runtime.NumGoroutine()),
		LastRun:    fmt.Sprintf("uptime %s", time.Since(runtimeMonitorProcessStart).Truncate(time.Second)),
		Caller:     "Nginx Reverse Proxy",
		Subscriber: "ws.telemetry.live",
	})

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	// 2. PostgreSQL — real ping + active connections
	pg := RuntimeEngineItem{Engine: "osi-postgres", Status: "UNAVAILABLE", Latency: na, Memory: na, CPU: na, Queue: na, LastRun: na,
		Caller: "Dashboard / AI Supervisor", Subscriber: "osi_system DB Connection Pool"}
	if h.db != nil {
		var one int
		t0 := time.Now()
		if err := h.db.WithContext(ctx).Raw("SELECT 1").Scan(&one).Error; err == nil {
			pg.Status = "ACTIVE"
			pg.Latency = fmtLatency(time.Since(t0))
			pg.LastRun = "Just now"
			var active int64
			if h.db.WithContext(ctx).Raw("SELECT COUNT(*) FROM pg_stat_activity WHERE state = 'active'").Scan(&active).Error == nil {
				pg.Queue = fmt.Sprintf("%d active tx", active)
			}
		} else {
			pg.ErrorCount = 1
		}
	}
	engines = append(engines, pg)

	// 3. Redis — real PING + key count
	rd := RuntimeEngineItem{Engine: "osi-redis", Status: "UNAVAILABLE", Latency: na, Memory: na, CPU: na, Queue: na, LastRun: na,
		Caller: "Distributed Locks / Session Cache", Subscriber: "redis.pubsub.cluster"}
	if h.rdb != nil {
		t0 := time.Now()
		if err := h.rdb.Ping(ctx).Err(); err == nil {
			rd.Status = "ACTIVE"
			rd.Latency = fmtLatency(time.Since(t0))
			rd.LastRun = "Just now"
			if n, err := h.rdb.DBSize(ctx).Result(); err == nil {
				rd.Queue = fmt.Sprintf("%d keys", n)
			}
		} else {
			rd.ErrorCount = 1
		}
	}
	engines = append(engines, rd)

	// 4. NATS — real connection state, RTT and message counters
	nt := RuntimeEngineItem{Engine: "osi-nats", Status: "UNAVAILABLE", Latency: na, Memory: na, CPU: na, Queue: na, LastRun: na,
		Caller: "Core Microservices", Subscriber: "* (JetStream Global Bus)"}
	if h.natsConn != nil {
		if h.natsConn.IsConnected() {
			nt.Status = "ACTIVE"
			nt.LastRun = "Just now"
			if rtt, err := h.natsConn.RTT(); err == nil {
				nt.Latency = fmtLatency(rtt)
			}
		} else {
			nt.Status = "DISCONNECTED"
		}
		st := h.natsConn.Stats()
		nt.PublishCount = int(st.OutMsgs)
		nt.Queue = fmt.Sprintf("%d in msgs", st.InMsgs)
		nt.RestartCount = int(st.Reconnects)
		if h.natsConn.LastError() != nil {
			nt.ErrorCount = 1
		}
	}
	engines = append(engines, nt)

	// 5. AI engines — from agent_heartbeats (written by the engines themselves)
	type hbRow struct {
		Agent      string    `gorm:"column:agent"`
		Status     string    `gorm:"column:status"`
		Uptime     int64     `gorm:"column:uptime"`
		QueueDepth int       `gorm:"column:queue_depth"`
		CPU        float64   `gorm:"column:cpu"`
		LastSeen   time.Time `gorm:"column:last_seen"`
	}
	heartbeats := map[string]hbRow{}
	if h.db != nil {
		var rows []hbRow
		if err := h.db.WithContext(ctx).Raw(`SELECT agent, COALESCE(status,'') AS status, COALESCE(uptime,0) AS uptime,
			COALESCE(queue_depth,0) AS queue_depth, COALESCE(cpu,0) AS cpu, last_seen
			FROM agent_heartbeats ORDER BY last_seen DESC LIMIT 200`).Scan(&rows).Error; err == nil {
			for _, r := range rows {
				heartbeats[strings.ToLower(strings.TrimSpace(r.Agent))] = r
			}
		}
	}

	aiEngines := []struct{ name, caller, subject string }{
		{"osi-python-ai-core", "NATS Broker / API", "ai.consensus.v3"},
		{"osi-ingestion-server", "Telemetry Agents / Syslog", "telemetry.logs.v1"},
		{"osi-ai-consensus", "RAG Engine / Supervisor", "ai.policy.gate"},
		{"osi-ai-daemons", "Scheduler Service", "autonomous.remediation"},
		{"osi-ai-rag", "Embeddings Vector Search", "rag.vector.query"},
		{"ai-supervisor", "Python AI Supervisor Core", "ai.supervisor.control"},
		{"intent-router", "Multi-LLM Intent Router", "ai.intent.route"},
		{"ai-planner", "AI Planning Engine", "ai.plan.formulate"},
		{"ai-verifier", "Double-Gate Verifier Engine", "ai.verify.gate"},
		{"ai-executor", "AI Execution Dispatcher", "ai.execute.command"},
		{"ai-reflector", "RLHF & Feedback Collector", "ai.reflect.rlhf"},
		{"osi-secure-relay", "Remote Control Protocol", "secure.relay.channel"},
	}
	for _, e := range aiEngines {
		item := RuntimeEngineItem{Engine: e.name, Status: "NO_HEARTBEAT", Latency: na, Memory: na, CPU: na, Queue: na, LastRun: na,
			Caller: e.caller, Subscriber: e.subject}
		hb, ok := heartbeats[e.name]
		if !ok {
			// tolerate short agent names (e.g. "rag" for "osi-ai-rag")
			short := strings.TrimPrefix(strings.TrimPrefix(e.name, "osi-"), "ai-")
			hb, ok = heartbeats[short]
		}
		if ok {
			age := time.Since(hb.LastSeen)
			switch {
			case hb.LastSeen.IsZero():
				item.Status = "NO_HEARTBEAT"
			case age <= 90*time.Second && strings.EqualFold(hb.Status, "ONLINE") || age <= 90*time.Second && strings.EqualFold(hb.Status, "ACTIVE"):
				item.Status = "ACTIVE"
			case age <= 5*time.Minute:
				item.Status = "STALE"
			default:
				item.Status = "OFFLINE"
			}
			item.CPU = fmt.Sprintf("%.1f%%", hb.CPU)
			item.Queue = fmt.Sprintf("%d jobs", hb.QueueDepth)
			item.LastRun = fmtAgo(hb.LastSeen)
		}
		engines = append(engines, item)
	}

	c.JSON(http.StatusOK, engines)
}

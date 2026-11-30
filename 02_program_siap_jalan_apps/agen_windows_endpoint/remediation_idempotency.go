//go:build windows

package main

import (
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// RemediationCommand represents an encrypted HITL approved action payload
type RemediationCommand struct {
	CommandID     string                 `json:"command_id"`
	IncidentID    string                 `json:"incident_id"`
	CorrelationID string                 `json:"correlation_id,omitempty"`
	KeyVersion    int                    `json:"key_version,omitempty"`
	ActionType    string                 `json:"action_type"`
	Target        string                 `json:"target"`
	Params        map[string]interface{} `json:"params"`
	IssuedBy      string                 `json:"issued_by"`
	Timestamp     string                 `json:"timestamp"`
}

// CommandAckResponse represents the response ACK sent back to NATS
type CommandAckResponse struct {
	CommandID string `json:"command_id"`
	Status    string `json:"status"` // ACK_SUCCESS | ACK_DUPLICATE | ACK_FAILED
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"`
	AgentID   string `json:"agent_id"`
	SiteID    string `json:"site_id"`
}

// AgentIdempotencyManager manages 5-minute TTL command cache to prevent duplicate executions
type AgentIdempotencyManager struct {
	mu          sync.RWMutex
	memoryCache map[string]time.Time
	sqliteDB    *sql.DB
	ttlDuration time.Duration
}

// NewAgentIdempotencyManager creates a thread-safe idempotency manager with SQLite WAL persistence
func NewAgentIdempotencyManager(ttl time.Duration) *AgentIdempotencyManager {
	mgr := &AgentIdempotencyManager{
		memoryCache: make(map[string]time.Time),
		ttlDuration: ttl,
	}

	// Setup SQLite WAL cache persistence
	cacheDir := os.TempDir()
	dbPath := filepath.Join(cacheDir, "osi_agent_idempotency.db")
	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL")
	if err == nil {
		mgr.sqliteDB = db
		_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS idempotency_cache (
			command_id TEXT PRIMARY KEY,
			action_type TEXT,
			target TEXT,
			executed_at TIMESTAMP
		);`)
		_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS offline_remediation_evidence (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			incident_id TEXT,
			action_name TEXT,
			target_device TEXT,
			execution_timestamp TIMESTAMP,
			exit_code INTEGER,
			stdout_output TEXT,
			verified_healthy BOOLEAN,
			synced_to_server BOOLEAN DEFAULT 0
		);`)
		mgr.loadFromSQLite()
	}

	// Start background cleanup ticker
	go mgr.startCleanupLoop()
	return mgr
}

func (m *AgentIdempotencyManager) loadFromSQLite() {
	if m.sqliteDB == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	cutoff := time.Now().Add(-m.ttlDuration)
	rows, err := m.sqliteDB.Query("SELECT command_id, executed_at FROM idempotency_cache WHERE executed_at > ?", cutoff)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var cmdID string
		var executedAt time.Time
		if err := rows.Scan(&cmdID, &executedAt); err == nil {
			m.memoryCache[cmdID] = executedAt
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("[IDEMPOTENCY] Warning: error iterating idempotency cache rows: %v", err)
	}
}

// IsDuplicate checks if command_id has been executed within the TTL window (5-10 mins)
func (m *AgentIdempotencyManager) IsDuplicate(commandID string) bool {
	if commandID == "" {
		return false
	}
	m.mu.RLock()
	executedAt, exists := m.memoryCache[commandID]
	m.mu.RUnlock()

	if exists {
		if time.Since(executedAt) < m.ttlDuration {
			return true
		}
	}
	return false
}

// RecordExecution stores command_id in memory and SQLite WAL persistence
func (m *AgentIdempotencyManager) RecordExecution(commandID, actionType, target string) {
	if commandID == "" {
		return
	}
	now := time.Now()
	m.mu.Lock()
	m.memoryCache[commandID] = now
	m.mu.Unlock()

	if m.sqliteDB != nil {
		_, _ = m.sqliteDB.Exec(
			"INSERT OR REPLACE INTO idempotency_cache (command_id, action_type, target, executed_at) VALUES (?, ?, ?, ?)",
			commandID, actionType, target, now,
		)
	}
}

func (m *AgentIdempotencyManager) startCleanupLoop() {
	ticker := time.NewTicker(2 * time.Minute)
	for range ticker.C {
		m.mu.Lock()
		cutoff := time.Now().Add(-m.ttlDuration)
		for cmdID, executedAt := range m.memoryCache {
			if executedAt.Before(cutoff) {
				delete(m.memoryCache, cmdID)
			}
		}
		m.mu.Unlock()

		if m.sqliteDB != nil {
			_, _ = m.sqliteDB.Exec("DELETE FROM idempotency_cache WHERE executed_at < ?", cutoff)
		}
	}
}

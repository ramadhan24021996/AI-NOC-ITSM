package chat

import (
	"context"
	"github.com/go-redis/redis/v8"
	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/ai"
	wsPkg "go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"gorm.io/gorm"
	"sync"
	"time"
)

var chatCtx = context.Background()

// --- MODELS ---

type OperatorPresence struct {
	OperatorID string    `gorm:"primaryKey;column:operator_id" json:"operator_id"`
	Status     string    `gorm:"column:status" json:"status"` // ONLINE, OFFLINE, BUSY, TYPING
	LastSeen   time.Time `gorm:"column:last_seen" json:"last_seen"`
	TypingTo   string    `gorm:"column:typing_to" json:"typing_to"`
}

func (OperatorPresence) TableName() string { return "operator_presence" }

type ChatFeedback struct {
	ID                   uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SessionClientID      string    `gorm:"column:session_client_id" json:"session_client_id"`
	ResolutionStatus     string    `gorm:"column:resolution_status" json:"resolution_status"`
	OperatorNotes        string    `gorm:"column:operator_notes" json:"operator_notes"`
	AIRecommendationUsed bool      `gorm:"column:ai_recommendation_used" json:"ai_recommendation_used"`
	Successful           bool      `gorm:"column:successful" json:"successful"`
	EscalationLevel      string    `gorm:"column:escalation_level" json:"escalation_level"`
	CreatedAt            time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
}

func (ChatFeedback) TableName() string { return "chat_feedback" }

// P7: Live Thread Message representation for NATS
type LiveThreadMessage struct {
	MessageID   string                 `json:"message_id,omitempty"`
	ID          int64                  `json:"id"`
	IncidentID  int                    `json:"incident_id"`
	ClientID    string                 `json:"client_id"`
	SenderType  string                 `json:"sender_type"` // CLIENT, OPERATOR, SYSTEM, AI
	Message     string                 `json:"message"`
	Attachment  string                 `json:"attachment,omitempty"`
	Timestamp   string                 `json:"timestamp"`
	IsSystemMsg bool                   `json:"is_system_msg"`
	ThreadType  string                 `json:"thread_type"` // SUPPORT, INCIDENT, ESCALATION
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

var (
	processedNatsMessages sync.Map
)

func isDuplicateNatsMessage(messageID string) bool {
	if messageID == "" {
		return false
	}
	_, loaded := processedNatsMessages.LoadOrStore(messageID, time.Now())
	return loaded
}

// --- WEBSOCKET HUB ---

type SafeConn struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

func (sc *SafeConn) WriteJSON(v interface{}) error {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.conn.WriteJSON(v)
}

func (sc *SafeConn) Close() error {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.conn.Close()
}

func (sc *SafeConn) ReadJSON(v interface{}) error {
	return sc.conn.ReadJSON(v)
}

type ChatHub struct {
	mu         sync.RWMutex
	operators  map[string]*SafeConn // operatorID -> conn
	clients    map[string]*SafeConn // clientID -> conn
	sessions   map[string]string    // clientID -> assignedOperatorID
	redis      *redis.Client
	db         *gorm.DB
	natsConn   *nats.Conn
	supervisor *ai.AISupervisor
}

var globalChatHub *ChatHub

type MetricBucket struct {
	mu         sync.Mutex
	CPUValues  []float64
	RAMValues  []float64
	LastBucket time.Time
}

var globalMetricDownsampler = &MetricBucket{
	CPUValues:  make([]float64, 0),
	RAMValues:  make([]float64, 0),
	LastBucket: time.Now(),
}

// AddMetricPoint aggregates metric points into 1-second buckets to prevent DOM repaint lags
func (mb *MetricBucket) AddMetricPoint(cpu, ram float64) (float64, float64, bool) {
	mb.mu.Lock()
	defer mb.mu.Unlock()

	mb.CPUValues = append(mb.CPUValues, cpu)
	mb.RAMValues = append(mb.RAMValues, ram)

	if time.Since(mb.LastBucket) >= 1*time.Second {
		avgCPU := 0.0
		for _, v := range mb.CPUValues {
			avgCPU += v
		}
		if len(mb.CPUValues) > 0 {
			avgCPU /= float64(len(mb.CPUValues))
		}

		avgRAM := 0.0
		for _, v := range mb.RAMValues {
			avgRAM += v
		}
		if len(mb.RAMValues) > 0 {
			avgRAM /= float64(len(mb.RAMValues))
		}

		mb.CPUValues = mb.CPUValues[:0]
		mb.RAMValues = mb.RAMValues[:0]
		mb.LastBucket = time.Now()

		return avgCPU, avgRAM, true
	}

	return 0, 0, false
}

// --- REDIS SUBSCRIBER ---

type ChatEvent struct {
	Type       string      `json:"type"`
	ClientID   string      `json:"client_id,omitempty"`
	OperatorID string      `json:"operator_id,omitempty"`
	SenderType string      `json:"sender_type,omitempty"` // CLIENT, OPERATOR, SYSTEM, AI
	Data       interface{} `json:"data,omitempty"`
}

type IngestorChatEvent struct {
	Type     string      `json:"type"`
	ClientID string      `json:"client_id"`
	Sender   string      `json:"sender,omitempty"`
	Data     interface{} `json:"data,omitempty"`
}

var chatUpgrader = websocket.Upgrader{
	CheckOrigin:  wsPkg.CheckSameOrigin,
	Subprotocols: []string{"bearer"},
}

func getChatNatsConn() *nats.Conn {
	if globalChatHub == nil {
		return nil
	}
	return globalChatHub.natsConn
}

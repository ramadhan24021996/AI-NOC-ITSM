package main

import (
	"encoding/json"
	"fmt"
	"github.com/nats-io/nats.go"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	TelegramBotToken    string
	TelegramApiUrl      string
	TelegramFileBaseUrl string // Optional override for testing; defaults to https://api.telegram.org/file/bot<token>
	AuthorizedAdmins    []int64
	DB                  *gorm.DB
	natsConn            *nats.Conn

	callbackReplayMu         sync.Mutex
	seenCallbackQueryIDs     = make(map[string]time.Time)
	validTelegramTokenIDRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	safeUploadFilenameCharRe = regexp.MustCompile(`[^A-Za-z0-9._-]`)
)

const (
	maxSeenCallbackQueryIDs = 4096
	callbackReplayTTL       = 15 * time.Minute
)

func tryClaimCallbackQueryID(callbackQueryID string) bool {
	id := strings.TrimSpace(callbackQueryID)
	if id == "" || len(id) > 128 {
		return false
	}
	now := time.Now()
	callbackReplayMu.Lock()
	defer callbackReplayMu.Unlock()

	for k, ts := range seenCallbackQueryIDs {
		if now.Sub(ts) > callbackReplayTTL {
			delete(seenCallbackQueryIDs, k)
		}
	}
	if _, exists := seenCallbackQueryIDs[id]; exists {
		return false
	}
	if len(seenCallbackQueryIDs) >= maxSeenCallbackQueryIDs {
		return false
	}
	seenCallbackQueryIDs[id] = now
	return true
}

func resetCallbackReplayStoreForTests() {
	callbackReplayMu.Lock()
	seenCallbackQueryIDs = make(map[string]time.Time)
	callbackReplayMu.Unlock()
}

func scrubTelegramToken(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if TelegramBotToken != "" {
		msg = strings.ReplaceAll(msg, TelegramBotToken, "[REDACTED]")
	}
	return msg
}

func sanitizeTelegramUploadFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" || base == ".." {
		return "attachment.bin"
	}
	clean := safeUploadFilenameCharRe.ReplaceAllString(base, "_")
	clean = strings.TrimLeft(clean, ".")
	if clean == "" {
		return "attachment.bin"
	}
	if len(clean) > 128 {
		clean = clean[:128]
	}
	return clean
}

func newNoRedirectHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

type PendingRemediation struct {
	ActionID    string    `gorm:"type:text;primaryKey;column:action_id"`
	Command     string    `gorm:"type:text;not null;column:command"`
	Description string    `gorm:"type:text;column:description"`
	Status      string    `gorm:"type:text;default:'PENDING';column:status"`
	CreatedAt   time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (PendingRemediation) TableName() string {
	return "pending_remediations"
}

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
	ThreadType  string                 `json:"thread_type"`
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

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}

func initEnv() {
	TelegramBotToken = os.Getenv("TELEGRAM_BOT_TOKEN")
	if TelegramBotToken == "" {
		fmt.Println("[TELEGRAM] SECURITY WARNING: TELEGRAM_BOT_TOKEN is not configured.")
	}
	TelegramApiUrl = fmt.Sprintf("https://api.telegram.org/bot%s", TelegramBotToken)

	adminsStr := os.Getenv("AUTHORIZED_ADMINS")
	if adminsStr == "" {
		fmt.Println("[TELEGRAM] SECURITY WARNING: AUTHORIZED_ADMINS is not configured.")
	}
	parts := strings.Split(adminsStr, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if id, err := strconv.ParseInt(p, 10, 64); err == nil {
			AuthorizedAdmins = append(AuthorizedAdmins, id)
		}
	}
}

func initDatabase() {
	host := getEnv("DB_HOST", "postgres")
	port := getEnv("DB_PORT", "5432")
	dbname := getEnv("DB_NAME", "osi_system")

	decUser := os.Getenv("DB_USER")
	if decUser == "" {
		decUser = "postgres"
	}
	decPass := os.Getenv("DB_PASSWORD")
	if decPass == "" {
		fmt.Println("[DB WARNING] DB_PASSWORD is not set in environment.")
	}

	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable TimeZone=UTC",
		host, port, decUser, decPass, dbname)

	var db *gorm.DB
	var err error
	for i := 0; i < 5; i++ {
		db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{
			Logger: logger.Default.LogMode(logger.Warn),
		})
		if err == nil {
			break
		}
		fmt.Printf("[DB INFO] Waiting for database connection... retry %d/5\n", i+1)
		time.Sleep(3 * time.Second)
	}

	if err != nil {
		fmt.Printf("[DB FATAL] Failed to connect to database: %v\n", err)
		os.Exit(1)
	}

	err = db.AutoMigrate(&PendingRemediation{})
	if err != nil {
		fmt.Printf("[DB ERROR] Auto migration failed: %v\n", err)
	}

	DB = db
	fmt.Println("[DB] Database connected and schema migrated.")
}

func initNats() {
	natsHost := getEnv("NATS_HOST", "nats")
	natsPort := getEnv("NATS_PORT", "4222")
	natsToken := getEnv("NATS_TOKEN", getEnv("OSI_SECURITY_KEY", ""))
	var err error

	for retries := 0; retries < 5; retries++ {
		natsURL := fmt.Sprintf("nats://%s:%s", natsHost, natsPort)
		if natsToken != "" {
			natsURL = fmt.Sprintf("nats://%s@%s:%s", natsToken, natsHost, natsPort)
		}
		natsConn, err = nats.Connect(natsURL)
		if err == nil {
			break
		}
		fmt.Printf("[NATS INFO] Waiting for NATS connection... retry %d/5\n", retries+1)
		time.Sleep(3 * time.Second)
	}

	if err != nil {
		fmt.Printf("[NATS ERROR] Failed to connect to NATS: %v\n", err)
	} else {
		fmt.Println("[NATS] Connected to NATS.")
		_, _ = natsConn.QueueSubscribe("chat.site.*.thread.*", "telegram-bot-group", func(m *nats.Msg) {
			handleNatsThreadMessage(m)
		})
	}
}

func handleNatsThreadMessage(m *nats.Msg) {
	var msg LiveThreadMessage
	if err := json.Unmarshal(m.Data, &msg); err != nil {
		return
	}

	if isDuplicateNatsMessage(msg.MessageID) {
		return
	}

	if msg.Metadata != nil {
		if src, ok := msg.Metadata["source_channel"].(string); ok && src == "telegram" {
			return
		}
	}

	tgText := fmt.Sprintf("💬 <b>Incident #%d Chat Thread Update</b>\n\n", msg.IncidentID)
	if msg.IsSystemMsg {
		tgText += fmt.Sprintf("⚙️ <b>SYSTEM:</b> %s", msg.Message)
	} else {
		tgText += fmt.Sprintf("👤 <b>%s:</b> %s", msg.SenderType, msg.Message)
	}

	chatID, _ := strconv.ParseInt(getEnv("TELEGRAM_CHAT_ID", "7794987703"), 10, 64)
	sentMsgID := sendTelegramMessage(chatID, tgText)

	if sentMsgID > 0 {
		mapping := map[string]interface{}{
			"telegram_message_id": sentMsgID,
			"client_id":           msg.ClientID,
			"chat_message_id":     msg.ID,
			"created_at":          time.Now(),
		}
		DB.Table("telegram_chat_mappings").Create(&mapping)
	}
}

func main() {
	initEnv()
	initDatabase()
	initNats()
	startPolling()
}

func cleanSiteID(siteID string) string {
	if siteID == "" {
		return "global"
	}
	s := strings.ToLower(siteID)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, ".", "_")
	return s
}

func getIncidentSiteID(db *gorm.DB, incidentID int64) string {
	var siteID string
	db.Table("fleet_incidents").Select("site_id").Where("incident_id = ?", incidentID).Scan(&siteID)
	return cleanSiteID(siteID)
}

package server

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	proactiveAnnounceMu        sync.Mutex
	proactiveAnnounceCooldowns = make(map[string]time.Time)
)

// getJarvisInternalBearerToken returns a dedicated internal service token from env
// OR mints a short-lived signed HS256 service JWT using JWT_SECRET (never leaks the raw signing secret).
func getJarvisInternalBearerToken() string {
	for _, envKey := range []string{"JARVIS_INTERNAL_TOKEN", "OSI_SECURITY_KEY"} {
		if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
			return val
		}
	}
	for _, jwtEnv := range []string{"JWT_SECRET", "JWT_SECRET_KEY"} {
		if secret := strings.TrimSpace(os.Getenv(jwtEnv)); secret != "" {
			tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
				"sub":     "go-portal-proxy",
				"user_id": "go-portal-proxy",
				"role":    "admin",
				"iss":     "osi-go-portal",
				"iat":     time.Now().Unix(),
				"exp":     time.Now().Add(60 * time.Second).Unix(),
			})
			if signed, err := tok.SignedString([]byte(secret)); err == nil {
				return signed
			}
		}
	}
	return ""
}

// buildJarvisProxyHeaders constructs authenticated headers with operator identity & RBAC role.
func buildJarvisProxyHeaders(c *gin.Context) http.Header {
	h := http.Header{}
	h.Set("X-Forwarded-From", "go-portal")
	if c != nil {
		if authHeader := strings.TrimSpace(c.GetHeader("Authorization")); authHeader != "" {
			h.Set("Authorization", authHeader)
		} else if internalTok := getJarvisInternalBearerToken(); internalTok != "" {
			h.Set("Authorization", "Bearer "+internalTok)
		} else {
			log.Printf("[JARVIS-PROXY] WARN: No Authorization header or internal secret env var configured")
		}
		if sessionID := strings.TrimSpace(c.GetHeader("X-Session-ID")); sessionID != "" {
			h.Set("X-Session-ID", sessionID)
		}
		if username := strings.TrimSpace(c.GetString("username")); username != "" {
			h.Set("X-Operator-User", username)
		} else if hdrUser := strings.TrimSpace(c.GetHeader("X-Operator-User")); hdrUser != "" {
			h.Set("X-Operator-User", hdrUser)
		}
		if role := strings.TrimSpace(c.GetString("role")); role != "" {
			h.Set("X-Operator-Role", role)
		} else if hdrRole := strings.TrimSpace(c.GetHeader("X-Operator-Role")); hdrRole != "" {
			h.Set("X-Operator-Role", hdrRole)
		}
	} else if internalTok := getJarvisInternalBearerToken(); internalTok != "" {
		h.Set("Authorization", "Bearer "+internalTok)
	}
	return h
}

// jarvisVoiceAPIURL is the base URL of the Python JARVIS Voice API Server.
// Configurable via JARVIS_VOICE_API_URL environment variable.
// Default: osi-jarvis-voice-server:8089 (Docker container hostname on osi-backend network)
// Bare-metal fallback: set JARVIS_VOICE_API_URL=http://127.0.0.1:8089
func getJarvisVoiceAPIURL() string {
	u := os.Getenv("JARVIS_VOICE_API_URL")
	if u == "" {
		// Default: Docker container hostname. Override to http://127.0.0.1:8089 for bare-metal.
		u = "http://osi-jarvis-voice-server:8089"
	}
	return u
}

// jarvisHTTPClient is a shared HTTP client with production timeouts.
// 45s timeout: voice pipeline STT+LLM+TTS can take up to 30s on first call.
var jarvisHTTPClient = &http.Client{
	Timeout: 45 * time.Second,
}

// RegisterJarvisAPIRoutes wires all JARVIS Voice API proxy routes into the Gin router.
// Called from runPortal() in dashboard_server.go.
//
// Routes registered:
//
//	POST /api/jarvis/voice/query   — Main voice command processing endpoint
//	GET  /api/jarvis/voice/duplex  — Real-time full-duplex WebSocket voice streaming (<300ms)
//	GET  /api/jarvis/health        — Liveness probe for Python runtime
func RegisterJarvisAPIRoutes(r *gin.Engine) {
	jarvis := r.Group("/api/jarvis")

	// ── POST /api/jarvis/voice/query ─────────────────────────────────────────
	// Main JARVIS voice command endpoint.
	// Accepts: { "question": string, "session_id": string, "urgency": string }
	// Returns: { "answer_text": string, "audio_b64": string, "intent": string, ... }
	jarvis.POST("/voice/query", func(c *gin.Context) {
		proxyToJarvisVoiceServer(c, "POST", "/jarvis/voice/query")
	})

	// ── GET /api/jarvis/voice/duplex ──────────────────────────────────────────
	// Real-time Full-Duplex WebSocket voice streaming + Barge-in Interruption.
	jarvis.GET("/voice/duplex", handleJarvisVoiceDuplexWS)

	// ── GET /api/jarvis/health ────────────────────────────────────────────────
	// Health probe — checks if Python JARVIS Runtime is initialized & ready.
	// Used by: monitoring, load balancer, frontend startup check.
	jarvis.GET("/health", func(c *gin.Context) {
		proxyToJarvisVoiceServer(c, "GET", "/jarvis/health")
	})

	// ── GET /api/jarvis/voice/health ──────────────────────────────────────────
	// Detailed Voice Subsystem Health (TTS, STT, Wake Word, Cache, Rate Limiter).
	jarvis.GET("/voice/health", func(c *gin.Context) {
		proxyToJarvisVoiceServer(c, "GET", "/jarvis/voice/health")
	})

	// ── POST /api/jarvis/proactive/announce ──────────────────────────────────
	// Proactive alert proxy route.
	jarvis.POST("/proactive/announce", func(c *gin.Context) {
		proxyToJarvisVoiceServer(c, "POST", "/jarvis/proactive/announce")
	})

	// ── POST /api/jarvis/proactive/delivery_ack ──────────────────────────────
	// Proactive voice delivery acknowledgment from browser client.
	jarvis.POST("/proactive/delivery_ack", func(c *gin.Context) {
		proxyToJarvisVoiceServer(c, "POST", "/jarvis/proactive/delivery_ack")
	})

	// ── GET  /api/jarvis/voice/config ────────────────────────────────────────
	// Read current JARVIS Voice & Gender configuration (persona, voice_name, rate, pitch, engine).
	jarvis.GET("/voice/config", func(c *gin.Context) {
		proxyToJarvisVoiceServer(c, "GET", "/jarvis/voice/config")
	})

	// ── POST /api/jarvis/voice/config ────────────────────────────────────────
	// Update JARVIS Voice & Gender config at runtime — no server restart needed.
	// Accepts: { "voice_name": "id-ID-GadisNeural", "active_persona": "executive", ... }
	jarvis.POST("/voice/config", func(c *gin.Context) {
		proxyToJarvisVoiceServer(c, "POST", "/jarvis/voice/config")
	})

	fmt.Println("[BOOT] JARVIS Voice API routes registered: POST /api/jarvis/voice/query | GET /api/jarvis/voice/duplex | GET /api/jarvis/health | POST /api/jarvis/proactive/announce | GET+POST /api/jarvis/voice/config")
}

// handleJarvisVoiceDuplexWS proxies full-duplex WebSocket voice stream between Browser & Python JARVIS Voice Server.
func handleJarvisVoiceDuplexWS(c *gin.Context) {
	clientConn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		fmt.Printf("[JARVIS-WS] ❌ Client WebSocket upgrade failed: %v\n", err)
		return
	}
	defer clientConn.Close()

	// Convert http(s) URL to ws(s) URL
	pyBase := getJarvisVoiceAPIURL()
	wsURL := strings.Replace(pyBase, "http://", "ws://", 1)
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1) + "/jarvis/voice/duplex"

	wsHeaders := buildJarvisProxyHeaders(c)
	pyConn, _, err := websocket.DefaultDialer.Dial(wsURL, wsHeaders)
	if err != nil {
		fmt.Printf("[JARVIS-WS] ❌ Python JARVIS Voice Server WebSocket dial error (%s): %v\n", wsURL, err)
		errResp := map[string]interface{}{
			"avatar_state": "ERROR",
			"error":        fmt.Sprintf("Sistem otak JARVIS (Python Voice WS) tidak dapat dijangkau di %s", wsURL),
		}
		jsonBytes, _ := json.Marshal(errResp)
		clientConn.WriteMessage(websocket.TextMessage, jsonBytes)
		return
	}
	defer pyConn.Close()

	fmt.Printf("[JARVIS-WS] ⚡ Full-Duplex WebSocket Proxy Established: Client <-> %s\n", wsURL)

	errChan := make(chan error, 2)

	// Goroutine 1: Client -> Python Server
	go func() {
		for {
			msgType, data, err := clientConn.ReadMessage()
			if err != nil {
				errChan <- err
				return
			}
			if err := pyConn.WriteMessage(msgType, data); err != nil {
				errChan <- err
				return
			}
		}
	}()

	// Goroutine 2: Python Server -> Client
	go func() {
		for {
			msgType, data, err := pyConn.ReadMessage()
			if err != nil {
				errChan <- err
				return
			}
			if err := clientConn.WriteMessage(msgType, data); err != nil {
				errChan <- err
				return
			}
			// Non-blocking avatar state broadcast to other UI components
			if msgType == websocket.TextMessage {
				go broadcastJarvisAvatarState(data)
			}
		}
	}()

	<-errChan
	fmt.Println("[JARVIS-WS] Full-Duplex WebSocket Proxy Closed")
}

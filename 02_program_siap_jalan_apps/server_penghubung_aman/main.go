package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	TelegramBotToken string
	TelegramChatID   string
	HMACSecret       []byte

	replayMu   sync.Mutex
	replaySeen = make(map[string]int64)
)

type RelayPayload struct {
	Message     string `json:"message"`
	PhotoB64    string `json:"photo_b64,omitempty"`
	ReplyMarkup string `json:"reply_markup,omitempty"`
}

func initEnv() {
	TelegramBotToken = os.Getenv("TELEGRAM_BOT_TOKEN")
	TelegramChatID = os.Getenv("TELEGRAM_CHAT_ID")
	secret := os.Getenv("HMAC_SECRET")
	if secret == "" {
		secret = os.Getenv("OSI_SECURITY_KEY")
	}
	if secret == "" {
		fmt.Println("[RELAY FATAL] HMAC_SECRET / OSI_SECURITY_KEY is not configured. Relay refusing to run with hardcoded secret.")
		os.Exit(1)
	}
	HMACSecret = []byte(secret)
}

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}

func verifySignature(c *gin.Context, body []byte) (bool, string) {
	sig := c.GetHeader("X-Signature")
	ts := c.GetHeader("X-Timestamp")

	if sig == "" || ts == "" {
		return false, "Missing HMAC Headers"
	}

	tsInt, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false, "Invalid Timestamp Format"
	}

	// [WS-2 / T-10] Strict 60-second replay window protection
	now := time.Now().Unix()
	if math.Abs(float64(now-tsInt)) > 60 {
		return false, "Request Timestamp Expired (>60s skew)"
	}

	// Calculate signature
	msgToSign := append([]byte(ts), body...)
	mac := hmac.New(sha256.New, HMACSecret)
	mac.Write(msgToSign)
	expectedMAC := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(expectedMAC), []byte(sig)) {
		return false, "Invalid Signature"
	}

	// Per-signature + body digest replay cache (single-use within 60s skew window)
	nonce := strings.TrimSpace(c.GetHeader("X-Nonce"))
	reqSum := sha256.Sum256(append([]byte(ts+":"+nonce+":"+sig+":"), body...))
	replayKey := hex.EncodeToString(reqSum[:])

	replayMu.Lock()
	defer replayMu.Unlock()
	if len(replaySeen) > 4096 {
		cutoff := now - 90
		for k, seenTs := range replaySeen {
			if seenTs < cutoff {
				delete(replaySeen, k)
			}
		}
	}
	if prevTs, exists := replaySeen[replayKey]; exists && (now-prevTs) <= 90 {
		return false, "Replay detected: request already consumed"
	}
	replaySeen[replayKey] = now

	return true, "OK"
}

func buildRelayRouter() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	r.POST("/relay/telegram/send", func(c *gin.Context) {
		// Read raw body for HMAC signature verification
		bodyBytes, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Failed to read request body"})
			return
		}

		isValid, errMsg := verifySignature(c, bodyBytes)
		if !isValid {
			fmt.Printf("[SECURITY ALERT] Permintaan tidak sah ditolak: %s\n", errMsg)
			c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": errMsg})
			return
		}

		// Parse bodyBytes to Payload struct
		var payload RelayPayload
		if err := json.Unmarshal(bodyBytes, &payload); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Invalid JSON structure"})
			return
		}

		if payload.Message == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Empty payload"})
			return
		}

		var messageID int64

		// Process Telegram notification
		if payload.PhotoB64 != "" {
			photoBytes, err := base64.StdEncoding.DecodeString(payload.PhotoB64)
			if err != nil {
				// Try raw decoding if it fails
				photoBytes, err = base64.RawStdEncoding.DecodeString(payload.PhotoB64)
			}
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Invalid base64 photo data"})
				return
			}

			// Telegram caption limit is 1024 characters
			if len(payload.Message) > 1000 {
				// Send message text first
				if id, err := sendTelegramTextMessage(payload.Message, payload.ReplyMarkup); err != nil {
					fmt.Printf("[FAIL] Gagal kirim teks Telegram: %v\n", err)
				} else {
					messageID = id
				}
				// Send photo with generic caption
				caption := "📸 <b>Screenshot Lampiran Terkait</b> (Detail insiden terlampir di atas)"
				if _, err := sendTelegramPhotoMessage(photoBytes, caption, ""); err != nil {
					fmt.Printf("[FAIL] Kegagalan dari API Telegram: %v\n", err)
					c.JSON(http.StatusBadGateway, gin.H{"success": false, "error": err.Error()})
					return
				}
			} else {
				if id, err := sendTelegramPhotoMessage(photoBytes, payload.Message, payload.ReplyMarkup); err != nil {
					fmt.Printf("[FAIL] Kegagalan dari API Telegram: %v\n", err)
					c.JSON(http.StatusBadGateway, gin.H{"success": false, "error": err.Error()})
					return
				} else {
					messageID = id
				}
			}
		} else {
			// Text only message
			if id, err := sendTelegramTextMessage(payload.Message, payload.ReplyMarkup); err != nil {
				fmt.Printf("[FAIL] Kegagalan dari API Telegram: %v\n", err)
				c.JSON(http.StatusBadGateway, gin.H{"success": false, "error": err.Error()})
				return
			} else {
				messageID = id
			}
		}

		fmt.Println("[OK] Relay berhasil mengirim ke Telegram.")
		c.JSON(http.StatusOK, gin.H{"success": true, "message_id": messageID})
	})

	return r
}

func main() {
	initEnv()
	gin.SetMode(gin.ReleaseMode)
	r := buildRelayRouter()

	fmt.Println("==================================================")
	fmt.Println("[SECURE] SECURE RELAY API (EDGE WORKER) STARTED (Go)")
	fmt.Println("[SECURE] Zero-Trust HMAC + Single-Use Replay Protection: ACTIVE")
	fmt.Println("==================================================")

	port := getEnv("RELAY_PORT", "9998")
	certFile := strings.TrimSpace(os.Getenv("RELAY_TLS_CERT"))
	keyFile := strings.TrimSpace(os.Getenv("RELAY_TLS_KEY"))
	requireTLS := strings.EqualFold(strings.TrimSpace(os.Getenv("RELAY_REQUIRE_TLS")), "true") || strings.TrimSpace(os.Getenv("RELAY_REQUIRE_TLS")) == "1"

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}

	if certFile != "" && keyFile != "" {
		fmt.Printf("[SECURE] Relay TLS listener active on :%s\n", port)
		if err := srv.ListenAndServeTLS(certFile, keyFile); err != nil {
			fmt.Printf("[RELAY FATAL] TLS server failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if requireTLS {
		fmt.Println("[RELAY FATAL] RELAY_REQUIRE_TLS=true but RELAY_TLS_CERT/RELAY_TLS_KEY missing")
		os.Exit(1)
	}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Printf("[RELAY FATAL] HTTP server failed: %v\n", err)
		os.Exit(1)
	}
}

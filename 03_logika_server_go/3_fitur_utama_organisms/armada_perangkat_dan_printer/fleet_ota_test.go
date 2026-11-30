package api

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/otacrypto"
)

func setupTestOTAKeys(t *testing.T) *ecdsa.PublicKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa generate failed: %v", err)
	}
	privDER, _ := x509.MarshalPKCS8PrivateKey(priv)
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	t.Setenv("OTA_SIGNING_PRIVATE_KEY", string(privPEM))
	return &priv.PublicKey
}

func TestFleetOTAHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	otaDir := filepath.Join(tmpDir, "02_program_siap_jalan_apps", "paket_siap_sebar_dist")
	if err := os.MkdirAll(otaDir, 0o755); err != nil {
		t.Fatalf("failed to create temp OTA dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(otaDir, "agent.exe"), []byte("MZ-windows-agent-binary-fixture"), 0o644); err != nil {
		t.Fatalf("failed to write agent.exe fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(otaDir, "osi_linux_agent"), []byte("ELF-linux-agent-binary-fixture"), 0o755); err != nil {
		t.Fatalf("failed to write osi_linux_agent fixture: %v", err)
	}
	h := &Handler{baseDir: tmpDir}

	r := gin.New()
	r.POST("/api/fleet/ota/trigger", h.TriggerOTAUpdate)
	r.GET("/api/fleet/ota/download", h.DownloadOTABinary)

	t.Run("TriggerOTAUpdate fails closed when signing key unset", func(t *testing.T) {
		t.Setenv("OTA_SIGNING_PRIVATE_KEY", "")
		t.Setenv("OTA_SIGNING_PRIVATE_KEY_FILE", "")
		body, _ := json.Marshal(map[string]string{"device_name": "PC-POS-01"})
		req, _ := http.NewRequest("POST", "/api/fleet/ota/trigger", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("SECURITY REGRESSION: unsigned OTA expected 503 fail-closed, got %d (%s)", w.Code, w.Body.String())
		}
	})

	pubKey := setupTestOTAKeys(t)

	t.Run("TriggerOTAUpdate accepts device_name and returns signed SHA256+ECDSA payload", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"device_name": "PC-POS-01"})
		req, _ := http.NewRequest("POST", "/api/fleet/ota/trigger", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected HTTP 200, got %d. Body: %s", w.Code, w.Body.String())
		}

		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to parse JSON response: %v", err)
		}

		if resp["status"] != "success" {
			t.Errorf("expected status 'success', got %v", resp["status"])
		}
		shaHex, _ := resp["sha256"].(string)
		sigB64, _ := resp["signature"].(string)
		ver, _ := resp["version"].(string)
		if shaHex == "" || sigB64 == "" {
			t.Fatalf("expected non-empty sha256 and ECDSA signature in response")
		}
		if err := otacrypto.VerifySignature(pubKey, shaHex, ver, sigB64); err != nil {
			t.Fatalf("ECDSA signature returned by TriggerOTAUpdate failed verification: %v", err)
		}
	})

	t.Run("TriggerOTAUpdate accepts pc_name field fallback", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"pc_name": "LINUX-AGENT-01"})
		req, _ := http.NewRequest("POST", "/api/fleet/ota/trigger", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected HTTP 200, got %d. Body: %s", w.Code, w.Body.String())
		}
	})

	t.Run("DownloadOTABinary serves binary with application/octet-stream", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/fleet/ota/download?platform=linux", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected HTTP 200, got %d. Body: %s", w.Code, w.Body.String())
		}

		ct := w.Header().Get("Content-Type")
		if ct != "application/octet-stream" {
			t.Errorf("expected Content-Type application/octet-stream, got %s", ct)
		}
	})
}

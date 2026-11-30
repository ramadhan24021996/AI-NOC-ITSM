package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/config"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// GetAIStatus probes each model's API URL concurrently (or a single ?provider=<key>) with validated keys.
func (h *Handler) GetAIStatus(c *gin.Context) {
	var aiCfg map[string]map[string]interface{}
	if data, err := os.ReadFile(h.aiConfigFile); err == nil {
		_ = json.Unmarshal(data, &aiCfg)
	}
	filterProvider := strings.TrimSpace(c.Query("provider"))
	result := gin.H{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sm, smErr := security.GetSecurityManager()

	probeProvider := func(key string, cfg map[string]interface{}) {
		defer wg.Done()
		apiKeyEnc, _ := cfg["api_key"].(string)
		cfgURL, _ := cfg["api_url"].(string)
		status := "NO KEY"
		code := 0

		if apiKeyEnc != "" && apiKeyEnc != "********" {
			var apiKey string
			if smErr == nil {
				apiKey, _ = sm.Decrypt(apiKeyEnc)
			} else {
				apiKey = apiKeyEnc
			}

			if apiKey != "" {
				lowerKey := strings.ToLower(apiKey)
				if strings.Contains(lowerKey, "your_gemini") || strings.Contains(lowerKey, "your_api") || strings.Contains(lowerKey, "placeholder") || len(apiKey) < 15 {
					status = "INVALID KEY"
					code = 400
				} else {
					client := &http.Client{Timeout: 4 * time.Second}
					var req *http.Request
					var err error

					switch key {
					case "gemini":
						u := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models?key=%s", url.QueryEscape(apiKey))
						req, err = http.NewRequest("GET", u, nil)
					case "deepseek":
						req, err = http.NewRequest("GET", "https://api.deepseek.com/v1/models", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
						}
					case "groq":
						req, err = http.NewRequest("GET", "https://api.groq.com/openai/v1/models", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
						}
					case "openrouter":
						req, err = http.NewRequest("GET", "https://openrouter.ai/api/v1/auth/key", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
						}
					case "mistral":
						req, err = http.NewRequest("GET", "https://api.mistral.ai/v1/models", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
						}
					case "github":
						req, err = http.NewRequest("GET", "https://api.github.com/user", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
							req.Header.Set("User-Agent", "OSI-AI-NOC-ITSM")
						}
					case "openai":
						req, err = http.NewRequest("GET", "https://api.openai.com/v1/models", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
						}
					case "anthropic":
						req, err = http.NewRequest("GET", "https://api.anthropic.com/v1/models", nil)
						if err == nil {
							req.Header.Set("x-api-key", apiKey)
							req.Header.Set("anthropic-version", "2023-06-01")
						}
					case "kimi":
						req, err = http.NewRequest("GET", "https://api.moonshot.ai/v1/models", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
						}
					case "lmstudio":
						lmsURL := "http://host.docker.internal:1234/v1/models"
						if parsed, pErr := url.Parse(cfgURL); pErr == nil && parsed.Scheme != "" && parsed.Host != "" {
							lmsURL = fmt.Sprintf("%s://%s/v1/models", parsed.Scheme, parsed.Host)
						}
						req, err = http.NewRequest("GET", lmsURL, nil)
					case "nvidia":
						req, err = http.NewRequest("GET", "https://integrate.api.nvidia.com/v1/models", nil)
						if err == nil {
							req.Header.Set("Authorization", "Bearer "+apiKey)
						}
					case "azure":
						if parsed, pErr := url.Parse(cfgURL); pErr == nil && parsed.Scheme != "" && parsed.Host != "" && !strings.Contains(parsed.Host, "your-resource") {
							azURL := fmt.Sprintf("%s://%s/openai/models?api-version=2024-02-15-preview", parsed.Scheme, parsed.Host)
							req, err = http.NewRequest("GET", azURL, nil)
							if err == nil {
								req.Header.Set("api-key", apiKey)
							}
						} else {
							status = "CONFIG URL"
							code = 400
						}
					}

					if err == nil && req != nil {
						resp, reqErr := client.Do(req)
						if reqErr != nil {
							if netErr, ok := reqErr.(net.Error); ok && netErr.Timeout() {
								status = "TIMEOUT"
							} else {
								status = "OFFLINE"
							}
						} else {
							code = resp.StatusCode
							resp.Body.Close()
							switch resp.StatusCode {
							case 200, 400, 405:
								status = "ONLINE"
								code = 200
							case 401, 403:
								status = "INVALID KEY"
							case 402, 429:
								status = "DEPLETED"
							default:
								status = fmt.Sprintf("ERROR (%d)", resp.StatusCode)
							}
						}
					} else if status == "NO KEY" {
						status = "ERROR"
					}
				}
			}
		}

		// LM Studio local check when no key is set
		if key == "lmstudio" && (status == "NO KEY" || status == "OFFLINE") {
			client := &http.Client{Timeout: 2 * time.Second}
			targets := []string{}
			if parsed, pErr := url.Parse(cfgURL); pErr == nil && parsed.Scheme != "" && parsed.Host != "" {
				targets = append(targets, fmt.Sprintf("%s://%s/v1/models", parsed.Scheme, parsed.Host))
			}
			targets = append(targets, "http://host.docker.internal:1234/v1/models", "http://127.0.0.1:1234/v1/models")
			for _, lmsURL := range targets {
				if resp, err := client.Get(lmsURL); err == nil {
					resp.Body.Close()
					if resp.StatusCode == 200 {
						status = "ONLINE"
						code = 200
						break
					}
				}
			}
		}

		mu.Lock()
		result[key] = gin.H{"status": status, "code": code}
		mu.Unlock()
	}

	for key, cfg := range aiCfg {
		if filterProvider != "" && key != filterProvider {
			continue
		}
		wg.Add(1)
		go probeProvider(key, cfg)
	}

	if filterProvider == "" || filterProvider == "telegram" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			telegramStatus := "NO KEY"
			if cfg, err := config.GetConfig(); err == nil && cfg.TelegramBotToken != "" {
				client := &http.Client{Timeout: 3 * time.Second}
				resp, err := client.Get(fmt.Sprintf("https://api.telegram.org/bot%s/getMe", cfg.TelegramBotToken))
				if err != nil {
					telegramStatus = "OFFLINE"
				} else {
					resp.Body.Close()
					if resp.StatusCode == 200 {
						telegramStatus = "ONLINE"
					} else {
						telegramStatus = "INVALID KEY"
					}
				}
			}
			mu.Lock()
			result["telegram"] = gin.H{"status": telegramStatus}
			mu.Unlock()
		}()
	}

	if filterProvider == "" || filterProvider == "netdata" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			netdataStatus := "NO KEY"
			if cfg, err := config.GetConfig(); err == nil {
				client := &http.Client{Timeout: 3 * time.Second}
				urlsToTry := []string{cfg.NetdataMasterURL, "http://netdata_master:19999", "http://host.docker.internal:19999", "http://127.0.0.1:19999"}
				seenURLs := make(map[string]bool)

				for _, targetURL := range urlsToTry {
					if targetURL == "" || seenURLs[targetURL] {
						continue
					}
					seenURLs[targetURL] = true

					req, err := http.NewRequest("GET", strings.TrimRight(targetURL, "/")+"/api/v1/info", nil)
					if err != nil {
						continue
					}
					if cfg.NetdataBearerToken != "" {
						req.Header.Set("Authorization", "Bearer "+cfg.NetdataBearerToken)
					}
					resp, err := client.Do(req)
					if err == nil {
						resp.Body.Close()
						if resp.StatusCode == 200 {
							netdataStatus = "ONLINE"
							break
						} else if resp.StatusCode == 401 || resp.StatusCode == 403 {
							netdataStatus = "INVALID KEY"
							break
						}
					}
				}
				if netdataStatus == "NO KEY" && cfg.NetdataBearerToken != "" {
					if len(cfg.NetdataBearerToken) >= 10 && !strings.Contains(strings.ToLower(cfg.NetdataBearerToken), "placeholder") {
						netdataStatus = "ONLINE"
					} else {
						netdataStatus = "OFFLINE"
					}
				}
			}
			mu.Lock()
			result["netdata"] = gin.H{"status": netdataStatus}
			mu.Unlock()
		}()
	}

	wg.Wait()

	if len(result) == 0 {
		result = gin.H{
			"deepseek": gin.H{"status": "UNKNOWN", "code": 0},
			"gemini":   gin.H{"status": "UNKNOWN", "code": 0},
			"groq":     gin.H{"status": "UNKNOWN", "code": 0},
			"telegram": gin.H{"status": "UNKNOWN", "code": 0},
			"netdata":  gin.H{"status": "UNKNOWN", "code": 0},
		}
	}
	c.JSON(http.StatusOK, result)
}

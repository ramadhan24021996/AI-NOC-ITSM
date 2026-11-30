package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"os"
	"strings"
	"time"
)

func getN8NBaseURL() string {
	if envURL := os.Getenv("N8N_URL"); envURL != "" {
		return strings.TrimRight(envURL, "/")
	}
	if host := os.Getenv("N8N_HOST"); host != "" {
		return fmt.Sprintf("http://%s:5678", host)
	}
	candidates := []string{
		"http://n8n:5678",
		"http://n8n_workflow_engine:5678",
		"http://localhost:5678",
	}
	client := &http.Client{Timeout: 1 * time.Second}
	for _, target := range candidates {
		resp, err := client.Get(target + "/healthz")
		if err == nil {
			resp.Body.Close()
			return target
		}
	}
	return "http://n8n:5678"
}

func (h *Handler) GetN8NHealth(c *gin.Context) {
	n8nURL := getN8NBaseURL()
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(n8nURL + "/healthz")
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":    "OFFLINE",
			"engine":    "n8n Workflow Automation Engine",
			"error":     err.Error(),
			"url":       n8nURL,
			"timestamp": time.Now().Format(time.RFC3339),
		})
		return
	}
	defer resp.Body.Close()
	var n8nData map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&n8nData)

	c.JSON(http.StatusOK, gin.H{
		"status":    "ONLINE",
		"engine":    "n8n Workflow Automation Engine",
		"http_code": resp.StatusCode,
		"url":       n8nURL,
		"n8n_raw":   n8nData,
		"timestamp": time.Now().Format(time.RFC3339),
	})
}

func (h *Handler) TriggerN8NWorkflow(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "execute_remediation", "access_config") {
		return
	}
	var body map[string]interface{}
	_ = c.ShouldBindJSON(&body)

	correlationID := fmt.Sprintf("corr_n8n_%d", time.Now().UnixNano())
	payloadBytes, _ := json.Marshal(body)

	n8nURL := getN8NBaseURL()
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("POST", n8nURL+"/webhook/incident-trigger", strings.NewReader(string(payloadBytes)))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":         "FAILED",
			"error":          err.Error(),
			"correlation_id": correlationID,
			"timestamp":      time.Now().Format(time.RFC3339),
		})
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Correlation-ID", correlationID)
	req.Header.Set("X-N8N-WEBHOOK-ID", "incident-trigger")
	resp, pErr := client.Do(req)
	if pErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"status":         "FAILED",
			"message":        "Failed to reach n8n webhook endpoint",
			"error":          pErr.Error(),
			"correlation_id": correlationID,
			"timestamp":      time.Now().Format(time.RFC3339),
		})
		return
	}
	defer resp.Body.Close()
	var resData map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&resData)
	c.JSON(http.StatusOK, gin.H{
		"status":         "SUCCESS",
		"message":        "n8n Live Workflow Triggered Successfully",
		"correlation_id": correlationID,
		"n8n_response":   resData,
		"http_status":    resp.StatusCode,
		"timestamp":      time.Now().Format(time.RFC3339),
	})
}

func (h *Handler) TriggerN8NVaultSyncV41(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "execute_remediation", "access_config") {
		return
	}
	var body map[string]interface{}
	_ = c.ShouldBindJSON(&body)

	correlationID := fmt.Sprintf("corr_sync_%d", time.Now().UnixNano())
	payloadBytes, _ := json.Marshal(body)

	n8nURL := getN8NBaseURL()
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("POST", n8nURL+"/webhook/obsidian-sync", strings.NewReader(string(payloadBytes)))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":         "FAILED",
			"error":          err.Error(),
			"correlation_id": correlationID,
			"timestamp":      time.Now().Format(time.RFC3339),
		})
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Correlation-ID", correlationID)
	resp, pErr := client.Do(req)
	if pErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"status":         "FAILED",
			"message":        "Failed to reach n8n Obsidian sync webhook endpoint",
			"error":          pErr.Error(),
			"correlation_id": correlationID,
			"timestamp":      time.Now().Format(time.RFC3339),
		})
		return
	}
	defer resp.Body.Close()
	var resData map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&resData)
	c.JSON(http.StatusOK, gin.H{
		"status":         "SUCCESS",
		"message":        "n8n Workflow v4.1 (Obsidian Vault Sync) Triggered Successfully",
		"correlation_id": correlationID,
		"workflow":       "v4.1",
		"n8n_response":   resData,
		"timestamp":      time.Now().Format(time.RFC3339),
	})
}

func (h *Handler) PublishPostMortemV42(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "execute_remediation", "access_config") {
		return
	}
	var body map[string]interface{}
	_ = c.ShouldBindJSON(&body)

	correlationID := fmt.Sprintf("corr_pm_%d", time.Now().UnixNano())
	payloadBytes, _ := json.Marshal(body)

	n8nURL := getN8NBaseURL()
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("POST", n8nURL+"/webhook/publish-postmortem", strings.NewReader(string(payloadBytes)))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":         "FAILED",
			"error":          err.Error(),
			"correlation_id": correlationID,
			"timestamp":      time.Now().Format(time.RFC3339),
		})
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Correlation-ID", correlationID)
	resp, pErr := client.Do(req)
	if pErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"status":         "FAILED",
			"message":        "Failed to reach n8n post-mortem publisher webhook endpoint",
			"error":          pErr.Error(),
			"correlation_id": correlationID,
			"timestamp":      time.Now().Format(time.RFC3339),
		})
		return
	}
	defer resp.Body.Close()
	var resData map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&resData)
	c.JSON(http.StatusOK, gin.H{
		"status":         "SUCCESS",
		"message":        "n8n Workflow v4.2 (Auto Post-Mortem Publisher) Triggered Successfully",
		"correlation_id": correlationID,
		"workflow":       "v4.2",
		"n8n_response":   resData,
		"timestamp":      time.Now().Format(time.RFC3339),
	})
}

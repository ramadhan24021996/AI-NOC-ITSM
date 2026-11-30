package security

import (
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"sync"
	"time"
)

// WrapHTTPHandler applies WAF and Security Headers to a standard http.Handler
func WrapHTTPHandler(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Basic WAF
		badPatterns := []string{
			"union select", "select * from", "insert into", "delete from", "drop table",
			"' or 1=1", "\" or 1=1", "' or '1'='1", "\" or \"1\"=\"1",
			"../", "..\\", "/etc/passwd", "boot.ini",
		}
		path := strings.ToLower(r.URL.Path)
		for _, p := range badPatterns {
			if strings.Contains(path, p) {
				http.Error(w, "Security violation: Malicious payload detected", http.StatusBadRequest)
				return
			}
		}
		for _, val := range r.URL.Query() {
			for _, v := range val {
				vLower := strings.ToLower(v)
				for _, p := range badPatterns {
					if strings.Contains(vLower, p) {
						http.Error(w, "Security violation: Malicious payload detected", http.StatusBadRequest)
						return
					}
				}
			}
		}

		// Security Headers
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none';")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")

		handler.ServeHTTP(w, r)
	})
}

// IPRateLimiter manages request rates per IP address (Fase 14 API Rate Protection)
type IPRateLimiter struct {
	ips map[string]int
	mu  sync.Mutex
}

func NewIPRateLimiter() *IPRateLimiter {
	return &IPRateLimiter{ips: make(map[string]int)}
}

func (rl *IPRateLimiter) Limit() gin.HandlerFunc {
	// Clean map periodically in background
	go func() {
		for {
			time.Sleep(1 * time.Minute)
			rl.mu.Lock()
			rl.ips = make(map[string]int)
			rl.mu.Unlock()
		}
	}()

	return func(c *gin.Context) {
		ip := c.ClientIP()
		rl.mu.Lock()
		rl.ips[ip]++
		count := rl.ips[ip]
		rl.mu.Unlock()

		if count > 100000 { // Max 100000 requests per minute to avoid accidental UI blocks
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many requests", "message": "Rate limit exceeded"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// Gap 4 / L2: Global Connection Limit Guard to prevent DoS TCP overload
type ConnectionLimiter struct {
	sem chan struct{}
}

func NewConnectionLimiter(maxConns int) *ConnectionLimiter {
	return &ConnectionLimiter{
		sem: make(chan struct{}, maxConns),
	}
}

func (cl *ConnectionLimiter) Acquire() bool {
	select {
	case cl.sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (cl *ConnectionLimiter) Release() {
	select {
	case <-cl.sem:
	default:
	}
}

// SimpleCircuitBreaker tracks downstream failures and opens on threshold breach
type SimpleCircuitBreaker struct {
	mu              sync.Mutex
	failures        int
	threshold       int
	state           string // "CLOSED", "OPEN", "HALF_OPEN"
	lastStateChange time.Time
	cooldown        time.Duration
}

func NewSimpleCircuitBreaker(threshold int, cooldown time.Duration) *SimpleCircuitBreaker {
	return &SimpleCircuitBreaker{
		threshold:       threshold,
		cooldown:        cooldown,
		state:           "CLOSED",
		lastStateChange: time.Now(),
	}
}

func (cb *SimpleCircuitBreaker) Execute(req func() error) error {
	cb.mu.Lock()
	if cb.state == "OPEN" {
		if time.Since(cb.lastStateChange) > cb.cooldown {
			cb.state = "HALF_OPEN"
		} else {
			cb.mu.Unlock()
			return errors.New("503 Circuit Breaker is OPEN: downstream service unavailable")
		}
	}
	cb.mu.Unlock()

	err := req()

	cb.mu.Lock()
	defer cb.mu.Unlock()
	if err != nil {
		cb.failures++
		if cb.failures >= cb.threshold {
			cb.state = "OPEN"
			cb.lastStateChange = time.Now()
		}
		return err
	}

	if cb.state == "HALF_OPEN" {
		cb.state = "CLOSED"
		cb.failures = 0
	}
	return nil
}

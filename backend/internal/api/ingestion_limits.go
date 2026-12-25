package api

import (
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type ingestionBucket struct {
	tokens  float64
	updated time.Time
}
type ingestionBudget struct {
	mu          sync.Mutex
	entries     map[string]ingestionBucket
	rate, burst float64
	capacity    int
	swept       time.Time
}

func newIngestionBudget(rate, burst float64, capacity int) *ingestionBudget {
	return &ingestionBudget{entries: make(map[string]ingestionBucket), rate: rate, burst: burst, capacity: capacity}
}
func (b *ingestionBudget) allow(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if now.Sub(b.swept) >= time.Minute {
		for k, v := range b.entries {
			if now.Sub(v.updated) > 10*time.Minute {
				delete(b.entries, k)
			}
		}
		b.swept = now
	}
	value, exists := b.entries[key]
	if !exists {
		if len(b.entries) >= b.capacity {
			return false
		}
		value = ingestionBucket{tokens: b.burst, updated: now}
	}
	value.tokens = min(b.burst, value.tokens+now.Sub(value.updated).Seconds()*b.rate)
	value.updated = now
	allowed := value.tokens >= 1
	if allowed {
		value.tokens--
	}
	b.entries[key] = value
	return allowed
}
func ingestionGate(concurrency int, globalRate, globalBurst, sourceRate, sourceBurst float64) gin.HandlerFunc {
	slots := make(chan struct{}, concurrency)
	global := newIngestionBudget(globalRate, globalBurst, 1)
	sources := newIngestionBudget(sourceRate, sourceBurst, 4096)
	return func(c *gin.Context) {
		reject := func() {
			c.Header("Retry-After", "5")
			c.AbortWithStatusJSON(429, gin.H{"error": "İstek kotası aşıldı; kısa bir süre sonra yeniden deneyin"})
		}
		if !global.allow("all") || !sources.allow(c.ClientIP()) {
			reject()
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			reject()
			return
		}
		c.Next()
	}
}

// Allow normal 15-second telemetry plus bounded upgrade/shutdown bursts.
var deviceReportBudget = newIngestionBudget(0.2, 6, 16384)

func allowDeviceReport(c *gin.Context, id int) bool {
	if deviceReportBudget.allow(strconv.Itoa(id)) {
		return true
	}
	c.Header("Retry-After", "5")
	c.JSON(429, gin.H{"error": "Ajan rapor kotası aşıldı"})
	return false
}

package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestIngestionBudget(t *testing.T) {
	b := newIngestionBudget(1, 2, 2)
	if !b.allow("a") || !b.allow("a") || b.allow("a") {
		t.Fatal("burst not enforced")
	}
	if !b.allow("b") || b.allow("c") {
		t.Fatal("source isolation or capacity not enforced")
	}
	b.entries["a"] = ingestionBucket{tokens: 0, updated: time.Now().Add(-1500 * time.Millisecond)}
	if !b.allow("a") || b.allow("a") {
		t.Fatal("refill rate")
	}
	b.entries["b"] = ingestionBucket{updated: time.Now().Add(-time.Hour)}
	b.swept = time.Time{}
	if !b.allow("c") {
		t.Fatal("idle source kept its slot")
	}
}

func TestIngestionGateBoundsConcurrency(t *testing.T) {
	gin.SetMode(gin.TestMode)
	entered, release := make(chan bool), make(chan bool)
	r := gin.New()
	r.POST("/", ingestionGate(1, 100, 100, 100, 100), func(c *gin.Context) {
		entered <- true
		<-release
		c.Status(http.StatusOK)
	})
	post := func() int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
		return w.Code
	}
	first := make(chan int)
	go func() { first <- post() }()
	<-entered
	if code := post(); code != http.StatusTooManyRequests {
		t.Fatalf("second concurrent request: %d", code)
	}
	release <- true
	if code := <-first; code != http.StatusOK {
		t.Fatalf("first request: %d", code)
	}
}

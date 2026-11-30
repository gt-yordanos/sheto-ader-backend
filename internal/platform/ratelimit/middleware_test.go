package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/shetoader/backend/internal/platform/middleware"
)

func TestInMemoryAllowsBurstThenLimits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(
		middleware.RequestID(),
		Middleware(NewInMemory(2, time.Minute), func(*gin.Context) string { return "user-1" }),
	)
	router.GET("/test", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	for request := 0; request < 2; request++ {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/test", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", recorder.Code)
		}
	}

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/test", nil))
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", recorder.Code)
	}
	if recorder.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header")
	}
}

func TestHealthIsExempt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	limiter := NewInMemory(1, time.Minute)
	router.Use(Middleware(limiter, func(*gin.Context) string { return "ip" }))
	router.GET("/healthz", func(c *gin.Context) { c.Status(http.StatusOK) })

	for request := 0; request < 3; request++ {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", recorder.Code)
		}
	}
}

package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestAccountRateLimitSeparatesAccounts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.Query("account") == "2" {
			c.Set("accountID", uint(2))
		} else {
			c.Set("accountID", uint(1))
		}
	})
	router.Use(AccountRateLimitMiddleware(1, time.Minute))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	do := func(account string) int {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/?account="+account, nil)
		router.ServeHTTP(recorder, request)
		return recorder.Code
	}

	if code := do("1"); code != http.StatusOK {
		t.Fatalf("first request = %d, want 200", code)
	}
	if code := do("1"); code != http.StatusTooManyRequests {
		t.Fatalf("second request = %d, want 429", code)
	}
	if code := do("2"); code != http.StatusOK {
		t.Fatalf("other account = %d, want 200", code)
	}
}

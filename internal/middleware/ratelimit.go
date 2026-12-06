package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type clientHits struct {
	count     int
	expiresAt time.Time
}

// RateLimitMiddleware limits each IP to `maxRequests` per `window`.
func RateLimitMiddleware(maxRequests int, window time.Duration) gin.HandlerFunc {
	var mu sync.Mutex
	clients := make(map[string]*clientHits)

	return func(c *gin.Context) {
		ip := c.ClientIP()
		now := time.Now()

		mu.Lock()
		if len(clients) > 100 {
			for k, v := range clients {
				if now.After(v.expiresAt) {
					delete(clients, k)
				}
			}
		}

		entry, exists := clients[ip]
		if !exists || now.After(entry.expiresAt) {
			clients[ip] = &clientHits{
				count: 1,
				expiresAt: now.Add(window),
			}
			mu.Unlock()
			c.Next()
			return
		}

		if entry.count >= maxRequests {
			mu.Unlock()
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": gin.H{
					"code": "rate_limit_exceeded",
					"message": "too many requests, please try again later",
				},
			})
			return
		}

		entry.count++
		mu.Unlock()
		c.Next()
	}
}
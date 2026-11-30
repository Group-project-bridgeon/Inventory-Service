package security

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const identityKey = "inventory.verifiedIdentity"

func Identity(c *gin.Context) (*Claims, bool) {
	value, exists := c.Get(identityKey)
	claims, ok := value.(*Claims)
	return claims, exists && ok && claims != nil
}

// Protect denies unlisted routes. Only the two exact GET probe routes are public.
// Policy keys use Gin route templates, not untrusted URL or proxy headers.
// Explicit alternatives apply only at the route boundary; the workflow then
// enforces its exact direction permission. Other routes keep all-of semantics.
func Protect(verifier *Verifier, policy map[string][]string, alternatives ...map[string]bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet && (c.FullPath() == "/health" || c.FullPath() == "/ready") {
			c.Next()
			return
		}
		headers := c.Request.Header.Values("Authorization")
		if len(headers) == 0 {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authorization header is required"})
			return
		}
		if len(headers) > 1 {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authorization header must be in Bearer {token} format"})
			return
		}
		authHeader := strings.TrimSpace(headers[0])
		if authHeader == "" {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authorization header is required"})
			return
		}
		parts := strings.Fields(authHeader)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authorization header must be in Bearer {token} format"})
			return
		}
		tokenString := strings.TrimSpace(parts[1])
		if tokenString == "" {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token is missing"})
			return
		}
		if verifier == nil {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "jwt verifier is not configured"})
			return
		}
		claims, err := verifier.Verify(tokenString)
		if err != nil {
			c.Header("WWW-Authenticate", "Bearer")
			if errors.Is(err, ErrExpiredToken) {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token has expired"})
				return
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or malformed token"})
			return
		}
		c.Set(identityKey, claims)
		required := policy[c.Request.Method+" "+c.FullPath()]
		if len(required) == 0 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "permission denied"})
			return
		}
		anyOf := len(alternatives) == 1 && alternatives[0][c.Request.Method+" "+c.FullPath()]
		matched := false
		for _, permission := range required {
			found := false
			for _, grant := range claims.Permissions {
				if grant == permission {
					found = true
					break
				}
			}
			matched = matched || found
			if !found && !anyOf {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "permission denied"})
				return
			}
		}
		if !matched {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "permission denied"})
			return
		}
		c.Next()
	}
}

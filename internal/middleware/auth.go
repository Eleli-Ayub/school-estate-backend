package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"gorm.io/gorm"
)

const (
	CtxClaimsKey     = "auth_claims"
	CtxSessionKey    = "auth_session"
	CtxTenantDBKey   = "tenant_db"
	CtxTenantOrgKey  = "tenant_org"
)

// RequireAuth verifies:
// 1. Valid JWT signature and expiry
// 2. Active backend UserSession (not revoked, not expired, matching JTI)
// 3. Matching Device Fingerprint (copied JWT used from another device is rejected immediately!)
// 4. Web-only enforcement for privileged roles
func RequireAuth(masterDB *gorm.DB, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
			return
		}
		tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		claims, err := security.ParseAccessToken(cfg.JWTSecret, tokenStr)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}

		sessionID, err := uuid.Parse(claims.SessionID)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "malformed session id"})
			return
		}

		var session models.UserSession
		if err := masterDB.First(&session, "id = ?", sessionID).Error; err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "session not found"})
			return
		}

		now := time.Now().UTC()
		if session.RevokedAt != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "session has been revoked; please log in again"})
			return
		}
		if now.After(session.ExpiresAt) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "session expired; please re-authenticate"})
			return
		}
		if session.TokenJTI != claims.ID {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token has been superseded or rotated"})
			return
		}

		// Anti-JWT-theft check: enforce strict device binding!
		reqFP := security.ComputeDeviceFingerprint(c.Request)
		if session.DeviceFingerprint != reqFP || claims.DeviceFingerprint != reqFP {
			// Log security alert in audit logs!
			LogAuditEvent(masterDB, c, claims.OrganizationID, "", claims.UserID, claims.Email, claims.Role,
				"SECURITY_DEVICE_MISMATCH_BLOCKED", "session", session.ID.String(), http.StatusUnauthorized,
				`{"reason":"JWT presented from a different device fingerprint than the registered session"}`)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "device mismatch detected: this token is bound to another device and cannot be reused here",
				"code":  "DEVICE_BINDING_VIOLATION",
			})
			return
		}

		// Privileged roles cannot use mobile client type
		if models.IsPrivilegedWebOnlyRole(claims.Role) && claims.ClientType == "mobile" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "administrative roles are restricted to web access only"})
			return
		}

		// Update last activity timestamp asynchronously
		masterDB.Model(&session).Update("last_activity_at", now)

		c.Set(CtxClaimsKey, claims)
		c.Set(CtxSessionKey, &session)
		c.Next()
	}
}

func GetClaims(c *gin.Context) *security.JWTClaims {
	if v, ok := c.Get(CtxClaimsKey); ok {
		if claims, ok := v.(*security.JWTClaims); ok {
			return claims
		}
	}
	return nil
}

// RequireRoles restricts access to users having one of the listed roles.
func RequireRoles(allowed ...string) gin.HandlerFunc {
	roleSet := make(map[string]bool, len(allowed))
	for _, r := range allowed {
		roleSet[r] = true
	}
	return func(c *gin.Context) {
		claims := GetClaims(c)
		if claims == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		if claims.Role != models.RoleSuperAdmin && !roleSet[claims.Role] {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error":         "insufficient permissions for this operation",
				"required_role": allowed,
				"your_role":     claims.Role,
			})
			return
		}
		c.Next()
	}
}

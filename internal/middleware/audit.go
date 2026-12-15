package middleware

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"gorm.io/gorm"
)

// AuditMiddleware records EVERY system interaction (logins, searches, student views, exam entries,
// finance approvals, imports, exports, back-office mutations) with who, when, IP/location, device, and org.
func AuditMiddleware(masterDB *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Skip healthcheck noise
		if c.Request.URL.Path == "/health" || c.Request.URL.Path == "/api/v1/health" {
			c.Next()
			return
		}

		c.Next()

		claims := GetClaims(c)
		org := GetTenantOrg(c)

		var orgID *uuid.UUID
		orgName := ""
		if org != nil {
			id := org.ID
			orgID = &id
			orgName = org.Name
		} else if claims != nil && claims.OrganizationID != "" {
			if parsed, err := uuid.Parse(claims.OrganizationID); err == nil {
				orgID = &parsed
			}
		}

		var userID *uuid.UUID
		userEmail := "anonymous"
		userRole := "GUEST"
		if claims != nil {
			if parsed, err := uuid.Parse(claims.UserID); err == nil {
				userID = &parsed
			}
			userEmail = claims.Email
			userRole = claims.Role
		}

		action := deriveActionName(c.Request.Method, c.FullPath(), c.Request.URL.Path, c.Request.URL.RawQuery)
		resourceType := deriveResourceType(c.Request.URL.Path)

		entry := models.AuditLog{
			OrganizationID: orgID,
			OrgName:        orgName,
			UserID:         userID,
			UserEmail:      userEmail,
			UserRole:       userRole,
			Action:         action,
			ResourceType:   resourceType,
			ResourceID:     c.Param("id"),
			HTTPMethod:     c.Request.Method,
			Path:           c.Request.URL.Path,
			QueryParams:    c.Request.URL.RawQuery,
			StatusCode:     c.Writer.Status(),
			IPAddress:      security.ExtractClientIP(c.Request),
			GeoLocation:    security.ExtractGeoLocation(c.Request),
			DeviceInfo:     security.ExtractDeviceName(c.Request),
		}
		_ = masterDB.Create(&entry).Error
	}
}

func LogAuditEvent(masterDB *gorm.DB, c *gin.Context, orgIDStr, orgName, userIDStr, email, role, action, resourceType, resourceID string, status int, detailsJSON string) {
	var orgID *uuid.UUID
	if parsed, err := uuid.Parse(orgIDStr); err == nil {
		orgID = &parsed
	}
	var userID *uuid.UUID
	if parsed, err := uuid.Parse(userIDStr); err == nil {
		userID = &parsed
	}
	entry := models.AuditLog{
		OrganizationID: orgID,
		OrgName:        orgName,
		UserID:         userID,
		UserEmail:      email,
		UserRole:       role,
		Action:         action,
		ResourceType:   resourceType,
		ResourceID:     resourceID,
		HTTPMethod:     c.Request.Method,
		Path:           c.Request.URL.Path,
		QueryParams:    c.Request.URL.RawQuery,
		StatusCode:     status,
		IPAddress:      security.ExtractClientIP(c.Request),
		GeoLocation:    security.ExtractGeoLocation(c.Request),
		DeviceInfo:     security.ExtractDeviceName(c.Request),
		DetailsJSON:    detailsJSON,
	}
	_ = masterDB.Create(&entry).Error
}

func deriveActionName(method, fullPath, rawPath, query string) string {
	p := strings.ToLower(rawPath)
	switch {
	case strings.Contains(p, "/auth/login"):
		return "AUTH_LOGIN"
	case strings.Contains(p, "/auth/logout"):
		return "AUTH_LOGOUT"
	case strings.Contains(p, "/auth/switch-role"):
		return "AUTH_SWITCH_ROLE"
	case strings.Contains(p, "/auth/refresh"):
		return "AUTH_REFRESH_TOKEN"
	case strings.Contains(p, "/students") && method == "GET" && strings.Contains(query, "q="):
		return "SEARCH_STUDENTS"
	case strings.Contains(p, "/exams/results") && method == "POST":
		return "ENTER_EXAM_RESULT"
	case strings.Contains(p, "/approvals") && strings.Contains(p, "/decide"):
		return "FINANCE_APPROVAL_DECISION"
	case strings.Contains(p, "/imports/"):
		return "DATA_IMPORT"
	case strings.Contains(p, "/exports/"):
		return "DATA_EXPORT"
	case strings.Contains(p, "/branding"):
		return "UPDATE_BRANDING"
	}
	target := fullPath
	if target == "" {
		target = rawPath
	}
	return fmt.Sprintf("%s %s", method, target)
}

func deriveResourceType(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 3 {
		return parts[2]
	}
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return "system"
}

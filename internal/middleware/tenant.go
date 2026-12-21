package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/database"
	"github.com/school-estate/school-estate-backend/internal/models"
	"gorm.io/gorm"
)

// ResolveTenant attaches the tenant's dedicated GORM DB connection and Organization metadata
// using either the authenticated JWT's organization_id OR the request subdomain (Host / X-Tenant-Subdomain).
func ResolveTenant(tm *database.TenantManager, baseDomain string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := GetClaims(c)
		var orgID uuid.UUID

		if claims != nil && claims.Role == models.RoleSuperAdmin {
			// Platform Owner Back Office selects any school via X-Organization-ID header or ?organization_id= query param
			orgHdr := strings.TrimSpace(c.GetHeader("X-Organization-ID"))
			if orgHdr == "" {
				orgHdr = strings.TrimSpace(c.Query("organization_id"))
			}
			if orgHdr != "" {
				parsed, err := uuid.Parse(orgHdr)
				if err != nil {
					c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid X-Organization-ID header"})
					return
				}
				orgID = parsed
			} else {
				var firstOrg models.Organization
				if err := tm.MasterDB().Order("created_at ASC").First(&firstOrg).Error; err != nil {
					c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "no school organizations found"})
					return
				}
				orgID = firstOrg.ID
			}
			tenantDB, org, err := tm.GetTenantDBEvenIfSuspended(orgID)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.Set(CtxTenantDBKey, tenantDB)
			c.Set(CtxTenantOrgKey, org)
			c.Next()
			return
		}

		if claims != nil && claims.OrganizationID != "" {
			parsed, err := uuid.Parse(claims.OrganizationID)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid organization id in token"})
				return
			}
			orgID = parsed
		} else {
			sub := ExtractSubdomain(c.Request, baseDomain)
			if sub == "" {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "unable to determine school tenant"})
				return
			}
			var org models.Organization
			if err := tm.MasterDB().Where("subdomain = ?", sub).First(&org).Error; err != nil {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "school organization not found for subdomain " + sub})
				return
			}
			orgID = org.ID
		}

		// If a subdomain header or host is ALSO provided on an authenticated tenant request, verify isolation!
		if claims != nil && claims.Role != models.RoleSuperAdmin {
			reqSub := ExtractSubdomain(c.Request, baseDomain)
			if reqSub != "" && claims.Subdomain != "" && !strings.EqualFold(reqSub, claims.Subdomain) &&
				reqSub != "api" && reqSub != "www" && reqSub != "app" && reqSub != "admin" &&
				reqSub != "school" && reqSub != "school-admin" && reqSub != "school-api" {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"error": "cross-tenant subdomain access denied: token belongs to " + claims.Subdomain,
				})
				return
			}
		}

		tenantDB, org, err := tm.GetTenantDB(orgID)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}

		c.Set(CtxTenantDBKey, tenantDB)
		c.Set(CtxTenantOrgKey, org)
		c.Next()
	}
}

func GetTenantDB(c *gin.Context) *gorm.DB {
	if v, ok := c.Get(CtxTenantDBKey); ok {
		if db, ok := v.(*gorm.DB); ok {
			return db
		}
	}
	return nil
}

func GetTenantOrg(c *gin.Context) *models.Organization {
	if v, ok := c.Get(CtxTenantOrgKey); ok {
		if org, ok := v.(*models.Organization); ok {
			return org
		}
	}
	return nil
}

// ExtractSubdomain extracts `schoola` from `schoola.liliayu.com`, `schoola.localhost:8080`, or `X-Tenant-Subdomain`.
func ExtractSubdomain(r *http.Request, baseDomain string) string {
	if hdr := strings.TrimSpace(strings.ToLower(r.Header.Get("X-Tenant-Subdomain"))); hdr != "" {
		return hdr
	}
	host := strings.ToLower(r.Host)
	if idx := strings.Index(host, ":"); idx != -1 {
		host = host[:idx]
	}
	if host == "" || host == "localhost" || host == "127.0.0.1" || host == strings.ToLower(baseDomain) {
		return ""
	}
	// Match `<subdomain>.<baseDomain>`
	suffix := "." + strings.ToLower(baseDomain)
	if strings.HasSuffix(host, suffix) {
		sub := strings.TrimSuffix(host, suffix)
		if sub != "" && !strings.Contains(sub, ".") {
			return sub
		}
	}
	// Also match `<subdomain>.localhost` for local Docker testing!
	if strings.HasSuffix(host, ".localhost") {
		sub := strings.TrimSuffix(host, ".localhost")
		if sub != "" && !strings.Contains(sub, ".") {
			return sub
		}
	}
	parts := strings.Split(host, ".")
	if len(parts) >= 3 {
		return parts[0]
	}
	return ""
}

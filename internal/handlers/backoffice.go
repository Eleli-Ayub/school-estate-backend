package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/database"
	"github.com/school-estate/school-estate-backend/internal/middleware"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"github.com/school-estate/school-estate-backend/internal/services"
)

type BackOfficeHandler struct {
	tm       *database.TenantManager
	cfg      *config.Config
	nginxSvc *services.NginxService
	emailSvc *services.EmailService
}

func NewBackOfficeHandler(tm *database.TenantManager, cfg *config.Config, nginxSvc *services.NginxService, emailSvc *services.EmailService) *BackOfficeHandler {
	return &BackOfficeHandler{tm: tm, cfg: cfg, nginxSvc: nginxSvc, emailSvc: emailSvc}
}

func (h *BackOfficeHandler) Overview(c *gin.Context) {
	db := h.tm.MasterDB()
	var totalOrgs, activeOrgs, totalUsers, activeSessions, totalAudit int64
	db.Model(&models.Organization{}).Count(&totalOrgs)
	db.Model(&models.Organization{}).Where("is_active = true").Count(&activeOrgs)
	db.Model(&models.GlobalUserIdentity{}).Count(&totalUsers)
	db.Model(&models.UserSession{}).Where("revoked_at IS NULL AND expires_at > ?", time.Now().UTC()).Count(&activeSessions)
	db.Model(&models.AuditLog{}).Count(&totalAudit)

	var orgs []models.Organization
	db.Preload("Branding").Order("created_at DESC").Find(&orgs)
	for i := range orgs {
		orgs[i].DatabaseURLSet = orgs[i].DatabaseURL != ""
	}

	c.JSON(http.StatusOK, gin.H{
		"stats": gin.H{
			"total_schools":     totalOrgs,
			"active_schools":    activeOrgs,
			"suspended_schools": totalOrgs - activeOrgs,
			"total_users":       totalUsers,
			"active_sessions":   activeSessions,
			"total_audit_logs":  totalAudit,
		},
		"organizations": orgs,
		"base_domain":   h.cfg.BaseDomain,
	})
}

func (h *BackOfficeHandler) ListOrganizations(c *gin.Context) {
	var orgs []models.Organization
	h.tm.MasterDB().Preload("Branding").Preload("EmailConfig").Order("created_at DESC").Find(&orgs)
	for i := range orgs {
		orgs[i].DatabaseURLSet = orgs[i].DatabaseURL != ""
	}
	c.JSON(http.StatusOK, gin.H{"organizations": orgs})
}

type onboardSchoolRequest struct {
	Name          string `json:"name" binding:"required"`
	Code          string `json:"code" binding:"required"`
	Subdomain     string `json:"subdomain" binding:"required"`
	CustomDomain  string `json:"custom_domain"`
	AddDomain     bool   `json:"add_domain"`
	DBMode        string `json:"db_mode"` // "hosted" | "external"
	DatabaseURL   string `json:"database_url"`
	ContactEmail  string `json:"contact_email" binding:"required,email"`
	ContactPhone  string `json:"contact_phone"`
	Address       string `json:"address"`
	AdminFullName string `json:"admin_full_name" binding:"required"`
	AdminEmail    string `json:"admin_email" binding:"required,email"`
	AdminPhone    string `json:"admin_phone" binding:"required"`
	AdminPassword string `json:"admin_password" binding:"required,min=8"`
	Catchphrase   string `json:"catchphrase"`
	Tagline       string `json:"tagline"`
	PrimaryColor  string `json:"primary_color"`
}

// OnboardOrganization provisions a new school (hosted DB OR external BYO-DB URL), writes Nginx subdomain config,
// and creates the school's top-level Managing Director / Principal admin account.
func (h *BackOfficeHandler) OnboardOrganization(c *gin.Context) {
	var req onboardSchoolRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	sub := strings.ToLower(strings.TrimSpace(req.Subdomain))
	dbMode := strings.ToLower(strings.TrimSpace(req.DBMode))
	if dbMode != "external" {
		dbMode = "hosted"
	}
	if dbMode == "external" && strings.TrimSpace(req.DatabaseURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "database_url is required when db_mode is external"})
		return
	}

	org := models.Organization{
		Name:         strings.TrimSpace(req.Name),
		Code:         strings.ToUpper(strings.TrimSpace(req.Code)),
		Subdomain:    sub,
		CustomDomain: strings.TrimSpace(req.CustomDomain),
		DBMode:       dbMode,
		DatabaseURL:  strings.TrimSpace(req.DatabaseURL),
		IsActive:     true,
		ContactEmail: strings.ToLower(strings.TrimSpace(req.ContactEmail)),
		ContactPhone: strings.TrimSpace(req.ContactPhone),
		Address:      strings.TrimSpace(req.Address),
	}

	tenantDB, err := h.tm.ProvisionTenantDB(&org)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to provision tenant database: " + err.Error()})
		return
	}

	if err := h.tm.MasterDB().Create(&org).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "organization code or subdomain already exists: " + err.Error()})
		return
	}

	primaryColor := req.PrimaryColor
	if primaryColor == "" {
		primaryColor = "#1d4ed8"
	}
	branding := models.OrganizationBranding{
		OrganizationID: org.ID,
		Catchphrase:    req.Catchphrase,
		Tagline:        req.Tagline,
		PrimaryColor:   primaryColor,
		SecondaryColor: "#0f172a",
		AccentColor:    "#10b981",
		SidebarColor:   "#0f172a",
		ThemeMode:      "light",
		UpdatedBy:      middleware.GetClaims(c).Email,
	}
	h.tm.MasterDB().Create(&branding)

	emailCfg := models.OrganizationEmailConfig{
		OrganizationID: org.ID,
		Provider:       "smtp",
		SMTPHost:       h.cfg.SMTPHost,
		SMTPPort:       h.cfg.SMTPPort,
		SMTPUsername:   h.cfg.SMTPUser,
		SMTPPassword:   h.cfg.SMTPPassword,
		APIKey:         h.cfg.ResendAPIKey,
		FromEmail:      h.cfg.DefaultFromEmail(),
		FromName:       org.Name,
		UseTLS:         true,
		SMSProvider:    "none",
	}
	h.tm.MasterDB().Create(&emailCfg)

	// Create initial School Managing Director (Admin) in tenant DB & GlobalUserIdentity
	passHash, err := security.HashPassword(req.AdminPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash admin password"})
		return
	}
	adminStaff := models.Staff{
		EmployeeNo:  "ADM-001",
		FullName:    req.AdminFullName,
		Email:       strings.ToLower(strings.TrimSpace(req.AdminEmail)),
		Phone:       strings.TrimSpace(req.AdminPhone),
		StaffType:   "ADMIN",
		Role:        models.RoleAdmin,
		AdminTier:   models.AdminTierMD,
		Designation: "Managing Director",
		DateJoined:  time.Now().UTC(),
		IsActive:    true,
	}
	tenantDB.Create(&adminStaff)

	h.tm.MasterDB().Create(&models.GlobalUserIdentity{
		OrganizationID: org.ID,
		TenantUserID:   adminStaff.ID,
		Email:          adminStaff.Email,
		Phone:          adminStaff.Phone,
		FullName:       adminStaff.FullName,
		PasswordHash:   passHash,
		Role:           models.RoleAdmin,
		AdminTier:      models.AdminTierMD,
		IsActive:       true,
	})

	// Write Nginx tenant config if subdomain/domain enabled
	var nginxPath string
	if req.AddDomain || sub != "" {
		nginxPath, _ = h.nginxSvc.WriteTenantConfig(sub, org.CustomDomain)
	}

	org.Branding = &branding
	org.DatabaseURLSet = true

	if h.emailSvc != nil {
		h.emailSvc.SendAsync(&emailCfg, adminStaff.Email,
			fmt.Sprintf("[%s] Welcome to School Estate — School Onboarded", org.Name),
			fmt.Sprintf("Hello %s,\n\nYour school (%s) has been onboarded to School Estate.\n\nPortal URL: %s\nSign-in Email: %s\nRole: Managing Director (ADMIN)\nInitial Password: %s\n\nPlease sign in and change your password under Account Settings.",
				adminStaff.FullName, org.Name, h.emailSvc.WebURL(), adminStaff.Email, req.AdminPassword))
	}

	c.JSON(http.StatusCreated, gin.H{
		"message":       fmt.Sprintf("School %s onboarded successfully", org.Name),
		"organization":  org,
		"access_url":    h.emailSvc.WebURL(),
		"nginx_config":  nginxPath,
		"initial_admin": adminStaff,
	})
}

func (h *BackOfficeHandler) ToggleOrganizationStatus(c *gin.Context) {
	orgID := c.Param("id")
	var body struct {
		IsActive bool   `json:"is_active"`
		Reason   string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	updates := map[string]interface{}{
		"is_active":      body.IsActive,
		"suspend_reason": body.Reason,
	}
	if !body.IsActive {
		now := time.Now().UTC()
		updates["suspended_at"] = &now
		// Immediately revoke all active sessions for that school!
		h.tm.MasterDB().Model(&models.UserSession{}).
			Where("organization_id = ? AND revoked_at IS NULL", orgID).
			Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "organization deactivated by back office"})
	} else {
		updates["suspended_at"] = nil
	}

	h.tm.MasterDB().Model(&models.Organization{}).Where("id = ?", orgID).Updates(updates)
	if h.emailSvc != nil {
		var org models.Organization
		if h.tm.MasterDB().Preload("EmailConfig").First(&org, "id = ?", orgID).Error == nil && org.ContactEmail != "" {
			statusLabel := "SUSPENDED"
			if body.IsActive {
				statusLabel = "REACTIVATED"
			}
			h.emailSvc.SendAsync(orgEmailCfg(&org), org.ContactEmail,
				fmt.Sprintf("[%s] Organization Status: %s", org.Name, statusLabel),
				fmt.Sprintf("Your School Estate organization (%s) status has been updated to %s by the Platform Back Office.\nReason: %s\n\nPortal: %s",
					org.Name, statusLabel, body.Reason, h.emailSvc.WebURL()))
		}
	}
	c.JSON(http.StatusOK, gin.H{"message": "organization status updated", "is_active": body.IsActive})
}

func (h *BackOfficeHandler) UpdateOrganizationBranding(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return
	}
	var body models.OrganizationBranding
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	body.OrganizationID = orgID
	body.UpdatedBy = middleware.GetClaims(c).Email

	var existing models.OrganizationBranding
	if err := h.tm.MasterDB().Where("organization_id = ?", orgID).First(&existing).Error; err == nil {
		body.ID = existing.ID
		if body.CustomFlowsJSON == "" {
			body.CustomFlowsJSON = existing.CustomFlowsJSON
		}
		h.tm.MasterDB().Save(&body)
	} else {
		h.tm.MasterDB().Create(&body)
	}
	c.JSON(http.StatusOK, gin.H{"message": "organization branding updated", "branding": body})
}

// GetOrganizationFeatures returns the full feature & modification permission flag map for a school.
func (h *BackOfficeHandler) GetOrganizationFeatures(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return
	}
	var org models.Organization
	if err := h.tm.MasterDB().Preload("Branding").First(&org, "id = ?", orgID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "organization not found"})
		return
	}
	raw := ""
	if org.Branding != nil {
		raw = org.Branding.CustomFlowsJSON
	}
	c.JSON(http.StatusOK, gin.H{
		"organization_id": org.ID,
		"organization":    org.Name,
		"features":        models.ParseSchoolFeatures(raw),
	})
}

// UpdateOrganizationFeatures updates a school's module enable/disable toggles and write-permission locks.
func (h *BackOfficeHandler) UpdateOrganizationFeatures(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return
	}
	var body struct {
		Features map[string]bool `json:"features" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var branding models.OrganizationBranding
	exists := h.tm.MasterDB().Where("organization_id = ?", orgID).First(&branding).Error == nil
	merged := models.ParseSchoolFeatures(branding.CustomFlowsJSON)
	for k, v := range body.Features {
		merged[k] = v
	}
	encoded := models.MarshalSchoolFeatures(merged)

	if exists {
		branding.CustomFlowsJSON = encoded
		branding.UpdatedBy = middleware.GetClaims(c).Email
		h.tm.MasterDB().Save(&branding)
	} else {
		branding = models.OrganizationBranding{
			OrganizationID:  orgID,
			PrimaryColor:    "#ff9d01",
			SecondaryColor:  "#042954",
			AccentColor:     "#40dfcd",
			SidebarColor:    "#042954",
			ThemeMode:       "light",
			CustomFlowsJSON: encoded,
			UpdatedBy:       middleware.GetClaims(c).Email,
		}
		h.tm.MasterDB().Create(&branding)
	}

	c.JSON(http.StatusOK, gin.H{
		"message":  "school feature & permission controls updated",
		"features": merged,
		"branding": branding,
	})
}

// ListTenantEntities allows the Platform Owner to inspect EVERY entity inside ANY school
// (students, parents, staff, classes, units, departments).
func (h *BackOfficeHandler) ListTenantEntities(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return
	}
	tenantDB, org, err := h.tm.GetTenantDBEvenIfSuspended(orgID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}

	entityType := strings.ToLower(c.DefaultQuery("type", "students"))
	switch entityType {
	case "students":
		var items []models.Student
		tenantDB.Preload("ClassRoom").Order("created_at DESC").Find(&items)
		c.JSON(http.StatusOK, gin.H{"organization": org.Name, "type": entityType, "items": items})
	case "parents":
		var items []models.ParentGuardian
		tenantDB.Order("created_at DESC").Find(&items)
		c.JSON(http.StatusOK, gin.H{"organization": org.Name, "type": entityType, "items": items})
	case "staff":
		var items []models.Staff
		tenantDB.Preload("Department").Order("created_at DESC").Find(&items)
		c.JSON(http.StatusOK, gin.H{"organization": org.Name, "type": entityType, "items": items})
	case "classes":
		var items []models.ClassRoom
		tenantDB.Preload("ClassTeacher").Order("name ASC").Find(&items)
		c.JSON(http.StatusOK, gin.H{"organization": org.Name, "type": entityType, "items": items})
	case "units":
		var items []models.UnitSubject
		tenantDB.Preload("ClassRoom").Preload("Teacher").Order("code ASC").Find(&items)
		c.JSON(http.StatusOK, gin.H{"organization": org.Name, "type": entityType, "items": items})
	case "departments":
		var items []models.Department
		tenantDB.Order("name ASC").Find(&items)
		c.JSON(http.StatusOK, gin.H{"organization": org.Name, "type": entityType, "items": items})
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported entity type"})
	}
}

// ToggleTenantEntityStatus lets the Platform Owner deactivate/reactivate ANY student, parent, staff, class, unit, or department in ANY school.
func (h *BackOfficeHandler) ToggleTenantEntityStatus(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return
	}
	entityType := strings.ToLower(c.Param("type"))
	entityID := c.Param("entityId")

	var body struct {
		IsActive bool `json:"is_active"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	tenantDB, _, err := h.tm.GetTenantDBEvenIfSuspended(orgID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}

	var updateErr error
	switch entityType {
	case "students":
		updateErr = tenantDB.Model(&models.Student{}).Where("id = ?", entityID).Update("is_active", body.IsActive).Error
	case "parents":
		updateErr = tenantDB.Model(&models.ParentGuardian{}).Where("id = ?", entityID).Update("is_active", body.IsActive).Error
	case "staff":
		updateErr = tenantDB.Model(&models.Staff{}).Where("id = ?", entityID).Update("is_active", body.IsActive).Error
	case "classes":
		updateErr = tenantDB.Model(&models.ClassRoom{}).Where("id = ?", entityID).Update("is_active", body.IsActive).Error
	case "units":
		updateErr = tenantDB.Model(&models.UnitSubject{}).Where("id = ?", entityID).Update("is_active", body.IsActive).Error
	case "departments":
		updateErr = tenantDB.Model(&models.Department{}).Where("id = ?", entityID).Update("is_active", body.IsActive).Error
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported entity type"})
		return
	}
	if updateErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": updateErr.Error()})
		return
	}

	// Sync GlobalUserIdentity and revoke active sessions if deactivating a user entity
	if entityType == "students" || entityType == "parents" || entityType == "staff" {
		h.tm.MasterDB().Model(&models.GlobalUserIdentity{}).
			Where("organization_id = ? AND tenant_user_id = ?", orgID, entityID).
			Update("is_active", body.IsActive)
		if !body.IsActive {
			now := time.Now().UTC()
			h.tm.MasterDB().Model(&models.UserSession{}).
				Where("organization_id = ? AND tenant_user_id = ? AND revoked_at IS NULL", orgID, entityID).
				Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "entity deactivated by back office"})
		}
	}

	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("%s %s status updated", entityType, entityID), "is_active": body.IsActive})
}

func (h *BackOfficeHandler) GlobalAuditLogs(c *gin.Context) {
	q := h.tm.MasterDB().Model(&models.AuditLog{})
	if orgID := c.Query("organization_id"); orgID != "" {
		q = q.Where("organization_id = ?", orgID)
	}
	if role := c.Query("role"); role != "" {
		q = q.Where("user_role = ?", role)
	}
	if action := c.Query("action"); action != "" {
		q = q.Where("action ILIKE ?", "%"+action+"%")
	}
	if email := c.Query("user_email"); email != "" {
		q = q.Where("user_email ILIKE ?", "%"+email+"%")
	}

	var logs []models.AuditLog
	q.Order("created_at DESC").Limit(200).Find(&logs)
	c.JSON(http.StatusOK, gin.H{"audit_logs": logs})
}

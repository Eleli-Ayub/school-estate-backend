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

type AuthHandler struct {
	tm       *database.TenantManager
	cfg      *config.Config
	emailSvc *services.EmailService
}

func NewAuthHandler(tm *database.TenantManager, cfg *config.Config, emailSvc *services.EmailService) *AuthHandler {
	return &AuthHandler{tm: tm, cfg: cfg, emailSvc: emailSvc}
}

// PublicBranding returns branding & theme info for the subdomain hosting the unified login screen.
func (h *AuthHandler) PublicBranding(c *gin.Context) {
	sub := c.Query("subdomain")
	if sub == "" {
		sub = middleware.ExtractSubdomain(c.Request, h.cfg.BaseDomain)
	}
	if sub == "" {
		c.JSON(http.StatusOK, gin.H{
			"platform": true,
			"name":     "School Estate Cloud Platform",
			"branding": gin.H{
				"catchphrase":     "Whole-Estate School Management",
				"tagline":         "Unified Platform for Administration, Academics, Finance & Campus Operations",
				"primary_color":   "#1d4ed8",
				"secondary_color": "#0f172a",
				"accent_color":    "#10b981",
				"sidebar_color":   "#0f172a",
				"theme_mode":      "light",
			},
		})
		return
	}

	var org models.Organization
	if err := h.tm.MasterDB().Preload("Branding").Where("subdomain = ?", strings.ToLower(sub)).First(&org).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "school subdomain not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"platform":     false,
		"organization": org,
		"branding":     org.Branding,
	})
}

type loginRequest struct {
	Identifier          string `json:"identifier" binding:"required"` // Email or Phone
	Password            string `json:"password" binding:"required"`
	ClientType          string `json:"client_type"` // "web" | "mobile"
	SelectionIdentityID string `json:"selection_identity_id,omitempty"`
}

type roleChoice struct {
	IdentityID       uuid.UUID `json:"identity_id"`
	Role             string    `json:"role"`
	OrganizationID   uuid.UUID `json:"organization_id"`
	OrganizationName string    `json:"organization_name"`
	Subdomain        string    `json:"subdomain"`
	Label            string    `json:"label"`
}

// Login implements the single unified login screen across all organizations & roles.
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	identifier := strings.TrimSpace(strings.ToLower(req.Identifier))
	clientType := strings.ToLower(strings.TrimSpace(req.ClientType))
	if clientType == "" {
		clientType = strings.ToLower(strings.TrimSpace(c.GetHeader("X-Client-Type")))
	}
	if clientType != "mobile" {
		clientType = "web"
	}

	masterDB := h.tm.MasterDB()
	deviceFP := security.ComputeDeviceFingerprint(c.Request)
	ipAddr := security.ExtractClientIP(c.Request)
	geoLoc := security.ExtractGeoLocation(c.Request)
	deviceName := security.ExtractDeviceName(c.Request)

	// 1. Check Platform Owner Back Office (SuperAdmin)
	var owner models.SuperAdmin
	if err := masterDB.Where("LOWER(email) = ? OR phone = ?", identifier, req.Identifier).First(&owner).Error; err == nil {
		if !owner.IsActive || !security.CheckPassword(req.Password, owner.PasswordHash) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}
		if clientType == "mobile" {
			c.JSON(http.StatusForbidden, gin.H{"error": "back office access is restricted to web only"})
			return
		}
		// Privileged single-session only: revoke any prior active session
		now := time.Now().UTC()
		masterDB.Model(&models.UserSession{}).
			Where("user_id = ? AND revoked_at IS NULL", owner.ID).
			Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "new single-session login"})

		session := models.UserSession{
			ID:                uuid.New(),
			UserID:            owner.ID,
			TenantUserID:      owner.ID,
			Role:              models.RoleSuperAdmin,
			ClientType:        "web",
			DeviceFingerprint: deviceFP,
			DeviceName:        deviceName,
			UserAgent:         c.Request.UserAgent(),
			IPAddress:         ipAddr,
			GeoLocation:       geoLoc,
			SingleSessionOnly: true,
			LastActivityAt:    now,
		}
		pair, err := security.GenerateAccessToken(h.cfg.JWTSecret, session.ID, owner.ID, owner.ID, nil, "", owner.Email, owner.FullName, models.RoleSuperAdmin, "OWNER", "web", deviceFP, true)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to issue token"})
			return
		}
		session.TokenJTI = pair.JTI
		session.ExpiresAt = pair.ExpiresAt
		masterDB.Create(&session)

		c.JSON(http.StatusOK, gin.H{
			"requires_role_selection": false,
			"storage_mode":            "session_storage",
			"single_session_only":     true,
			"redirect_path":           "/backoffice",
			"access_token":            pair.AccessToken,
			"expires_at":              pair.ExpiresAt,
			"user": gin.H{
				"id":        owner.ID,
				"full_name": owner.FullName,
				"email":     owner.Email,
				"role":      models.RoleSuperAdmin,
			},
		})
		return
	}

	// 2. Lookup GlobalUserIdentity across organizations by Email or Phone
	var identities []models.GlobalUserIdentity
	if err := masterDB.Preload("Organization").Preload("Organization.Branding").
		Where("(LOWER(email) = ? OR phone = ?) AND is_active = true", identifier, strings.TrimSpace(req.Identifier)).
		Find(&identities).Error; err != nil || len(identities) == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials or account inactive"})
		return
	}

	// Verify password against valid identities belonging to active organizations
	var valid []models.GlobalUserIdentity
	for _, id := range identities {
		if id.Organization == nil || !id.Organization.IsActive {
			continue
		}
		if security.CheckPassword(req.Password, id.PasswordHash) {
			valid = append(valid, id)
		}
	}
	if len(valid) == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials or school suspended"})
		return
	}

	// 3. Privileged Role Priority: Admins, Finance, HoDs, Developers NEVER see a role switcher popup!
	var selected *models.GlobalUserIdentity
	for i := range valid {
		if models.IsPrivilegedWebOnlyRole(valid[i].Role) {
			selected = &valid[i]
			break
		}
	}

	// 4. Dual-Role Teacher + Parent Choice (same or different school)
	if selected == nil && len(valid) > 1 {
		if req.SelectionIdentityID != "" {
			for i := range valid {
				if valid[i].ID.String() == req.SelectionIdentityID {
					selected = &valid[i]
					break
				}
			}
		}
		if selected == nil {
			choices := make([]roleChoice, 0, len(valid))
			for _, v := range valid {
				roleLabel := "Continue as " + strings.Title(strings.ToLower(strings.ReplaceAll(v.Role, "_", " ")))
				choices = append(choices, roleChoice{
					IdentityID:       v.ID,
					Role:             v.Role,
					OrganizationID:   v.OrganizationID,
					OrganizationName: v.Organization.Name,
					Subdomain:        v.Organization.Subdomain,
					Label:            fmt.Sprintf("%s (%s)", roleLabel, v.Organization.Name),
				})
			}
			c.JSON(http.StatusOK, gin.H{
				"requires_role_selection": true,
				"message":                 "Multiple role profiles detected. Choose how you would like to continue.",
				"choices":                 choices,
			})
			return
		}
	}

	if selected == nil {
		selected = &valid[0]
	}

	// 5. Enforce Web-Only for Administrative / Finance / HoD / Developer roles
	isPrivileged := models.IsPrivilegedWebOnlyRole(selected.Role)
	if isPrivileged && clientType == "mobile" {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "administrative, finance, head of department, and developer accounts are web-only",
		})
		return
	}

	// 6. Enforce Single Active Session for Privileged roles
	now := time.Now().UTC()
	if isPrivileged {
		masterDB.Model(&models.UserSession{}).
			Where("user_id = ? AND revoked_at IS NULL", selected.ID).
			Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "single-session replacement"})
	}

	orgID := selected.OrganizationID
	session := models.UserSession{
		ID:                uuid.New(),
		UserID:            selected.ID,
		TenantUserID:      selected.TenantUserID,
		OrganizationID:    &orgID,
		Role:              selected.Role,
		AdminTier:         selected.AdminTier,
		ClientType:        clientType,
		DeviceFingerprint: deviceFP,
		DeviceName:        deviceName,
		UserAgent:         c.Request.UserAgent(),
		IPAddress:         ipAddr,
		GeoLocation:       geoLoc,
		SingleSessionOnly: isPrivileged,
		LastActivityAt:    now,
	}

	pair, err := security.GenerateAccessToken(
		h.cfg.JWTSecret, session.ID, selected.ID, selected.TenantUserID, &orgID,
		selected.Organization.Subdomain, selected.Email, selected.FullName,
		selected.Role, selected.AdminTier, clientType, deviceFP, isPrivileged,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate token"})
		return
	}

	session.TokenJTI = pair.JTI
	session.ExpiresAt = pair.ExpiresAt
	if pair.RefreshToken != "" {
		session.RefreshTokenHash = security.HashToken(pair.RefreshToken)
		session.RefreshExpiresAt = pair.RefreshExpiresAt
	}
	if err := masterDB.Create(&session).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create session"})
		return
	}
	masterDB.Model(selected).Update("last_login_at", now)

	storageMode := "local_storage"
	if isPrivileged {
		storageMode = "session_storage"
	}

	// Build available alternate role choices if non-privileged dual-role user (Teacher <-> Parent)
	var alternateChoices []roleChoice
	if !isPrivileged && len(valid) > 1 {
		for _, v := range valid {
			if v.ID != selected.ID {
				alternateChoices = append(alternateChoices, roleChoice{
					IdentityID:       v.ID,
					Role:             v.Role,
					OrganizationID:   v.OrganizationID,
					OrganizationName: v.Organization.Name,
					Subdomain:        v.Organization.Subdomain,
					Label:            fmt.Sprintf("Switch to %s (%s)", v.Role, v.Organization.Name),
				})
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"requires_role_selection": false,
		"storage_mode":            storageMode,
		"single_session_only":     isPrivileged,
		"redirect_path":           redirectPathForRole(selected.Role),
		"access_token":            pair.AccessToken,
		"refresh_token":           pair.RefreshToken,
		"expires_at":              pair.ExpiresAt,
		"refresh_expires_at":      pair.RefreshExpiresAt,
		"session_id":              session.ID,
		"user": gin.H{
			"id":              selected.ID,
			"tenant_user_id":  selected.TenantUserID,
			"full_name":       selected.FullName,
			"email":           selected.Email,
			"phone":           selected.Phone,
			"role":            selected.Role,
			"admin_tier":      selected.AdminTier,
			"department_id":   selected.DepartmentID,
			"organization_id": selected.OrganizationID,
		},
		"organization":      selected.Organization,
		"branding":          selected.Organization.Branding,
		"alternate_choices": alternateChoices,
	})
}

// SwitchRole allows dual-role Teacher <-> Parent users to switch their active context without re-typing passwords.
func (h *AuthHandler) SwitchRole(c *gin.Context) {
	claims := middleware.GetClaims(c)
	if models.IsPrivilegedWebOnlyRole(claims.Role) {
		c.JSON(http.StatusForbidden, gin.H{"error": "privileged roles cannot switch role context"})
		return
	}

	var body struct {
		TargetIdentityID string `json:"target_identity_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var target models.GlobalUserIdentity
	if err := h.tm.MasterDB().Preload("Organization").Preload("Organization.Branding").
		Where("id = ? AND LOWER(email) = ? AND is_active = true", body.TargetIdentityID, strings.ToLower(claims.Email)).
		First(&target).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "target role identity not found for this user"})
		return
	}
	if models.IsPrivilegedWebOnlyRole(target.Role) {
		c.JSON(http.StatusForbidden, gin.H{"error": "cannot switch into a privileged role"})
		return
	}

	deviceFP := security.ComputeDeviceFingerprint(c.Request)
	now := time.Now().UTC()
	orgID := target.OrganizationID

	session := models.UserSession{
		ID:                uuid.New(),
		UserID:            target.ID,
		TenantUserID:      target.TenantUserID,
		OrganizationID:    &orgID,
		Role:              target.Role,
		ClientType:        claims.ClientType,
		DeviceFingerprint: deviceFP,
		DeviceName:        security.ExtractDeviceName(c.Request),
		UserAgent:         c.Request.UserAgent(),
		IPAddress:         security.ExtractClientIP(c.Request),
		GeoLocation:       security.ExtractGeoLocation(c.Request),
		SingleSessionOnly: false,
		LastActivityAt:    now,
	}

	pair, err := security.GenerateAccessToken(
		h.cfg.JWTSecret, session.ID, target.ID, target.TenantUserID, &orgID,
		target.Organization.Subdomain, target.Email, target.FullName,
		target.Role, target.AdminTier, claims.ClientType, deviceFP, false,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to issue token"})
		return
	}
	session.TokenJTI = pair.JTI
	session.ExpiresAt = pair.ExpiresAt
	if pair.RefreshToken != "" {
		session.RefreshTokenHash = security.HashToken(pair.RefreshToken)
		session.RefreshExpiresAt = pair.RefreshExpiresAt
	}
	h.tm.MasterDB().Create(&session)

	c.JSON(http.StatusOK, gin.H{
		"access_token":       pair.AccessToken,
		"refresh_token":      pair.RefreshToken,
		"expires_at":         pair.ExpiresAt,
		"refresh_expires_at": pair.RefreshExpiresAt,
		"redirect_path":      redirectPathForRole(target.Role),
		"user": gin.H{
			"id":              target.ID,
			"tenant_user_id":  target.TenantUserID,
			"full_name":       target.FullName,
			"email":           target.Email,
			"role":            target.Role,
			"organization_id": target.OrganizationID,
		},
		"organization": target.Organization,
		"branding":     target.Organization.Branding,
	})
}

// Refresh revalidates Mobile app sessions every 1 hour up to the 24-hour mobile session cap.
func (h *AuthHandler) Refresh(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	refHash := security.HashToken(req.RefreshToken)
	var session models.UserSession
	if err := h.tm.MasterDB().Where("refresh_token_hash = ? AND revoked_at IS NULL", refHash).First(&session).Error; err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or revoked refresh token"})
		return
	}

	now := time.Now().UTC()
	if session.ClientType != "mobile" || session.SingleSessionOnly {
		c.JSON(http.StatusForbidden, gin.H{"error": "token refresh is only permitted for mobile teacher/student/parent sessions"})
		return
	}
	if session.RefreshExpiresAt == nil || now.After(*session.RefreshExpiresAt) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "24-hour mobile session expired; please log in again"})
		return
	}

	// Verify device binding on refresh as well!
	reqFP := security.ComputeDeviceFingerprint(c.Request)
	if session.DeviceFingerprint != reqFP {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "device mismatch on refresh token"})
		return
	}

	var identity models.GlobalUserIdentity
	if err := h.tm.MasterDB().Preload("Organization").First(&identity, "id = ? AND is_active = true", session.UserID).Error; err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "account no longer active"})
		return
	}

	orgID := identity.OrganizationID
	pair, err := security.GenerateAccessToken(
		h.cfg.JWTSecret, session.ID, identity.ID, identity.TenantUserID, &orgID,
		identity.Organization.Subdomain, identity.Email, identity.FullName,
		identity.Role, identity.AdminTier, "mobile", reqFP, false,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to rotate token"})
		return
	}

	// Preserve original 24-hour mobile cap (do not extend past 24h from login!)
	h.tm.MasterDB().Model(&session).Updates(map[string]interface{}{
		"token_jti":          pair.JTI,
		"refresh_token_hash": security.HashToken(pair.RefreshToken),
		"expires_at":         pair.ExpiresAt,
		"last_activity_at":   now,
	})

	c.JSON(http.StatusOK, gin.H{
		"access_token":       pair.AccessToken,
		"refresh_token":      pair.RefreshToken,
		"expires_at":         pair.ExpiresAt,
		"refresh_expires_at": session.RefreshExpiresAt,
	})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	claims := middleware.GetClaims(c)
	now := time.Now().UTC()
	h.tm.MasterDB().Model(&models.UserSession{}).
		Where("id = ?", claims.SessionID).
		Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "user logout"})
	c.JSON(http.StatusOK, gin.H{"message": "logged out successfully"})
}

func (h *AuthHandler) Me(c *gin.Context) {
	claims := middleware.GetClaims(c)
	masterDB := h.tm.MasterDB()

	var sessions []models.UserSession
	masterDB.Where("user_id = ? AND revoked_at IS NULL", claims.UserID).Order("created_at DESC").Find(&sessions)

	if claims.Role == models.RoleSuperAdmin {
		var owner models.SuperAdmin
		masterDB.First(&owner, "id = ?", claims.UserID)
		c.JSON(http.StatusOK, gin.H{
			"user": gin.H{
				"id":        owner.ID,
				"full_name": owner.FullName,
				"email":     owner.Email,
				"phone":     owner.Phone,
				"role":      models.RoleSuperAdmin,
			},
			"active_sessions": sessions,
		})
		return
	}

	var identity models.GlobalUserIdentity
	masterDB.Preload("Organization").Preload("Organization.Branding").First(&identity, "id = ?", claims.UserID)

	// Find alternate teacher/parent identities if applicable
	var alternates []roleChoice
	if !models.IsPrivilegedWebOnlyRole(identity.Role) {
		var siblings []models.GlobalUserIdentity
		masterDB.Preload("Organization").
			Where("LOWER(email) = ? AND id <> ? AND is_active = true", strings.ToLower(identity.Email), identity.ID).
			Find(&siblings)
		for _, s := range siblings {
			if s.Organization != nil && s.Organization.IsActive && !models.IsPrivilegedWebOnlyRole(s.Role) {
				alternates = append(alternates, roleChoice{
					IdentityID:       s.ID,
					Role:             s.Role,
					OrganizationID:   s.OrganizationID,
					OrganizationName: s.Organization.Name,
					Subdomain:        s.Organization.Subdomain,
					Label:            fmt.Sprintf("Switch to %s (%s)", s.Role, s.Organization.Name),
				})
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"user": gin.H{
			"id":              identity.ID,
			"tenant_user_id":  identity.TenantUserID,
			"full_name":       identity.FullName,
			"email":           identity.Email,
			"phone":           identity.Phone,
			"role":            identity.Role,
			"admin_tier":      identity.AdminTier,
			"department_id":   identity.DepartmentID,
			"avatar_url":      identity.AvatarURL,
			"organization_id": identity.OrganizationID,
		},
		"organization":      identity.Organization,
		"branding":          identity.Organization.Branding,
		"active_sessions":   sessions,
		"alternate_choices": alternates,
	})
}

func (h *AuthHandler) UpdateProfile(c *gin.Context) {
	claims := middleware.GetClaims(c)
	var body struct {
		FullName  string `json:"full_name"`
		Phone     string `json:"phone"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if claims.Role == models.RoleSuperAdmin {
		h.tm.MasterDB().Model(&models.SuperAdmin{}).Where("id = ?", claims.UserID).Updates(map[string]interface{}{
			"full_name": body.FullName,
			"phone":     body.Phone,
		})
		c.JSON(http.StatusOK, gin.H{"message": "profile updated"})
		return
	}

	h.tm.MasterDB().Model(&models.GlobalUserIdentity{}).Where("id = ?", claims.UserID).Updates(map[string]interface{}{
		"full_name":  body.FullName,
		"phone":      body.Phone,
		"avatar_url": body.AvatarURL,
	})
	c.JSON(http.StatusOK, gin.H{"message": "profile updated successfully"})
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	claims := middleware.GetClaims(c)
	var body struct {
		CurrentPassword string `json:"current_password" binding:"required"`
		NewPassword     string `json:"new_password" binding:"required,min=8"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	newHash, err := security.HashPassword(body.NewPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash password"})
		return
	}

	if claims.Role == models.RoleSuperAdmin {
		var owner models.SuperAdmin
		h.tm.MasterDB().First(&owner, "id = ?", claims.UserID)
		if !security.CheckPassword(body.CurrentPassword, owner.PasswordHash) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "current password is incorrect"})
			return
		}
		h.tm.MasterDB().Model(&owner).Update("password_hash", newHash)
		if h.emailSvc != nil {
			h.emailSvc.SendAsync(nil, owner.Email, "[School Estate] Password Updated",
				fmt.Sprintf("Hello %s,\n\nYour Platform Owner Back Office password was updated on %s from IP %s.\nIf you did not make this change, revoke active sessions immediately at %s.",
					owner.FullName, time.Now().UTC().Format(time.RFC1123), c.ClientIP(), h.emailSvc.BackofficeURL()))
		}
		c.JSON(http.StatusOK, gin.H{"message": "password updated"})
		return
	}

	var identity models.GlobalUserIdentity
	h.tm.MasterDB().First(&identity, "id = ?", claims.UserID)
	if !security.CheckPassword(body.CurrentPassword, identity.PasswordHash) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current password is incorrect"})
		return
	}
	// Update across all identities owned by this email so dual-role Teacher+Parent stays in sync
	h.tm.MasterDB().Model(&models.GlobalUserIdentity{}).Where("LOWER(email) = ?", strings.ToLower(identity.Email)).Update("password_hash", newHash)
	if h.emailSvc != nil {
		var emailCfg models.OrganizationEmailConfig
		var cfgPtr *models.OrganizationEmailConfig
		if h.tm.MasterDB().Where("organization_id = ?", identity.OrganizationID).First(&emailCfg).Error == nil {
			cfgPtr = &emailCfg
		}
		h.emailSvc.SendAsync(cfgPtr, identity.Email, "[School Estate] Password Updated",
			fmt.Sprintf("Hello %s,\n\nYour School Estate password was updated on %s from IP %s.\nIf you did not make this change, please contact your school administrator immediately.\n\nPortal: %s",
				identity.FullName, time.Now().UTC().Format(time.RFC1123), c.ClientIP(), h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusOK, gin.H{"message": "password updated successfully"})
}

func (h *AuthHandler) RevokeSession(c *gin.Context) {
	claims := middleware.GetClaims(c)
	sessionID := c.Param("id")
	now := time.Now().UTC()
	res := h.tm.MasterDB().Model(&models.UserSession{}).
		Where("id = ? AND user_id = ?", sessionID, claims.UserID).
		Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "revoked by user"})
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "session not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "session revoked"})
}

func redirectPathForRole(role string) string {
	switch role {
	case models.RoleSuperAdmin:
		return "/backoffice"
	case models.RoleAdmin:
		return "/dashboard/admin"
	case models.RoleFinance:
		return "/dashboard/finance"
	case models.RoleHeadOfDepartment:
		return "/dashboard/hod"
	case models.RoleDeveloper:
		return "/dashboard/developer"
	case models.RoleTeacher:
		return "/dashboard/teacher"
	case models.RoleNonTeachingStaff:
		return "/dashboard/estate"
	case models.RoleStudent:
		return "/dashboard/student"
	case models.RoleParent:
		return "/dashboard/parent"
	default:
		return "/dashboard"
	}
}

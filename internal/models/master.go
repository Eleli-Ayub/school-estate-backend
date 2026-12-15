package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Organization represents an onboarded school tenant in the central Master DB.
type Organization struct {
	ID             uuid.UUID      `gorm:"type:uuid;primaryKey" json:"id"`
	Name           string         `gorm:"size:200;not null" json:"name"`
	Code           string         `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Subdomain      string         `gorm:"size:120;uniqueIndex;not null" json:"subdomain"`
	CustomDomain   string         `gorm:"size:255" json:"custom_domain"`
	DBMode         string         `gorm:"size:32;not null;default:'hosted'" json:"db_mode"` // "hosted" | "external"
	DatabaseName   string         `gorm:"size:120" json:"database_name"`
	DatabaseURL    string         `gorm:"type:text;not null" json:"-"`
	DatabaseURLSet bool           `gorm:"-" json:"database_url_set"`
	IsActive       bool           `gorm:"default:true;not null" json:"is_active"`
	SuspendedAt    *time.Time     `json:"suspended_at,omitempty"`
	SuspendReason  string         `gorm:"size:500" json:"suspend_reason,omitempty"`
	ContactEmail   string         `gorm:"size:200" json:"contact_email"`
	ContactPhone   string         `gorm:"size:64" json:"contact_phone"`
	Address        string         `gorm:"type:text" json:"address"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`

	Branding    *OrganizationBranding    `gorm:"foreignKey:OrganizationID" json:"branding,omitempty"`
	EmailConfig *OrganizationEmailConfig `gorm:"foreignKey:OrganizationID" json:"email_config,omitempty"`
}

func (o *Organization) BeforeCreate(tx *gorm.DB) error {
	if o.ID == uuid.Nil {
		o.ID = uuid.New()
	}
	return nil
}

// OrganizationBranding holds white-label theme, logo, colors, catchphrase, tagline & workflow toggles.
type OrganizationBranding struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	OrganizationID  uuid.UUID `gorm:"type:uuid;uniqueIndex;not null" json:"organization_id"`
	LogoURL         string    `gorm:"type:text" json:"logo_url"`
	FaviconURL      string    `gorm:"type:text" json:"favicon_url"`
	Catchphrase     string    `gorm:"size:255" json:"catchphrase"`
	Tagline         string    `gorm:"size:255" json:"tagline"`
	PrimaryColor    string    `gorm:"size:32;default:'#1d4ed8'" json:"primary_color"`
	SecondaryColor  string    `gorm:"size:32;default:'#0f172a'" json:"secondary_color"`
	AccentColor     string    `gorm:"size:32;default:'#10b981'" json:"accent_color"`
	SidebarColor    string    `gorm:"size:32;default:'#0f172a'" json:"sidebar_color"`
	ThemeMode       string    `gorm:"size:16;default:'light'" json:"theme_mode"` // light | dark | system
	CustomFlowsJSON string    `gorm:"type:text;default:'{}'" json:"custom_flows_json"`
	UpdatedBy       string    `gorm:"size:200" json:"updated_by"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (b *OrganizationBranding) BeforeCreate(tx *gorm.DB) error {
	if b.ID == uuid.Nil {
		b.ID = uuid.New()
	}
	return nil
}

// OrganizationEmailConfig holds email & SMS provider settings managed by School Developer or Back Office.
type OrganizationEmailConfig struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	OrganizationID uuid.UUID `gorm:"type:uuid;uniqueIndex;not null" json:"organization_id"`
	Provider       string    `gorm:"size:32;default:'smtp'" json:"provider"` // smtp | resend | sendgrid
	SMTPHost       string    `gorm:"size:255" json:"smtp_host"`
	SMTPPort       int       `gorm:"default:587" json:"smtp_port"`
	SMTPUsername   string    `gorm:"size:255" json:"smtp_username"`
	SMTPPassword   string    `gorm:"size:255" json:"-"`
	APIKey         string    `gorm:"size:255" json:"-"`
	FromEmail      string    `gorm:"size:255" json:"from_email"`
	FromName       string    `gorm:"size:255" json:"from_name"`
	UseTLS         bool      `gorm:"default:true" json:"use_tls"`
	SMSProvider    string    `gorm:"size:64;default:'none'" json:"sms_provider"` // future SMS hook
	SMSConfigJSON  string    `gorm:"type:text;default:'{}'" json:"sms_config_json"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (e *OrganizationEmailConfig) BeforeCreate(tx *gorm.DB) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return nil
}

// SuperAdmin represents the platform owner / back-office operator.
type SuperAdmin struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	FullName     string    `gorm:"size:200;not null" json:"full_name"`
	Email        string    `gorm:"size:200;uniqueIndex;not null" json:"email"`
	Phone        string    `gorm:"size:64" json:"phone"`
	PasswordHash string    `gorm:"size:255;not null" json:"-"`
	IsActive     bool      `gorm:"default:true;not null" json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (s *SuperAdmin) BeforeCreate(tx *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}

// Role constants across the platform.
const (
	RoleSuperAdmin       = "SUPER_ADMIN"
	RoleAdmin            = "ADMIN"
	RoleFinance          = "FINANCE"
	RoleHeadOfDepartment = "HOD"
	RoleDeveloper        = "DEVELOPER"
	RoleTeacher          = "TEACHER"
	RoleNonTeachingStaff = "NON_TEACHING_STAFF"
	RoleStudent          = "STUDENT"
	RoleParent           = "PARENT"
)

// Admin sub-tiers for categorical separation of school administration.
const (
	AdminTierMD             = "MD"
	AdminTierPrincipal      = "PRINCIPAL"
	AdminTierDeputy         = "DEPUTY_PRINCIPAL"
	AdminTierFinanceManager = "FINANCE_MANAGER"
	AdminTierFinanceOfficer = "FINANCE_OFFICER"
	AdminTierRegistrar      = "REGISTRAR"
	AdminTierEstateManager  = "ESTATE_MANAGER"
)

// GlobalUserIdentity enables the single unified login screen across all organizations.
// Enforces: staff/students belong to one org per email/phone, except a user can also hold a PARENT role
// in the same or another school (triggering "Continue as Teacher / Continue as Parent").
type GlobalUserIdentity struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	OrganizationID uuid.UUID  `gorm:"type:uuid;index;not null" json:"organization_id"`
	TenantUserID   uuid.UUID  `gorm:"type:uuid;index;not null" json:"tenant_user_id"`
	Email          string     `gorm:"size:200;index;not null" json:"email"`
	Phone          string     `gorm:"size:64;index" json:"phone"`
	FullName       string     `gorm:"size:200;not null" json:"full_name"`
	PasswordHash   string     `gorm:"size:255;not null" json:"-"`
	Role           string     `gorm:"size:40;not null" json:"role"`
	AdminTier      string     `gorm:"size:40" json:"admin_tier,omitempty"`
	DepartmentID   *uuid.UUID `gorm:"type:uuid" json:"department_id,omitempty"`
	IsActive       bool       `gorm:"default:true;not null" json:"is_active"`
	AvatarURL      string     `gorm:"type:text" json:"avatar_url,omitempty"`
	LastLoginAt    *time.Time `json:"last_login_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	Organization *Organization `gorm:"foreignKey:OrganizationID" json:"organization,omitempty"`
}

func (g *GlobalUserIdentity) BeforeCreate(tx *gorm.DB) error {
	if g.ID == uuid.Nil {
		g.ID = uuid.New()
	}
	return nil
}

// IsPrivilegedWebOnlyRole returns true for roles that:
// 1. Must ONLY log in on web (blocked on mobile)
// 2. Skip any role-switcher popup on login
// 3. Enforce single-session close-on-exit behavior (sessionStorage, no refresh token)
func IsPrivilegedWebOnlyRole(role string) bool {
	switch role {
	case RoleSuperAdmin, RoleAdmin, RoleFinance, RoleHeadOfDepartment, RoleDeveloper:
		return true
	default:
		return false
	}
}

// UserSession tracks every authenticated device session on the backend.
// Prevents JWT theft/replay from another device by binding token JTI to device fingerprint + UA.
type UserSession struct {
	ID                uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	UserID            uuid.UUID  `gorm:"type:uuid;index;not null" json:"user_id"` // GlobalUserIdentity.ID or SuperAdmin.ID
	TenantUserID      uuid.UUID  `gorm:"type:uuid;index" json:"tenant_user_id"`
	OrganizationID    *uuid.UUID `gorm:"type:uuid;index" json:"organization_id,omitempty"`
	Role              string     `gorm:"size:40;not null" json:"role"`
	AdminTier         string     `gorm:"size:40" json:"admin_tier,omitempty"`
	ClientType        string     `gorm:"size:16;not null" json:"client_type"` // "web" | "mobile"
	TokenJTI          string     `gorm:"size:128;uniqueIndex;not null" json:"-"`
	RefreshTokenHash  string     `gorm:"size:255" json:"-"`
	DeviceFingerprint string     `gorm:"size:128;not null" json:"-"`
	DeviceName        string     `gorm:"size:200" json:"device_name"`
	UserAgent         string     `gorm:"size:500" json:"user_agent"`
	IPAddress         string     `gorm:"size:64" json:"ip_address"`
	GeoLocation       string     `gorm:"size:200" json:"geo_location"`
	SingleSessionOnly bool       `gorm:"default:false;not null" json:"single_session_only"`
	ExpiresAt         time.Time  `gorm:"not null" json:"expires_at"`
	RefreshExpiresAt  *time.Time `json:"refresh_expires_at,omitempty"`
	LastActivityAt    time.Time  `gorm:"not null" json:"last_activity_at"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	RevokeReason      string     `gorm:"size:255" json:"revoke_reason,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

func (s *UserSession) BeforeCreate(tx *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}

// AuditLog captures every system event across every organization:
// who did what, when, at which location/IP, on which device, for which organization.
type AuditLog struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	OrganizationID *uuid.UUID `gorm:"type:uuid;index" json:"organization_id,omitempty"`
	OrgName        string     `gorm:"size:200" json:"org_name,omitempty"`
	UserID         *uuid.UUID `gorm:"type:uuid;index" json:"user_id,omitempty"`
	UserEmail      string     `gorm:"size:200;index" json:"user_email"`
	UserRole       string     `gorm:"size:40;index" json:"user_role"`
	Action         string     `gorm:"size:120;index;not null" json:"action"`
	ResourceType   string     `gorm:"size:80;index" json:"resource_type"`
	ResourceID     string     `gorm:"size:120" json:"resource_id"`
	HTTPMethod     string     `gorm:"size:16" json:"http_method"`
	Path           string     `gorm:"size:400" json:"path"`
	QueryParams    string     `gorm:"size:500" json:"query_params"`
	StatusCode     int        `json:"status_code"`
	IPAddress      string     `gorm:"size:64" json:"ip_address"`
	GeoLocation    string     `gorm:"size:200" json:"geo_location"`
	DeviceInfo     string     `gorm:"size:300" json:"device_info"`
	DetailsJSON    string     `gorm:"type:text" json:"details_json"`
	CreatedAt      time.Time  `gorm:"index" json:"created_at"`
}

func (a *AuditLog) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

package config

import (
	"net/mail"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port               string
	MasterDatabaseURL  string
	AdminPostgresURL   string
	JWTSecret          string
	BaseDomain         string
	WebURL             string
	BackofficeURL      string
	APIURL             string
	TrustedProxies     []string
	ClamAVEnabled      bool
	ClamAVAddress      string
	NginxConfigDir     string
	UploadMaxBytes     int64
	SuperAdminEmail    string
	SuperAdminPassword string
	SuperAdminName     string
	SeedDemoSchool     bool
	Environment        string
	SMTPHost           string
	SMTPPort           int
	SMTPUser           string
	SMTPPassword       string
	SMTPFrom           string
	ResendAPIKey       string
}

func Load() *Config {
	smtpHost := getEnv("SMTP_HOST", "smtp.resend.com")
	smtpPass := getEnv("SMTP_PASSWORD", "")
	resendKey := getEnv("RESEND_API_KEY", "")
	if resendKey == "" && strings.Contains(strings.ToLower(smtpHost), "resend") {
		resendKey = smtpPass
	}
	rawProxies := getEnv("TRUSTED_PROXIES", "127.0.0.1/32,172.16.0.0/12")
	var proxies []string
	for _, p := range strings.Split(rawProxies, ",") {
		if p = strings.TrimSpace(p); p != "" {
			proxies = append(proxies, p)
		}
	}
	return &Config{
		Port:               getEnv("PORT", "8080"),
		MasterDatabaseURL:  getEnv("MASTER_DATABASE_URL", "postgres://postgres:postgres@localhost:5432/sms_master?sslmode=disable"),
		AdminPostgresURL:   getEnv("ADMIN_POSTGRES_URL", "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"),
		JWTSecret:          getEnv("JWT_SECRET", "super-secret-school-estate-jwt-key-change-in-production"),
		BaseDomain:         getEnv("BASE_DOMAIN", "localhost"),
		WebURL:             getEnv("WEB_URL", "https://school.eleliafrika.com"),
		BackofficeURL:      getEnv("BACKOFFICE_URL", "https://school-admin.eleliafrika.com"),
		APIURL:             getEnv("API_URL", "https://school-api.eleliafrika.com"),
		TrustedProxies:     proxies,
		ClamAVEnabled:      getEnvBool("CLAMAV_ENABLED", false),
		ClamAVAddress:      getEnv("CLAMAV_ADDRESS", "clamav:3310"),
		NginxConfigDir:     getEnv("NGINX_CONFIG_DIR", "/etc/nginx/tenants.d"),
		UploadMaxBytes:     getEnvInt64("UPLOAD_MAX_BYTES", 15*1024*1024), // 15MB default
		SuperAdminEmail:    getEnv("SUPER_ADMIN_EMAIL", "owner@liliayu.com"),
		SuperAdminPassword: getEnv("SUPER_ADMIN_PASSWORD", "Owner@12345"),
		SuperAdminName:     getEnv("SUPER_ADMIN_NAME", "Platform Owner"),
		SeedDemoSchool:     getEnvBool("SEED_DEMO_SCHOOL", true),
		Environment:        getEnv("APP_ENV", "development"),
		SMTPHost:           smtpHost,
		SMTPPort:           int(getEnvInt64("SMTP_PORT", 587)),
		SMTPUser:           getEnv("SMTP_USER", "resend"),
		SMTPPassword:       smtpPass,
		SMTPFrom:           getEnv("SMTP_FROM", "School Estate <noreply@eleliafrika.com>"),
		ResendAPIKey:       resendKey,
	}
}

func (c *Config) DefaultFromEmail() string {
	if addr, err := mail.ParseAddress(c.SMTPFrom); err == nil && addr.Address != "" {
		return addr.Address
	}
	return "noreply@eleliafrika.com"
}

func (c *Config) DefaultFromName() string {
	if addr, err := mail.ParseAddress(c.SMTPFrom); err == nil && addr.Name != "" {
		return addr.Name
	}
	return "School Estate"
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	if v := os.Getenv(key); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err == nil {
			return n
		}
	}
	return fallback
}

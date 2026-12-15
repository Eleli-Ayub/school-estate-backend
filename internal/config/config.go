package config

import (
	"os"
	"strconv"
)

type Config struct {
	Port               string
	MasterDatabaseURL  string
	AdminPostgresURL   string
	JWTSecret          string
	BaseDomain         string
	ClamAVEnabled      bool
	ClamAVAddress      string
	NginxConfigDir     string
	UploadMaxBytes     int64
	SuperAdminEmail    string
	SuperAdminPassword string
	SuperAdminName     string
	SeedDemoSchool     bool
	Environment        string
}

func Load() *Config {
	return &Config{
		Port:               getEnv("PORT", "8080"),
		MasterDatabaseURL:  getEnv("MASTER_DATABASE_URL", "postgres://postgres:postgres@localhost:5432/sms_master?sslmode=disable"),
		AdminPostgresURL:   getEnv("ADMIN_POSTGRES_URL", "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"),
		JWTSecret:          getEnv("JWT_SECRET", "super-secret-school-estate-jwt-key-change-in-production"),
		BaseDomain:         getEnv("BASE_DOMAIN", "localhost"),
		ClamAVEnabled:      getEnvBool("CLAMAV_ENABLED", false),
		ClamAVAddress:      getEnv("CLAMAV_ADDRESS", "clamav:3310"),
		NginxConfigDir:     getEnv("NGINX_CONFIG_DIR", "/etc/nginx/tenants.d"),
		UploadMaxBytes:     getEnvInt64("UPLOAD_MAX_BYTES", 15*1024*1024), // 15MB default
		SuperAdminEmail:    getEnv("SUPER_ADMIN_EMAIL", "owner@liliayu.com"),
		SuperAdminPassword: getEnv("SUPER_ADMIN_PASSWORD", "Owner@12345"),
		SuperAdminName:     getEnv("SUPER_ADMIN_NAME", "Platform Owner"),
		SeedDemoSchool:     getEnvBool("SEED_DEMO_SCHOOL", true),
		Environment:        getEnv("APP_ENV", "development"),
	}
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

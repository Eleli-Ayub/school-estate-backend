package database

import (
	"database/sql"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	_ "github.com/lib/pq"
	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// EnsureDatabaseExists creates the target database on the PostgreSQL server if it does not yet exist.
func EnsureDatabaseExists(adminURL, targetDBName string) error {
	db, err := sql.Open("postgres", adminURL)
	if err != nil {
		return fmt.Errorf("open admin postgres: %w", err)
	}
	defer db.Close()

	var exists bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", targetDBName).Scan(&exists); err != nil {
		return fmt.Errorf("check db existence: %w", err)
	}
	if !exists {
		safeName := strings.ReplaceAll(targetDBName, `"`, "")
		if _, err := db.Exec(fmt.Sprintf(`CREATE DATABASE "%s"`, safeName)); err != nil {
			return fmt.Errorf("create database %s: %w", safeName, err)
		}
		log.Printf("[DB] Created PostgreSQL database: %s", safeName)
	}
	return nil
}

// ExtractDBName pulls the database name from a postgres:// connection URL.
func ExtractDBName(connURL string) string {
	u, err := url.Parse(connURL)
	if err != nil {
		return "sms_master"
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" {
		return "sms_master"
	}
	return name
}

// ReplaceDBName swaps the database name inside a postgres:// URL.
func ReplaceDBName(baseURL, newDBName string) (string, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	u.Path = "/" + newDBName
	return u.String(), nil
}

// InitMasterDB connects to the central platform Postgres DB, runs migrations, and seeds the Platform Owner SuperAdmin.
func InitMasterDB(cfg *config.Config) (*gorm.DB, error) {
	masterDBName := ExtractDBName(cfg.MasterDatabaseURL)
	// Try ensuring master DB exists (retry loop for Docker startup timing)
	for i := 0; i < 15; i++ {
		if err := EnsureDatabaseExists(cfg.AdminPostgresURL, masterDBName); err == nil {
			break
		} else {
			log.Printf("[DB] Waiting for Postgres (%d/15): %v", i+1, err)
			time.Sleep(2 * time.Second)
		}
	}

	gormCfg := &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	}
	db, err := gorm.Open(postgres.Open(cfg.MasterDatabaseURL), gormCfg)
	if err != nil {
		return nil, fmt.Errorf("connect master db: %w", err)
	}

	if err := db.AutoMigrate(
		&models.SuperAdmin{},
		&models.Organization{},
		&models.OrganizationBranding{},
		&models.OrganizationEmailConfig{},
		&models.GlobalUserIdentity{},
		&models.UserSession{},
		&models.AuditLog{},
	); err != nil {
		return nil, fmt.Errorf("migrate master db: %w", err)
	}

	// Seed Platform Owner Back Office account if missing
	var count int64
	db.Model(&models.SuperAdmin{}).Where("email = ?", strings.ToLower(cfg.SuperAdminEmail)).Count(&count)
	if count == 0 {
		hash, err := security.HashPassword(cfg.SuperAdminPassword)
		if err != nil {
			return nil, err
		}
		owner := models.SuperAdmin{
			FullName:     cfg.SuperAdminName,
			Email:        strings.ToLower(cfg.SuperAdminEmail),
			Phone:        "+254700000000",
			PasswordHash: hash,
			IsActive:     true,
		}
		if err := db.Create(&owner).Error; err != nil {
			return nil, fmt.Errorf("seed super admin: %w", err)
		}
		log.Printf("[SEED] Created Platform Owner Back-Office account: %s", owner.Email)
	}

	return db, nil
}

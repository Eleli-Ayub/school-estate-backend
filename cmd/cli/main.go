package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/database"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"github.com/school-estate/school-estate-backend/internal/services"
)

// sms-cli provides CLI parity with the Platform Back Office for onboarding schools,
// provisioning hosted or external Postgres DBs, and generating Nginx subdomain configs.
func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: sms-cli onboard --name <name> --code <code> --subdomain <sub> [--db-mode hosted|external] [--db-url <url>] --admin-name <name> --admin-email <email> --admin-phone <phone> --admin-password <pass>")
		os.Exit(1)
	}

	cmd := os.Args[1]
	if cmd != "onboard" {
		log.Fatalf("unknown command: %s", cmd)
	}

	fs := flag.NewFlagSet("onboard", flag.ExitOnError)
	name := fs.String("name", "", "School Name")
	code := fs.String("code", "", "School Code")
	subdomain := fs.String("subdomain", "", "Subdomain (e.g. schoolb)")
	customDomain := fs.String("custom-domain", "", "Optional Custom Domain")
	dbMode := fs.String("db-mode", "hosted", "Database mode: hosted | external")
	dbURL := fs.String("db-url", "", "External Postgres URL (when db-mode=external)")
	adminName := fs.String("admin-name", "School Managing Director", "Initial Admin Name")
	adminEmail := fs.String("admin-email", "", "Initial Admin Email")
	adminPhone := fs.String("admin-phone", "+254700000001", "Initial Admin Phone")
	adminPassword := fs.String("admin-password", "Admin@12345", "Initial Admin Password")
	_ = fs.Parse(os.Args[2:])

	if *name == "" || *subdomain == "" || *adminEmail == "" {
		log.Fatal("--name, --subdomain, and --admin-email are required")
	}
	if *code == "" {
		*code = strings.ToUpper(*subdomain)
	}

	cfg := config.Load()
	masterDB, err := database.InitMasterDB(cfg)
	if err != nil {
		log.Fatalf("init master db: %v", err)
	}
	tm := database.NewTenantManager(masterDB, cfg)
	nginxSvc := services.NewNginxService(cfg.NginxConfigDir, cfg.BaseDomain)

	org := models.Organization{
		Name:         *name,
		Code:         strings.ToUpper(*code),
		Subdomain:    strings.ToLower(*subdomain),
		CustomDomain: *customDomain,
		DBMode:       *dbMode,
		DatabaseURL:  *dbURL,
		IsActive:     true,
		ContactEmail: strings.ToLower(*adminEmail),
		ContactPhone: *adminPhone,
	}

	tenantDB, err := tm.ProvisionTenantDB(&org)
	if err != nil {
		log.Fatalf("provision tenant db: %v", err)
	}
	if err := masterDB.Create(&org).Error; err != nil {
		log.Fatalf("save organization: %v", err)
	}

	masterDB.Create(&models.OrganizationBranding{
		OrganizationID: org.ID,
		Catchphrase:    "Excellence & Integrity",
		Tagline:        org.Name + " Campus Platform",
		PrimaryColor:   "#1d4ed8",
		SecondaryColor: "#0f172a",
		AccentColor:    "#10b981",
		SidebarColor:   "#0f172a",
		ThemeMode:      "light",
		UpdatedBy:      "sms-cli",
	})
	masterDB.Create(&models.OrganizationEmailConfig{
		OrganizationID: org.ID,
		Provider:       "smtp",
		FromEmail:      org.ContactEmail,
		FromName:       org.Name,
		UseTLS:         true,
	})

	hash, _ := security.HashPassword(*adminPassword)
	staff := models.Staff{
		EmployeeNo:  "ADM-001",
		FullName:    *adminName,
		Email:       strings.ToLower(*adminEmail),
		Phone:       *adminPhone,
		StaffType:   "ADMIN",
		Role:        models.RoleAdmin,
		AdminTier:   models.AdminTierMD,
		Designation: "Managing Director",
		DateJoined:  time.Now().UTC(),
		IsActive:    true,
	}
	tenantDB.Create(&staff)
	masterDB.Create(&models.GlobalUserIdentity{
		OrganizationID: org.ID,
		TenantUserID:   staff.ID,
		Email:          staff.Email,
		Phone:          staff.Phone,
		FullName:       staff.FullName,
		PasswordHash:   hash,
		Role:           models.RoleAdmin,
		AdminTier:      models.AdminTierMD,
		IsActive:       true,
	})

	confPath, _ := nginxSvc.WriteTenantConfig(org.Subdomain, org.CustomDomain)
	fmt.Printf("Successfully onboarded %s!\n", org.Name)
	fmt.Printf("  Subdomain : http://%s.%s\n", org.Subdomain, cfg.BaseDomain)
	fmt.Printf("  DB Mode   : %s (%s)\n", org.DBMode, org.DatabaseName)
	fmt.Printf("  Nginx Conf: %s\n", confPath)
	fmt.Printf("  Admin User: %s\n", staff.Email)
}

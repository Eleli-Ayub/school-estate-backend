package database

import (
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var nonAlphaNum = regexp.MustCompile(`[^a-z0-9_]+`)

// TenantManager manages dedicated PostgreSQL pools per school (both auto-provisioned hosted DBs and external BYO-DB URLs).
type TenantManager struct {
	masterDB *gorm.DB
	cfg      *config.Config
	mu       sync.RWMutex
	pools    map[uuid.UUID]*gorm.DB
}

func NewTenantManager(masterDB *gorm.DB, cfg *config.Config) *TenantManager {
	return &TenantManager{
		masterDB: masterDB,
		cfg:      cfg,
		pools:    make(map[uuid.UUID]*gorm.DB),
	}
}

func (tm *TenantManager) MasterDB() *gorm.DB {
	return tm.masterDB
}

// SanitizeDBIdentifier builds a clean PostgreSQL database name from a school subdomain/code.
func SanitizeDBIdentifier(subdomain string) string {
	clean := strings.ToLower(strings.TrimSpace(subdomain))
	clean = nonAlphaNum.ReplaceAllString(clean, "_")
	clean = strings.Trim(clean, "_")
	if clean == "" {
		clean = "school"
	}
	return "sms_tenant_" + clean
}

// ProvisionTenantDB either creates a hosted Postgres database on the platform server OR connects to an external Postgres URL,
// then runs all tenant schema migrations and seeds default roles & grading scales.
func (tm *TenantManager) ProvisionTenantDB(org *models.Organization) (*gorm.DB, error) {
	if org.DBMode == "hosted" || org.DatabaseURL == "" {
		dbName := org.DatabaseName
		if dbName == "" {
			dbName = SanitizeDBIdentifier(org.Subdomain)
			org.DatabaseName = dbName
		}
		if err := EnsureDatabaseExists(tm.cfg.AdminPostgresURL, dbName); err != nil {
			return nil, fmt.Errorf("provision hosted tenant db %s: %w", dbName, err)
		}
		connURL, err := ReplaceDBName(tm.cfg.MasterDatabaseURL, dbName)
		if err != nil {
			return nil, err
		}
		org.DatabaseURL = connURL
		org.DBMode = "hosted"
	} else {
		org.DBMode = "external"
		if org.DatabaseName == "" {
			org.DatabaseName = ExtractDBName(org.DatabaseURL)
		}
	}

	db, err := openAndMigrateTenantDB(org.DatabaseURL)
	if err != nil {
		return nil, err
	}

	tm.mu.Lock()
	tm.pools[org.ID] = db
	tm.mu.Unlock()

	seedTenantDefaults(db)
	return db, nil
}

// GetTenantDB returns a cached GORM connection pool for the given Organization ID.
func (tm *TenantManager) GetTenantDB(orgID uuid.UUID) (*gorm.DB, *models.Organization, error) {
	var org models.Organization
	if err := tm.masterDB.Preload("Branding").Preload("EmailConfig").First(&org, "id = ?", orgID).Error; err != nil {
		return nil, nil, fmt.Errorf("organization not found: %w", err)
	}
	if !org.IsActive {
		return nil, &org, fmt.Errorf("organization %s is currently suspended/deactivated", org.Name)
	}

	tm.mu.RLock()
	db, ok := tm.pools[orgID]
	tm.mu.RUnlock()
	if ok && db != nil {
		return db, &org, nil
	}

	tm.mu.Lock()
	defer tm.mu.Unlock()
	if db, ok = tm.pools[orgID]; ok && db != nil {
		return db, &org, nil
	}

	db, err := openAndMigrateTenantDB(org.DatabaseURL)
	if err != nil {
		return nil, &org, err
	}
	tm.pools[orgID] = db
	return db, &org, nil
}

// GetTenantDBEvenIfSuspended is used by the Platform Owner Back Office to inspect/manage suspended schools.
func (tm *TenantManager) GetTenantDBEvenIfSuspended(orgID uuid.UUID) (*gorm.DB, *models.Organization, error) {
	var org models.Organization
	if err := tm.masterDB.Preload("Branding").Preload("EmailConfig").First(&org, "id = ?", orgID).Error; err != nil {
		return nil, nil, err
	}

	tm.mu.RLock()
	db, ok := tm.pools[orgID]
	tm.mu.RUnlock()
	if ok && db != nil {
		return db, &org, nil
	}

	tm.mu.Lock()
	defer tm.mu.Unlock()
	db, err := openAndMigrateTenantDB(org.DatabaseURL)
	if err != nil {
		return nil, &org, err
	}
	tm.pools[orgID] = db
	return db, &org, nil
}

func openAndMigrateTenantDB(connURL string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(connURL), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("open tenant db: %w", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		sqlDB.SetMaxIdleConns(5)
		sqlDB.SetMaxOpenConns(25)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
	}

	err = db.AutoMigrate(
		// Core
		&models.RoleDefinition{},
		&models.Department{},
		&models.Staff{},
		&models.ClassRoom{},
		&models.UnitSubject{},
		&models.Student{},
		&models.StudentUnitEnrollment{},
		&models.ParentGuardian{},
		&models.ParentStudentLink{},
		&models.AcademicTerm{},
		&models.GradingScale{},
		// Academic
		&models.ExamSeries{},
		&models.ExamPaper{},
		&models.ExamResult{},
		&models.Assignment{},
		&models.AssignmentSubmission{},
		// Finance & 2-Step Approvals
		&models.FeeStructure{},
		&models.FeeInvoice{},
		&models.FeePayment{},
		&models.FeeReturn{},
		&models.StudentSavingsAccount{},
		&models.SavingsTransaction{},
		&models.ApprovalRequest{},
		// Full School Estate
		&models.Facility{},
		&models.AssetItem{},
		&models.MaintenanceTicket{},
		&models.Dormitory{},
		&models.BedAllocation{},
		&models.HostelLeaveOut{},
		&models.Vehicle{},
		&models.TransportRoute{},
		&models.LibraryBook{},
		&models.LibraryLoan{},
		&models.ClinicVisit{},
		&models.CafeteriaMealPlan{},
		&models.SchoolEvent{},
		&models.ClubSport{},
		&models.DepartmentTask{},
	)
	if err != nil {
		return nil, fmt.Errorf("migrate tenant db: %w", err)
	}
	return db, nil
}

func seedTenantDefaults(db *gorm.DB) {
	var roleCount int64
	db.Model(&models.RoleDefinition{}).Count(&roleCount)
	if roleCount == 0 {
		defaults := []models.RoleDefinition{
			{Code: "ADMIN_MD", Name: "Managing Director", Category: "ADMIN", PermissionsJSON: `["*"]`, Description: "Executive school administrator", IsSystem: true},
			{Code: "ADMIN_PRINCIPAL", Name: "Principal", Category: "ADMIN", PermissionsJSON: `["academics:*","staff:*","students:*","approvals:approve","branding:edit","reports:*"]`, Description: "Head of school operations", IsSystem: true},
			{Code: "FINANCE_MANAGER", Name: "Finance Manager", Category: "FINANCE", PermissionsJSON: `["finance:*","approvals:approve","fees:*","savings:*","reports:finance"]`, Description: "Primary financial approver (maker-checker step 2)", IsSystem: true},
			{Code: "FINANCE_OFFICER", Name: "Finance Officer", Category: "FINANCE", PermissionsJSON: `["fees:read","fees:record","approvals:request","savings:request"]`, Description: "Records payments and submits approval requests", IsSystem: true},
			{Code: "HOD", Name: "Head of Department", Category: "HOD", PermissionsJSON: `["department:*","tasks:assign","events:create","academics:read"]`, Description: "Department head managing staff, classes, tasks & events", IsSystem: true},
			{Code: "DEVELOPER", Name: "School Developer", Category: "DEVELOPER", PermissionsJSON: `["config:email","config:sms","branding:edit","roles:configure","imports:legacy","audit:read"]`, Description: "Internal technical administrator", IsSystem: true},
			{Code: "TEACHER", Name: "Teacher", Category: "ACADEMIC", PermissionsJSON: `["classes:scoped","units:scoped","exams:enter","assignments:*"]`, Description: "Class teacher or subject unit teacher", IsSystem: true},
			{Code: "NON_TEACHING_STAFF", Name: "Non-Teaching Staff", Category: "ESTATE", PermissionsJSON: `["estate:read","maintenance:update","tasks:own"]`, Description: "Estate, transport, catering, library, clinic, security staff", IsSystem: true},
			{Code: "STUDENT", Name: "Student", Category: "PORTAL", PermissionsJSON: `["portal:student","assignments:submit","exams:own"]`, Description: "Student academic access", IsSystem: true},
			{Code: "PARENT", Name: "Parent / Guardian", Category: "PORTAL", PermissionsJSON: `["portal:parent","fees:own_children","exams:own_children"]`, Description: "Parent academic & fee status access", IsSystem: true},
		}
		db.Create(&defaults)
	}

	var gradeCount int64
	db.Model(&models.GradingScale{}).Count(&gradeCount)
	if gradeCount == 0 {
		scales := []models.GradingScale{
			{Grade: "A", MinScore: 80, MaxScore: 100, Points: 12, Remarks: "Excellent"},
			{Grade: "A-", MinScore: 75, MaxScore: 79.99, Points: 11, Remarks: "Very Good"},
			{Grade: "B+", MinScore: 70, MaxScore: 74.99, Points: 10, Remarks: "Good"},
			{Grade: "B", MinScore: 65, MaxScore: 69.99, Points: 9, Remarks: "Good"},
			{Grade: "B-", MinScore: 60, MaxScore: 64.99, Points: 8, Remarks: "Fairly Good"},
			{Grade: "C+", MinScore: 55, MaxScore: 59.99, Points: 7, Remarks: "Average"},
			{Grade: "C", MinScore: 50, MaxScore: 54.99, Points: 6, Remarks: "Average"},
			{Grade: "D", MinScore: 40, MaxScore: 49.99, Points: 4, Remarks: "Below Average"},
			{Grade: "E", MinScore: 0, MaxScore: 39.99, Points: 1, Remarks: "Needs Improvement"},
		}
		db.Create(&scales)
	}
}

// SeedDemoSchool creates a rich demonstration school ("Greenfield Academy" at subdomain `schoola`)
// with every role, dual-role teacher+parent user, departments, classes, units, exams, assignments,
// finance maker-checker approval requests, and estate assets so the system works out-of-the-box!
func (tm *TenantManager) SeedDemoSchool() error {
	var count int64
	tm.masterDB.Model(&models.Organization{}).Where("subdomain = ?", "schoola").Count(&count)
	if count > 0 {
		return nil
	}

	org := models.Organization{
		Name:         "Greenfield International Academy",
		Code:         "GFIA",
		Subdomain:    "schoola",
		DBMode:       "hosted",
		DatabaseName: SanitizeDBIdentifier("schoola"),
		IsActive:     true,
		ContactEmail: "admin@schoola.liliayu.com",
		ContactPhone: "+254711000111",
		Address:      "100 Estate Drive, Nairobi",
	}

	tenantDB, err := tm.ProvisionTenantDB(&org)
	if err != nil {
		return err
	}
	if err := tm.masterDB.Create(&org).Error; err != nil {
		return err
	}

	branding := models.OrganizationBranding{
		OrganizationID:  org.ID,
		LogoURL:         "",
		Catchphrase:     "Excellence Across Every Domain",
		Tagline:         "Whole-Estate Academic & Campus Management",
		PrimaryColor:    "#1d4ed8",
		SecondaryColor:  "#0f172a",
		AccentColor:     "#10b981",
		SidebarColor:    "#0f172a",
		ThemeMode:       "light",
		CustomFlowsJSON: `{"boarding":true,"transport":true,"library":true,"clinic":true,"cafeteria":true,"student_savings":true}`,
		UpdatedBy:       "system-seed",
	}
	tm.masterDB.Create(&branding)

	emailCfg := models.OrganizationEmailConfig{
		OrganizationID: org.ID,
		Provider:       "smtp",
		SMTPHost:       tm.cfg.SMTPHost,
		SMTPPort:       tm.cfg.SMTPPort,
		SMTPUsername:   tm.cfg.SMTPUser,
		SMTPPassword:   tm.cfg.SMTPPassword,
		APIKey:         tm.cfg.ResendAPIKey,
		FromEmail:      tm.cfg.DefaultFromEmail(),
		FromName:       org.Name,
		UseTLS:         true,
		SMSProvider:    "none",
	}
	tm.masterDB.Create(&emailCfg)

	passHash, _ := security.HashPassword("Demo@12345")

	// Departments
	deptMath := models.Department{Name: "Mathematics", Code: "MATH", Category: "ACADEMIC", Description: "Mathematics & Quantitative Reasoning", BudgetLimit: 25000}
	deptEng := models.Department{Name: "English & Languages", Code: "LANG", Category: "ACADEMIC", Description: "English, Literature & Foreign Languages", BudgetLimit: 20000}
	deptFin := models.Department{Name: "Finance & Accounts", Code: "FIN", Category: "FINANCE", Description: "Fees, Payroll, Budgets & Student Savings", BudgetLimit: 100000}
	deptEstate := models.Department{Name: "Estate & Facilities", Code: "EST", Category: "ESTATE", Description: "Facilities, Maintenance, Transport & Boarding", BudgetLimit: 60000}
	tenantDB.Create(&deptMath)
	tenantDB.Create(&deptEng)
	tenantDB.Create(&deptFin)
	tenantDB.Create(&deptEstate)

	now := time.Now().UTC()
	// Staff across all roles
	principal := models.Staff{EmployeeNo: "EMP-001", FullName: "Dr. Grace Wanjiku", Email: "principal@schoola.com", Phone: "+254711000001", StaffType: "ADMIN", Role: models.RoleAdmin, AdminTier: models.AdminTierPrincipal, Designation: "Principal", DateJoined: now, IsActive: true}
	finMgr := models.Staff{EmployeeNo: "EMP-002", FullName: "Samuel Ochieng", Email: "finance@schoola.com", Phone: "+254711000002", StaffType: "FINANCE", Role: models.RoleFinance, AdminTier: models.AdminTierFinanceManager, Designation: "Finance Manager", DepartmentID: &deptFin.ID, DateJoined: now, IsActive: true}
	hodMath := models.Staff{EmployeeNo: "EMP-003", FullName: "Prof. Peter Kamau", Email: "hod.math@schoola.com", Phone: "+254711000003", StaffType: "TEACHING", Role: models.RoleHeadOfDepartment, Designation: "Head of Mathematics", DepartmentID: &deptMath.ID, DateJoined: now, IsActive: true}
	devStaff := models.Staff{EmployeeNo: "EMP-004", FullName: "Alex Mutua", Email: "dev@schoola.com", Phone: "+254711000004", StaffType: "DEVELOPER", Role: models.RoleDeveloper, Designation: "Internal School Developer", DateJoined: now, IsActive: true}
	classTeacher := models.Staff{EmployeeNo: "EMP-005", FullName: "Mary Njeri", Email: "teacher@schoola.com", Phone: "+254711000005", StaffType: "TEACHING", Role: models.RoleTeacher, Designation: "Class Teacher & Math Teacher", DepartmentID: &deptMath.ID, DateJoined: now, IsActive: true}
	subjTeacher := models.Staff{EmployeeNo: "EMP-006", FullName: "David Kiprop", Email: "english.teacher@schoola.com", Phone: "+254711000006", StaffType: "TEACHING", Role: models.RoleTeacher, Designation: "English Subject Teacher", DepartmentID: &deptEng.ID, DateJoined: now, IsActive: true}
	nonTeach := models.Staff{EmployeeNo: "EMP-007", FullName: "John Mwangi", Email: "estate@schoola.com", Phone: "+254711000007", StaffType: "NON_TEACHING", Role: models.RoleNonTeachingStaff, Designation: "Facilities Technician", DepartmentID: &deptEstate.ID, DateJoined: now, IsActive: true}

	for _, st := range []*models.Staff{&principal, &finMgr, &hodMath, &devStaff, &classTeacher, &subjTeacher, &nonTeach} {
		tenantDB.Create(st)
		tm.masterDB.Create(&models.GlobalUserIdentity{
			OrganizationID: org.ID,
			TenantUserID:   st.ID,
			Email:          st.Email,
			Phone:          st.Phone,
			FullName:       st.FullName,
			PasswordHash:   passHash,
			Role:           st.Role,
			AdminTier:      st.AdminTier,
			DepartmentID:   st.DepartmentID,
			IsActive:       true,
		})
	}

	// Update HoD link on Math department
	tenantDB.Model(&deptMath).Update("head_staff_id", hodMath.ID)

	// Class & Units
	term1 := models.AcademicTerm{Name: "Term 1 2026", AcademicYear: "2026", StartDate: now.AddDate(0, -1, 0), EndDate: now.AddDate(0, 2, 0), IsCurrent: true}
	tenantDB.Create(&term1)

	class10A := models.ClassRoom{Name: "Grade 10 East", GradeLevel: "Grade 10", Stream: "East", AcademicYear: "2026", ClassTeacherID: &classTeacher.ID, RoomNumber: "Block A - 101", Capacity: 40, IsActive: true}
	tenantDB.Create(&class10A)

	unitMath := models.UnitSubject{Code: "MATH-101", Name: "Mathematics", DepartmentID: &deptMath.ID, ClassID: class10A.ID, TeacherID: &classTeacher.ID, Credits: 4, ScheduleInfo: "Mon/Wed/Fri 08:00", IsActive: true}
	unitEng := models.UnitSubject{Code: "ENG-101", Name: "English Literature", DepartmentID: &deptEng.ID, ClassID: class10A.ID, TeacherID: &subjTeacher.ID, Credits: 3, ScheduleInfo: "Tue/Thu 10:00", IsActive: true}
	tenantDB.Create(&unitMath)
	tenantDB.Create(&unitEng)

	// Students
	stu1 := models.Student{AdmissionNo: "ADM-2026-001", FullName: "Brian Otieno", Email: "student@schoola.com", Phone: "+254722000001", Gender: "Male", DateOfBirth: "2010-04-12", ClassID: &class10A.ID, BoardingStatus: "BOARDER", GuardianName: "Sarah Otieno", GuardianPhone: "+254722000101", EnrolledAt: now, IsActive: true}
	stu2 := models.Student{AdmissionNo: "ADM-2026-002", FullName: "Faith Njeri", Email: "faith.student@schoola.com", Phone: "+254722000002", Gender: "Female", DateOfBirth: "2010-08-22", ClassID: &class10A.ID, BoardingStatus: "DAY", GuardianName: "Mary Njeri", GuardianPhone: "+254711000005", EnrolledAt: now, IsActive: true}
	tenantDB.Create(&stu1)
	tenantDB.Create(&stu2)

	for _, stu := range []*models.Student{&stu1, &stu2} {
		tenantDB.Create(&models.StudentUnitEnrollment{StudentID: stu.ID, UnitID: unitMath.ID, IsActive: true})
		tenantDB.Create(&models.StudentUnitEnrollment{StudentID: stu.ID, UnitID: unitEng.ID, IsActive: true})
		tm.masterDB.Create(&models.GlobalUserIdentity{
			OrganizationID: org.ID,
			TenantUserID:   stu.ID,
			Email:          stu.Email,
			Phone:          stu.Phone,
			FullName:       stu.FullName,
			PasswordHash:   passHash,
			Role:           models.RoleStudent,
			IsActive:       true,
		})
	}

	// Parents (including dual-role Mary Njeri who is BOTH Teacher AND Parent so the "Continue as Teacher / Continue as Parent" flow works out of the box!)
	parent1 := models.ParentGuardian{FullName: "Sarah Otieno", Email: "parent@schoola.com", Phone: "+254722000101", Relationship: "Mother", Occupation: "Architect", IsActive: true}
	parentTeacher := models.ParentGuardian{FullName: "Mary Njeri", Email: "teacher@schoola.com", Phone: "+254711000005", Relationship: "Mother", Occupation: "Educator", IsActive: true}
	tenantDB.Create(&parent1)
	tenantDB.Create(&parentTeacher)

	tenantDB.Create(&models.ParentStudentLink{ParentID: parent1.ID, StudentID: stu1.ID, Relationship: "Mother", IsPrimary: true})
	tenantDB.Create(&models.ParentStudentLink{ParentID: parentTeacher.ID, StudentID: stu2.ID, Relationship: "Mother", IsPrimary: true})

	for _, par := range []*models.ParentGuardian{&parent1, &parentTeacher} {
		tm.masterDB.Create(&models.GlobalUserIdentity{
			OrganizationID: org.ID,
			TenantUserID:   par.ID,
			Email:          par.Email,
			Phone:          par.Phone,
			FullName:       par.FullName,
			PasswordHash:   passHash,
			Role:           models.RoleParent,
			IsActive:       true,
		})
	}

	// Exams, Papers, Results & Assignments
	examSeries := models.ExamSeries{Title: "Term 1 Mid-Term Examinations", TermID: &term1.ID, AcademicYear: "2026", StartDate: now.AddDate(0, 0, -5), EndDate: now.AddDate(0, 0, 5), Status: "PUBLISHED", CreatedByID: principal.ID}
	tenantDB.Create(&examSeries)

	paperMath := models.ExamPaper{ExamSeriesID: examSeries.ID, ClassID: class10A.ID, UnitID: unitMath.ID, InvigilatorID: &classTeacher.ID, Title: "Mathematics Paper 1", ScheduledAt: now.Add(24 * time.Hour), DurationMins: 120, Venue: "Main Exam Hall", MaxScore: 100}
	paperEng := models.ExamPaper{ExamSeriesID: examSeries.ID, ClassID: class10A.ID, UnitID: unitEng.ID, InvigilatorID: &subjTeacher.ID, Title: "English Essay & Grammar", ScheduledAt: now.Add(48 * time.Hour), DurationMins: 90, Venue: "Block A - 101", MaxScore: 100}
	tenantDB.Create(&paperMath)
	tenantDB.Create(&paperEng)

	tenantDB.Create(&models.ExamResult{ExamPaperID: paperMath.ID, ExamSeriesID: examSeries.ID, ClassID: class10A.ID, UnitID: unitMath.ID, StudentID: stu1.ID, Score: 86, MaxScore: 100, Percentage: 86, Grade: "A", Remarks: "Outstanding analytical skills", EnteredByID: classTeacher.ID})
	tenantDB.Create(&models.ExamResult{ExamPaperID: paperEng.ID, ExamSeriesID: examSeries.ID, ClassID: class10A.ID, UnitID: unitEng.ID, StudentID: stu1.ID, Score: 78, MaxScore: 100, Percentage: 78, Grade: "A-", Remarks: "Strong composition", EnteredByID: subjTeacher.ID})
	tenantDB.Create(&models.ExamResult{ExamPaperID: paperMath.ID, ExamSeriesID: examSeries.ID, ClassID: class10A.ID, UnitID: unitMath.ID, StudentID: stu2.ID, Score: 91, MaxScore: 100, Percentage: 91, Grade: "A", Remarks: "Top of class", EnteredByID: classTeacher.ID})

	assign1 := models.Assignment{ClassID: class10A.ID, UnitID: unitMath.ID, CreatedByID: classTeacher.ID, Title: "Quadratic Equations Problem Set", Description: "Solve problems 1-15 from Chapter 4 and show full working.", DueDate: now.Add(72 * time.Hour), MaxScore: 50, Status: "OPEN"}
	tenantDB.Create(&assign1)

	// Finance: Fee Structure, Invoice, Payment, Student Savings, Pending Maker-Checker Approval
	feeStruct := models.FeeStructure{Title: "Grade 10 Term 1 Tuition & Boarding", ClassID: &class10A.ID, TermID: &term1.ID, AcademicYear: "2026", Category: "TUITION", Amount: 1200, Currency: "USD", Status: "APPROVED", CreatedByID: finMgr.ID}
	tenantDB.Create(&feeStruct)

	inv1 := models.FeeInvoice{InvoiceNo: "INV-2026-0001", StudentID: stu1.ID, FeeStructureID: &feeStruct.ID, AcademicYear: "2026", TermName: "Term 1 2026", Description: "Term 1 Tuition & Boarding", TotalAmount: 1200, PaidAmount: 800, Balance: 400, Status: "PARTIAL"}
	tenantDB.Create(&inv1)
	tenantDB.Create(&models.FeePayment{ReceiptNo: "RCP-2026-0001", StudentID: stu1.ID, InvoiceID: &inv1.ID, Amount: 800, PaymentMethod: "BANK", ReferenceCode: "BNK-993812", PaidAt: now.AddDate(0, 0, -7), RecordedByID: finMgr.ID})
	tenantDB.Create(&models.StudentSavingsAccount{StudentID: stu1.ID, Balance: 150, Currency: "USD"})

	// Pending Event + 2-Step Finance Approval created by Math HoD
	event := models.SchoolEvent{Title: "National Mathematics Olympiad", Description: "Inter-school math contest hosted on campus", DepartmentID: &deptMath.ID, Category: "ACADEMIC", Venue: "Science Auditorium", StartTime: now.AddDate(0, 0, 14), EndTime: now.AddDate(0, 0, 14).Add(6 * time.Hour), EstimatedBudget: 1500, FinanceStatus: "PENDING_FINANCE", OrganizedByID: hodMath.ID, OrganizerName: hodMath.FullName}
	tenantDB.Create(&event)
	approval := models.ApprovalRequest{Category: "EVENT_BUDGET", ReferenceID: event.ID.String(), Title: "Event Budget: National Mathematics Olympiad", Description: "Materials, trophies, and catering for 120 visiting students", Amount: 1500, DepartmentID: &deptMath.ID, RequesterID: hodMath.ID, RequesterName: hodMath.FullName, RequesterRole: models.RoleHeadOfDepartment, Status: "PENDING"}
	tenantDB.Create(&approval)
	tenantDB.Model(&event).Update("approval_id", approval.ID)

	// Estate seed data
	fac1 := models.Facility{Name: "Science Innovation Lab", Code: "LAB-01", Category: "LAB", DepartmentID: &deptEstate.ID, Location: "Block B Ground Floor", Capacity: 36, Condition: "GOOD", IsAvailable: true}
	tenantDB.Create(&fac1)
	tenantDB.Create(&models.AssetItem{AssetTag: "AST-IT-001", Name: "Lab Workstations (Batch A)", Category: "IT", DepartmentID: &deptEstate.ID, FacilityID: &fac1.ID, Quantity: 30, UnitCost: 650, Condition: "GOOD", AssignedTo: "Science Lab"})
	tenantDB.Create(&models.MaintenanceTicket{Title: "Replace Projector Bulb in Room 101", Description: "Overhead projector bulb dimmed during lessons", FacilityID: &fac1.ID, Priority: "MEDIUM", Status: "OPEN", EstimatedCost: 120, ReportedByID: classTeacher.ID, AssignedToID: &nonTeach.ID})

	dorm := models.Dormitory{Name: "Kilimanjaro House", Gender: "BOYS", Capacity: 80, OccupiedBeds: 1, IsActive: true}
	tenantDB.Create(&dorm)
	tenantDB.Create(&models.BedAllocation{DormitoryID: dorm.ID, StudentID: stu1.ID, BedNumber: "K-12", AcademicYr: "2026", Status: "ACTIVE"})

	bus := models.Vehicle{PlateNumber: "KDK-402A", Model: "Isuzu School Bus 52-Seater", Capacity: 52, Status: "ACTIVE", MileageKM: 42500}
	tenantDB.Create(&bus)
	tenantDB.Create(&models.TransportRoute{Name: "Westlands Express Route", VehicleID: &bus.ID, Stops: "Westlands -> Parklands -> Campus Gate", TermFee: 180, PickupTime: "06:30 AM", IsActive: true})

	tenantDB.Create(&models.LibraryBook{ISBN: "978-0134685991", Title: "Advanced Calculus & Problem Solving", Author: "R. Courant", Category: "Mathematics", TotalCopies: 15, AvailableCopies: 14, ShelfLocation: "A-04"})
	tenantDB.Create(&models.CafeteriaMealPlan{DayOfWeek: "Monday", MealType: "LUNCH", MenuItems: "Grilled Chicken, Rice, Steamed Greens, Fresh Fruit", Calories: 720, CostPerDay: 4.5})
	tenantDB.Create(&models.ClubSport{Name: "Robotics & Coding Club", Category: "CLUB", PatronID: &devStaff.ID, MeetingDay: "Thursdays 16:00", MemberCount: 28, AnnualBudget: 900})

	log.Printf("[SEED] Demo school 'Greenfield International Academy' (subdomain: schoola) provisioned successfully!")
	return nil
}

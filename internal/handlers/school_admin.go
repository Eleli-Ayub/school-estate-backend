package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/database"
	"github.com/school-estate/school-estate-backend/internal/middleware"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"github.com/school-estate/school-estate-backend/internal/services"
)

type SchoolAdminHandler struct {
	tm       *database.TenantManager
	emailSvc *services.EmailService
}

func NewSchoolAdminHandler(tm *database.TenantManager, emailSvc *services.EmailService) *SchoolAdminHandler {
	return &SchoolAdminHandler{tm: tm, emailSvc: emailSvc}
}

func (h *SchoolAdminHandler) DashboardSummary(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)

	var students, staff, teachers, nonTeaching, parents, classes, units, depts, pendingApprovals, openTickets, events int64
	db.Model(&models.Student{}).Where("is_active = true").Count(&students)
	db.Model(&models.Staff{}).Where("is_active = true").Count(&staff)
	db.Model(&models.Staff{}).Where("staff_type = 'TEACHING' AND is_active = true").Count(&teachers)
	db.Model(&models.Staff{}).Where("staff_type = 'NON_TEACHING' AND is_active = true").Count(&nonTeaching)
	db.Model(&models.ParentGuardian{}).Where("is_active = true").Count(&parents)
	db.Model(&models.ClassRoom{}).Where("is_active = true").Count(&classes)
	db.Model(&models.UnitSubject{}).Where("is_active = true").Count(&units)
	db.Model(&models.Department{}).Where("is_active = true").Count(&depts)
	db.Model(&models.ApprovalRequest{}).Where("status = 'PENDING'").Count(&pendingApprovals)
	db.Model(&models.MaintenanceTicket{}).Where("status IN ?", []string{"OPEN", "IN_PROGRESS"}).Count(&openTickets)
	db.Model(&models.SchoolEvent{}).Count(&events)

	var totalBilled, totalPaid float64
	db.Model(&models.FeeInvoice{}).Select("COALESCE(SUM(total_amount),0)").Scan(&totalBilled)
	db.Model(&models.FeeInvoice{}).Select("COALESCE(SUM(paid_amount),0)").Scan(&totalPaid)

	rawFlows := ""
	if org != nil && org.Branding != nil {
		rawFlows = org.Branding.CustomFlowsJSON
	}

	c.JSON(http.StatusOK, gin.H{
		"organization": org,
		"features":     models.ParseSchoolFeatures(rawFlows),
		"stats": gin.H{
			"students":           students,
			"staff":              staff,
			"teaching_staff":     teachers,
			"non_teaching_staff": nonTeaching,
			"parents":            parents,
			"classes":            classes,
			"units":              units,
			"departments":        depts,
			"pending_approvals":  pendingApprovals,
			"open_tickets":       openTickets,
			"events":             events,
			"total_fees_billed":  totalBilled,
			"total_fees_paid":    totalPaid,
			"total_fees_balance": totalBilled - totalPaid,
		},
	})
}

// --- Departments ---
func (h *SchoolAdminHandler) ListDepartments(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var items []models.Department
	db.Order("name ASC").Find(&items)
	c.JSON(http.StatusOK, gin.H{"departments": items})
}

func (h *SchoolAdminHandler) CreateDepartment(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.Department
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.IsActive = true
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"department": req})
}

// --- Classes ---
func (h *SchoolAdminHandler) ListClasses(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var items []models.ClassRoom
	q := db.Preload("ClassTeacher").Order("name ASC")

	// Scope for Teachers: show classes where they are class teacher OR teach a unit
	if claims.Role == models.RoleTeacher {
		var unitClassIDs []uuid.UUID
		db.Model(&models.UnitSubject{}).Where("teacher_id = ?", claims.TenantUserID).Pluck("class_id", &unitClassIDs)
		if len(unitClassIDs) > 0 {
			q = q.Where("class_teacher_id = ? OR id IN ?", claims.TenantUserID, unitClassIDs)
		} else {
			q = q.Where("class_teacher_id = ?", claims.TenantUserID)
		}
	}
	q.Find(&items)
	c.JSON(http.StatusOK, gin.H{"classes": items})
}

func (h *SchoolAdminHandler) CreateClass(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.ClassRoom
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.IsActive = true
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"class": req})
}

// --- Units / Subjects ---
func (h *SchoolAdminHandler) ListUnits(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var items []models.UnitSubject
	q := db.Preload("Department").Preload("ClassRoom").Preload("Teacher").Order("code ASC")

	if classID := c.Query("class_id"); classID != "" {
		q = q.Where("class_id = ?", classID)
	}
	if claims.Role == models.RoleTeacher {
		// Class teacher can see all units in their class; Subject teacher sees ONLY their assigned units!
		var myClassIDs []uuid.UUID
		db.Model(&models.ClassRoom{}).Where("class_teacher_id = ?", claims.TenantUserID).Pluck("id", &myClassIDs)
		if len(myClassIDs) > 0 {
			q = q.Where("teacher_id = ? OR class_id IN ?", claims.TenantUserID, myClassIDs)
		} else {
			q = q.Where("teacher_id = ?", claims.TenantUserID)
		}
	}
	q.Find(&items)
	c.JSON(http.StatusOK, gin.H{"units": items})
}

func (h *SchoolAdminHandler) CreateUnit(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.UnitSubject
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.IsActive = true
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// Auto-enroll existing students in that class into the new unit
	var students []models.Student
	db.Where("class_id = ? AND is_active = true", req.ClassID).Find(&students)
	for _, s := range students {
		db.Create(&models.StudentUnitEnrollment{StudentID: s.ID, UnitID: req.ID, IsActive: true})
	}
	c.JSON(http.StatusCreated, gin.H{"unit": req})
}

// --- Staff (Teaching, Non-Teaching, Admin, Finance, HoD, Developer) ---
func (h *SchoolAdminHandler) ListStaff(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var items []models.Staff
	q := db.Preload("Department").Order("full_name ASC")
	if stType := c.Query("staff_type"); stType != "" {
		q = q.Where("staff_type = ?", strings.ToUpper(stType))
	}
	if claims.Role == models.RoleHeadOfDepartment {
		var hod models.Staff
		if db.First(&hod, "id = ?", claims.TenantUserID).Error == nil && hod.DepartmentID != nil {
			q = q.Where("department_id = ?", *hod.DepartmentID)
		}
	}
	q.Find(&items)
	c.JSON(http.StatusOK, gin.H{"staff": items})
}

func (h *SchoolAdminHandler) CreateStaff(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	var req struct {
		EmployeeNo   string     `json:"employee_no" binding:"required"`
		FullName     string     `json:"full_name" binding:"required"`
		Email        string     `json:"email" binding:"required,email"`
		Phone        string     `json:"phone" binding:"required"`
		Password     string     `json:"password"`
		StaffType    string     `json:"staff_type" binding:"required"` // TEACHING | NON_TEACHING | ADMIN | FINANCE | DEVELOPER
		Role         string     `json:"role" binding:"required"`
		AdminTier    string     `json:"admin_tier"`
		Designation  string     `json:"designation"`
		DepartmentID *uuid.UUID `json:"department_id"`
		Salary       float64    `json:"salary"`
		Address      string     `json:"address"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	phone := strings.TrimSpace(req.Phone)

	// Enforce one-organization rule for staff across all schools (except existing PARENT identities)
	var conflictCount int64
	h.tm.MasterDB().Model(&models.GlobalUserIdentity{}).
		Where("(LOWER(email) = ? OR phone = ?) AND role <> ?", email, phone, models.RoleParent).
		Count(&conflictCount)
	if conflictCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "this email or phone is already registered as staff/student in an organization"})
		return
	}

	pw := req.Password
	if pw == "" {
		pw = "Staff@12345"
	}
	hash, _ := security.HashPassword(pw)

	staff := models.Staff{
		EmployeeNo:   req.EmployeeNo,
		FullName:     req.FullName,
		Email:        email,
		Phone:        phone,
		StaffType:    strings.ToUpper(req.StaffType),
		Role:         strings.ToUpper(req.Role),
		AdminTier:    strings.ToUpper(req.AdminTier),
		Designation:  req.Designation,
		DepartmentID: req.DepartmentID,
		Salary:       req.Salary,
		DateJoined:   time.Now().UTC(),
		Address:      req.Address,
		IsActive:     true,
	}
	if err := db.Create(&staff).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}

	h.tm.MasterDB().Create(&models.GlobalUserIdentity{
		OrganizationID: org.ID,
		TenantUserID:   staff.ID,
		Email:          staff.Email,
		Phone:          staff.Phone,
		FullName:       staff.FullName,
		PasswordHash:   hash,
		Role:           staff.Role,
		AdminTier:      staff.AdminTier,
		DepartmentID:   staff.DepartmentID,
		IsActive:       true,
	})

	if h.emailSvc != nil {
		h.emailSvc.SendAsync(orgEmailCfg(org), staff.Email,
			fmt.Sprintf("[%s] Welcome & Account Invitation (%s)", orgDisplayName(org), staff.Role),
			fmt.Sprintf("Hello %s,\n\nYou have been added to %s on School Estate.\n\nRole: %s (%s)\nEmployee No: %s\nPortal URL: %s\nSign-in Email: %s\nTemporary Password: %s\n\nPlease sign in and update your password under Account Settings.",
				staff.FullName, orgDisplayName(org), staff.Role, staff.Designation, staff.EmployeeNo, h.emailSvc.WebURL(), staff.Email, pw))
	}

	c.JSON(http.StatusCreated, gin.H{"staff": staff, "default_password_used": req.Password == ""})
}

// --- Students (with strict Class Teacher vs Subject Teacher scoping!) ---
func (h *SchoolAdminHandler) ListStudents(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("ClassRoom").Order("full_name ASC")

	if search := strings.TrimSpace(c.Query("q")); search != "" {
		like := "%" + search + "%"
		q = q.Where("full_name ILIKE ? OR admission_no ILIKE ? OR email ILIKE ?", like, like, like)
	}
	if classID := c.Query("class_id"); classID != "" {
		q = q.Where("class_id = ?", classID)
	}

	switch claims.Role {
	case models.RoleTeacher:
		// Class teacher sees all students in their class(es); Subject teacher sees ONLY students enrolled in their unit(s)!
		var classIDs []uuid.UUID
		db.Model(&models.ClassRoom{}).Where("class_teacher_id = ?", claims.TenantUserID).Pluck("id", &classIDs)

		var unitIDs []uuid.UUID
		db.Model(&models.UnitSubject{}).Where("teacher_id = ?", claims.TenantUserID).Pluck("id", &unitIDs)

		var enrolledStuIDs []uuid.UUID
		if len(unitIDs) > 0 {
			db.Model(&models.StudentUnitEnrollment{}).Where("unit_id IN ? AND is_active = true", unitIDs).Pluck("student_id", &enrolledStuIDs)
		}

		if len(classIDs) > 0 && len(enrolledStuIDs) > 0 {
			q = q.Where("class_id IN ? OR id IN ?", classIDs, enrolledStuIDs)
		} else if len(classIDs) > 0 {
			q = q.Where("class_id IN ?", classIDs)
		} else if len(enrolledStuIDs) > 0 {
			q = q.Where("id IN ?", enrolledStuIDs)
		} else {
			c.JSON(http.StatusOK, gin.H{"students": []models.Student{}})
			return
		}
	case models.RoleStudent:
		q = q.Where("id = ?", claims.TenantUserID)
	case models.RoleParent:
		var childIDs []uuid.UUID
		db.Model(&models.ParentStudentLink{}).Where("parent_id = ?", claims.TenantUserID).Pluck("student_id", &childIDs)
		if len(childIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"students": []models.Student{}})
			return
		}
		q = q.Where("id IN ?", childIDs)
	}

	var students []models.Student
	q.Find(&students)
	c.JSON(http.StatusOK, gin.H{"students": students})
}

func (h *SchoolAdminHandler) CreateStudent(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	var req struct {
		AdmissionNo    string     `json:"admission_no" binding:"required"`
		FullName       string     `json:"full_name" binding:"required"`
		Email          string     `json:"email" binding:"required,email"`
		Phone          string     `json:"phone"`
		Password       string     `json:"password"`
		Gender         string     `json:"gender"`
		DateOfBirth    string     `json:"date_of_birth"`
		ClassID        *uuid.UUID `json:"class_id"`
		BoardingStatus string     `json:"boarding_status"`
		GuardianName   string     `json:"guardian_name"`
		GuardianPhone  string     `json:"guardian_phone"`
		ParentID       *uuid.UUID `json:"parent_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	var conflictCount int64
	h.tm.MasterDB().Model(&models.GlobalUserIdentity{}).Where("LOWER(email) = ?", email).Count(&conflictCount)
	if conflictCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "email is already registered in an organization"})
		return
	}

	pw := req.Password
	if pw == "" {
		pw = "Student@12345"
	}
	hash, _ := security.HashPassword(pw)

	boarding := strings.ToUpper(req.BoardingStatus)
	if boarding != "BOARDER" {
		boarding = "DAY"
	}

	stu := models.Student{
		AdmissionNo:    req.AdmissionNo,
		FullName:       req.FullName,
		Email:          email,
		Phone:          strings.TrimSpace(req.Phone),
		Gender:         req.Gender,
		DateOfBirth:    req.DateOfBirth,
		ClassID:        req.ClassID,
		BoardingStatus: boarding,
		GuardianName:   req.GuardianName,
		GuardianPhone:  req.GuardianPhone,
		EnrolledAt:     time.Now().UTC(),
		IsActive:       true,
	}
	if err := db.Create(&stu).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}

	if req.ClassID != nil {
		var units []models.UnitSubject
		db.Where("class_id = ?", *req.ClassID).Find(&units)
		for _, u := range units {
			db.Create(&models.StudentUnitEnrollment{StudentID: stu.ID, UnitID: u.ID, IsActive: true})
		}
	}
	if req.ParentID != nil {
		db.Create(&models.ParentStudentLink{ParentID: *req.ParentID, StudentID: stu.ID, Relationship: "Guardian", IsPrimary: true})
	}
	// Auto-create student savings account
	db.Create(&models.StudentSavingsAccount{StudentID: stu.ID, Balance: 0, Currency: "USD"})

	h.tm.MasterDB().Create(&models.GlobalUserIdentity{
		OrganizationID: org.ID,
		TenantUserID:   stu.ID,
		Email:          stu.Email,
		Phone:          stu.Phone,
		FullName:       stu.FullName,
		PasswordHash:   hash,
		Role:           models.RoleStudent,
		IsActive:       true,
	})

	if h.emailSvc != nil {
		h.emailSvc.SendAsync(orgEmailCfg(org), stu.Email,
			fmt.Sprintf("[%s] Student Admission & Portal Access", orgDisplayName(org)),
			fmt.Sprintf("Hello %s,\n\nWelcome to %s! Your student account is ready.\n\nAdmission No: %s\nPortal URL: %s\nSign-in Email: %s\nTemporary Password: %s\n\nYou can also sign in on the School Estate mobile app.",
				stu.FullName, orgDisplayName(org), stu.AdmissionNo, h.emailSvc.WebURL(), stu.Email, pw))
		if req.ParentID != nil {
			var par models.ParentGuardian
			if db.First(&par, "id = ?", *req.ParentID).Error == nil && par.Email != "" {
				h.emailSvc.SendAsync(orgEmailCfg(org), par.Email,
					fmt.Sprintf("[%s] Student Admitted & Linked: %s", orgDisplayName(org), stu.FullName),
					fmt.Sprintf("Hello %s,\n\n%s (Admission No: %s) has been admitted to %s and linked to your Parent Portal.\n\nPortal URL: %s",
						par.FullName, stu.FullName, stu.AdmissionNo, orgDisplayName(org), h.emailSvc.WebURL()))
			}
		}
	}

	c.JSON(http.StatusCreated, gin.H{"student": stu})
}

// --- Parents / Guardians ---
func (h *SchoolAdminHandler) ListParents(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var items []models.ParentGuardian
	db.Order("full_name ASC").Find(&items)
	c.JSON(http.StatusOK, gin.H{"parents": items})
}

func (h *SchoolAdminHandler) CreateParent(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	var req struct {
		FullName     string      `json:"full_name" binding:"required"`
		Email        string      `json:"email" binding:"required,email"`
		Phone        string      `json:"phone" binding:"required"`
		Password     string      `json:"password"`
		Relationship string      `json:"relationship"`
		Occupation   string      `json:"occupation"`
		Address      string      `json:"address"`
		StudentIDs   []uuid.UUID `json:"student_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	pw := req.Password
	if pw == "" {
		pw = "Parent@12345"
	}
	hash, _ := security.HashPassword(pw)

	// If user already exists as a teacher/parent elsewhere, reuse their password hash if none supplied
	var existingGlobal models.GlobalUserIdentity
	if req.Password == "" && h.tm.MasterDB().Where("LOWER(email) = ?", email).First(&existingGlobal).Error == nil {
		hash = existingGlobal.PasswordHash
	}

	parent := models.ParentGuardian{
		FullName:     req.FullName,
		Email:        email,
		Phone:        strings.TrimSpace(req.Phone),
		Relationship: req.Relationship,
		Occupation:   req.Occupation,
		Address:      req.Address,
		IsActive:     true,
	}
	if err := db.Create(&parent).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}

	for _, sid := range req.StudentIDs {
		db.Create(&models.ParentStudentLink{ParentID: parent.ID, StudentID: sid, Relationship: req.Relationship, IsPrimary: true})
	}

	h.tm.MasterDB().Create(&models.GlobalUserIdentity{
		OrganizationID: org.ID,
		TenantUserID:   parent.ID,
		Email:          parent.Email,
		Phone:          parent.Phone,
		FullName:       parent.FullName,
		PasswordHash:   hash,
		Role:           models.RoleParent,
		IsActive:       true,
	})

	if h.emailSvc != nil {
		pwNote := fmt.Sprintf("Temporary Password: %s", pw)
		if req.Password == "" && existingGlobal.ID != uuid.Nil {
			pwNote = "Use your existing School Estate password to sign in (you can switch perspectives after sign-in)."
		}
		h.emailSvc.SendAsync(orgEmailCfg(org), parent.Email,
			fmt.Sprintf("[%s] Parent / Guardian Portal Invitation", orgDisplayName(org)),
			fmt.Sprintf("Hello %s,\n\nYour Parent/Guardian portal account for %s is now active.\n\nPortal URL: %s\nSign-in Email: %s\n%s\n\nView exam schedules, results, assignments, and fee statements on web or the School Estate mobile app.",
				parent.FullName, orgDisplayName(org), h.emailSvc.WebURL(), parent.Email, pwNote))
	}

	c.JSON(http.StatusCreated, gin.H{"parent": parent})
}

// --- Academic Terms & Grading Scales ---
func (h *SchoolAdminHandler) ListTermsAndScales(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var terms []models.AcademicTerm
	var scales []models.GradingScale
	db.Order("start_date DESC").Find(&terms)
	db.Order("min_score DESC").Find(&scales)
	c.JSON(http.StatusOK, gin.H{"terms": terms, "grading_scales": scales})
}

func (h *SchoolAdminHandler) CreateTerm(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.AcademicTerm
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.IsCurrent {
		db.Model(&models.AcademicTerm{}).Where("is_current = true").Update("is_current", false)
	}
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"term": req})
}

// --- Roles Configuration (Strictly Administration OR School Developer) ---
func (h *SchoolAdminHandler) ListRoles(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var roles []models.RoleDefinition
	db.Order("category ASC, name ASC").Find(&roles)
	c.JSON(http.StatusOK, gin.H{"roles": roles})
}

func (h *SchoolAdminHandler) UpsertRole(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.RoleDefinition
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.UpdatedBy = claims.Email
	var existing models.RoleDefinition
	if db.Where("code = ?", req.Code).First(&existing).Error == nil {
		req.ID = existing.ID
		db.Save(&req)
	} else {
		db.Create(&req)
	}
	c.JSON(http.StatusOK, gin.H{"role": req})
}

// --- Branding & Theme Configuration (Administration OR School Developer) ---
func (h *SchoolAdminHandler) GetBranding(c *gin.Context) {
	org := middleware.GetTenantOrg(c)
	c.JSON(http.StatusOK, gin.H{"organization": org.Name, "branding": org.Branding})
}

func (h *SchoolAdminHandler) UpdateBranding(c *gin.Context) {
	org := middleware.GetTenantOrg(c)
	claims := middleware.GetClaims(c)
	var req models.OrganizationBranding
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.OrganizationID = org.ID
	req.UpdatedBy = claims.Email

	var existing models.OrganizationBranding
	if h.tm.MasterDB().Where("organization_id = ?", org.ID).First(&existing).Error == nil {
		req.ID = existing.ID
		// Preserve Back Office feature flags so school branding edits never unlock disabled modules
		req.CustomFlowsJSON = existing.CustomFlowsJSON
		h.tm.MasterDB().Save(&req)
	} else {
		h.tm.MasterDB().Create(&req)
	}
	c.JSON(http.StatusOK, gin.H{"message": "school branding & theme updated", "branding": req})
}

// --- School Developer Integrations (Email Provider & Future SMS Config) ---
func (h *SchoolAdminHandler) GetEmailConfig(c *gin.Context) {
	org := middleware.GetTenantOrg(c)
	var cfg models.OrganizationEmailConfig
	h.tm.MasterDB().Where("organization_id = ?", org.ID).First(&cfg)
	c.JSON(http.StatusOK, gin.H{"email_config": cfg})
}

func (h *SchoolAdminHandler) UpdateEmailConfig(c *gin.Context) {
	org := middleware.GetTenantOrg(c)
	var body struct {
		Provider      string `json:"provider"`
		SMTPHost      string `json:"smtp_host"`
		SMTPPort      int    `json:"smtp_port"`
		SMTPUsername  string `json:"smtp_username"`
		SMTPPassword  string `json:"smtp_password"`
		APIKey        string `json:"api_key"`
		FromEmail     string `json:"from_email"`
		FromName      string `json:"from_name"`
		UseTLS        bool   `json:"use_tls"`
		SMSProvider   string `json:"sms_provider"`
		SMSConfigJSON string `json:"sms_config_json"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var cfg models.OrganizationEmailConfig
	if h.tm.MasterDB().Where("organization_id = ?", org.ID).First(&cfg).Error != nil {
		cfg.OrganizationID = org.ID
	}
	cfg.Provider = body.Provider
	cfg.SMTPHost = body.SMTPHost
	cfg.SMTPPort = body.SMTPPort
	cfg.SMTPUsername = body.SMTPUsername
	if body.SMTPPassword != "" {
		cfg.SMTPPassword = body.SMTPPassword
	}
	if body.APIKey != "" {
		cfg.APIKey = body.APIKey
	}
	cfg.FromEmail = body.FromEmail
	cfg.FromName = body.FromName
	cfg.UseTLS = body.UseTLS
	if body.SMSProvider != "" {
		cfg.SMSProvider = body.SMSProvider
	}
	if body.SMSConfigJSON != "" {
		cfg.SMSConfigJSON = body.SMSConfigJSON
	}

	if cfg.ID == uuid.Nil {
		h.tm.MasterDB().Create(&cfg)
	} else {
		h.tm.MasterDB().Save(&cfg)
	}
	c.JSON(http.StatusOK, gin.H{"message": "email/SMS provider settings saved", "email_config": cfg})
}

func (h *SchoolAdminHandler) TestEmailConfig(c *gin.Context) {
	org := middleware.GetTenantOrg(c)
	var body struct {
		To string `json:"to" binding:"required,email"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var cfg models.OrganizationEmailConfig
	var cfgPtr *models.OrganizationEmailConfig
	if err := h.tm.MasterDB().Where("organization_id = ?", org.ID).First(&cfg).Error; err == nil {
		cfgPtr = &cfg
	}
	err := h.emailSvc.SendEmail(cfgPtr, body.To, fmt.Sprintf("[%s] Test Email Notification", org.Name), "Your school email provider (Resend) is working correctly!")
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "test email failed: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "test email dispatched successfully to " + body.To})
}

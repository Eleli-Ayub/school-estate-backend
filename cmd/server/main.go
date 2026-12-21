package main

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/database"
	"github.com/school-estate/school-estate-backend/internal/handlers"
	"github.com/school-estate/school-estate-backend/internal/middleware"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/services"
)

func main() {
	cfg := config.Load()

	masterDB, err := database.InitMasterDB(cfg)
	if err != nil {
		log.Fatalf("Failed to initialize master database: %v", err)
	}

	tm := database.NewTenantManager(masterDB, cfg)
	if cfg.SeedDemoSchool {
		if err := tm.SeedDemoSchool(); err != nil {
			log.Printf("[WARN] Seed demo school error: %v", err)
		}
	}

	emailSvc := services.NewEmailService(cfg)
	nginxSvc := services.NewNginxService(cfg.NginxConfigDir, cfg.BaseDomain)

	authH := handlers.NewAuthHandler(tm, cfg, emailSvc)
	backofficeH := handlers.NewBackOfficeHandler(tm, cfg, nginxSvc, emailSvc)
	adminH := handlers.NewSchoolAdminHandler(tm, emailSvc)
	academicH := handlers.NewAcademicHandler(emailSvc)
	financeH := handlers.NewFinanceHandler(emailSvc)
	estateH := handlers.NewEstateHandler(emailSvc)
	commH := handlers.NewCommunicationsHandler(tm, emailSvc)
	dataH := handlers.NewDataIOHandler(tm, cfg)
	crudH := handlers.NewCRUDHandler(tm)

	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.Default()
	if len(cfg.TrustedProxies) > 0 {
		_ = r.SetTrustedProxies(cfg.TrustedProxies)
	}
	r.Use(middleware.CORS())
	r.Use(middleware.AuditMiddleware(masterDB))

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "school-estate-backend"})
	})

	api := r.Group("/api/v1")
	{
		api.GET("/health", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"status": "ok", "base_domain": cfg.BaseDomain})
		})

		// Public branding & unified authentication endpoints
		api.GET("/public/branding", authH.PublicBranding)
		api.POST("/auth/login", authH.Login)
		api.POST("/auth/refresh", authH.Refresh)

		// Authenticated endpoints (JWT + Backend Session + Device Fingerprint enforced!)
		authed := api.Group("")
		authed.Use(middleware.RequireAuth(masterDB, cfg))
		{
			authed.POST("/auth/logout", authH.Logout)
			authed.POST("/auth/switch-role", authH.SwitchRole)
			authed.GET("/auth/me", authH.Me)
			authed.PUT("/auth/profile", authH.UpdateProfile)
			authed.PUT("/auth/password", authH.ChangePassword)
			authed.DELETE("/auth/sessions/:id", authH.RevokeSession)

			// Platform Owner Back Office (SUPER_ADMIN only)
			bo := authed.Group("/backoffice")
			bo.Use(middleware.RequireRoles(models.RoleSuperAdmin))
			{
				bo.GET("/overview", backofficeH.Overview)
				bo.GET("/organizations", backofficeH.ListOrganizations)
				bo.POST("/organizations", backofficeH.OnboardOrganization)
				bo.PUT("/organizations/:id", crudH.UpdateOrganization)
				bo.DELETE("/organizations/:id", crudH.DeleteOrganization)
				bo.PATCH("/organizations/:id/status", backofficeH.ToggleOrganizationStatus)
				bo.PUT("/organizations/:id/branding", backofficeH.UpdateOrganizationBranding)
				bo.GET("/organizations/:id/features", backofficeH.GetOrganizationFeatures)
				bo.PUT("/organizations/:id/features", backofficeH.UpdateOrganizationFeatures)
				bo.GET("/organizations/:id/entities", backofficeH.ListTenantEntities)
				bo.PATCH("/organizations/:id/entities/:type/:entityId/status", backofficeH.ToggleTenantEntityStatus)
				bo.GET("/audit-logs", backofficeH.GlobalAuditLogs)
				bo.POST("/test-email", func(c *gin.Context) {
					var body struct {
						To string `json:"to" binding:"required,email"`
					}
					if err := c.ShouldBindJSON(&body); err != nil {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
						return
					}
					if err := emailSvc.SendEmail(nil, body.To, "[School Estate] Resend Platform Email Test", "Your School Management System Resend email integration is active and working."); err != nil {
						c.JSON(http.StatusBadGateway, gin.H{"error": "test email failed: " + err.Error()})
						return
					}
					c.JSON(http.StatusOK, gin.H{"message": "platform test email dispatched via Resend to " + body.To})
				})
			}

			// Tenant-Scoped School Estate Endpoints
			tenant := authed.Group("")
			tenant.Use(middleware.ResolveTenant(tm, cfg.BaseDomain))
			tenant.Use(middleware.EnforceSchoolFeatures())
			{
				// Summary & Master Directory
				tenant.GET("/dashboard/summary", adminH.DashboardSummary)
				tenant.GET("/departments", adminH.ListDepartments)
				tenant.POST("/departments", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper), adminH.CreateDepartment)

				tenant.GET("/classes", adminH.ListClasses)
				tenant.POST("/classes", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment), adminH.CreateClass)

				tenant.GET("/units", adminH.ListUnits)
				tenant.POST("/units", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment), adminH.CreateUnit)

				tenant.GET("/staff", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance, models.RoleHeadOfDepartment, models.RoleDeveloper), adminH.ListStaff)
				tenant.POST("/staff", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper), adminH.CreateStaff)

				tenant.GET("/students", adminH.ListStudents)
				tenant.POST("/students", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment), adminH.CreateStudent)

				tenant.GET("/parents", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance, models.RoleHeadOfDepartment, models.RoleTeacher), adminH.ListParents)
				tenant.POST("/parents", middleware.RequireRoles(models.RoleAdmin), adminH.CreateParent)

				tenant.GET("/terms-scales", adminH.ListTermsAndScales)
				tenant.POST("/terms", middleware.RequireRoles(models.RoleAdmin), adminH.CreateTerm)

				// Roles & Branding & Developer Config (Strictly Administration OR School Developer)
				tenant.GET("/roles", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper), adminH.ListRoles)
				tenant.POST("/roles", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper), adminH.UpsertRole)
				tenant.GET("/branding", adminH.GetBranding)
				tenant.PUT("/branding", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper), adminH.UpdateBranding)

				tenant.GET("/developer/email-config", middleware.RequireRoles(models.RoleDeveloper, models.RoleAdmin), adminH.GetEmailConfig)
				tenant.PUT("/developer/email-config", middleware.RequireRoles(models.RoleDeveloper, models.RoleAdmin), adminH.UpdateEmailConfig)
				tenant.POST("/developer/email-config/test", middleware.RequireRoles(models.RoleDeveloper, models.RoleAdmin), adminH.TestEmailConfig)

				// Academics: Exams, Scheduling, Results, Report Cards, Assignments
				tenant.GET("/exams/series", academicH.ListExamSeries)
				tenant.POST("/exams/series", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment), academicH.CreateExamSeries)
				tenant.GET("/exams/papers", academicH.ListExamPapers)
				tenant.POST("/exams/papers", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment, models.RoleTeacher), academicH.ScheduleExamPaper)
				tenant.GET("/exams/results", academicH.ListExamResults)
				tenant.POST("/exams/results", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment, models.RoleTeacher), academicH.EnterExamResult)
				tenant.GET("/exams/report-cards/:studentId", academicH.StudentReportCard)

				tenant.GET("/assignments", academicH.ListAssignments)
				tenant.POST("/assignments", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment, models.RoleTeacher), academicH.CreateAssignment)
				tenant.POST("/assignments/:id/submit", middleware.RequireRoles(models.RoleStudent), academicH.SubmitAssignment)
				tenant.GET("/assignments/:id/submissions", academicH.ListSubmissions)
				tenant.POST("/assignments/submissions/:subId/grade", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment, models.RoleTeacher), academicH.GradeSubmission)

				// Finance & 2-Step Maker-Checker Approvals
				tenant.GET("/finance/fee-structures", financeH.ListFeeStructures)
				tenant.POST("/finance/fee-structures", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), financeH.CreateFeeStructure)
				tenant.GET("/finance/invoices", financeH.ListInvoices)
				tenant.POST("/finance/invoices", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), financeH.CreateInvoice)
				tenant.GET("/finance/payments", financeH.ListPayments)
				tenant.POST("/finance/payments", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), financeH.RecordPayment)
				tenant.GET("/finance/fee-returns", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), financeH.ListFeeReturns)
				tenant.POST("/finance/fee-returns", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), financeH.RequestFeeReturn)
				tenant.GET("/finance/savings", financeH.ListStudentSavings)
				tenant.POST("/finance/savings/transactions", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), financeH.CreateSavingsTransaction)
				tenant.GET("/finance/approvals", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance, models.RoleHeadOfDepartment), financeH.ListApprovals)
				tenant.POST("/finance/approvals", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance, models.RoleHeadOfDepartment), financeH.CreateApprovalRequest)
				tenant.POST("/finance/approvals/:id/decide", middleware.RequireRoles(models.RoleFinance, models.RoleAdmin), financeH.DecideApproval)

				// Full Estate Management & HoD Operations
				tenant.GET("/estate/overview", estateH.EstateOverview)
				tenant.POST("/estate/facilities", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff, models.RoleHeadOfDepartment), estateH.CreateFacility)
				tenant.POST("/estate/assets", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance, models.RoleNonTeachingStaff), estateH.CreateAsset)
				tenant.POST("/estate/maintenance", estateH.CreateMaintenanceTicket)
				tenant.PATCH("/estate/maintenance/:id", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff, models.RoleHeadOfDepartment), estateH.UpdateMaintenanceStatus)
				tenant.POST("/estate/dormitories", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff), estateH.CreateDormitory)
				tenant.POST("/estate/bed-allocations", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff), estateH.AllocateBed)
				tenant.POST("/estate/leave-outs", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff, models.RoleTeacher), estateH.CreateLeaveOut)
				tenant.POST("/estate/vehicles", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff), estateH.CreateVehicle)
				tenant.POST("/estate/routes", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff), estateH.CreateTransportRoute)
				tenant.POST("/estate/library/books", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff, models.RoleTeacher), estateH.CreateLibraryBook)
				tenant.POST("/estate/library/loans", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff, models.RoleTeacher), estateH.IssueLibraryLoan)
				tenant.POST("/estate/clinic/visits", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff), estateH.RecordClinicVisit)
				tenant.POST("/estate/cafeteria/meals", middleware.RequireRoles(models.RoleAdmin, models.RoleNonTeachingStaff), estateH.CreateMealPlan)
				tenant.GET("/estate/events", estateH.ListEvents)
				tenant.POST("/estate/events", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment, models.RoleFinance, models.RoleTeacher), estateH.CreateEvent)
				tenant.POST("/estate/clubs", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment, models.RoleTeacher), estateH.CreateClub)
				tenant.GET("/estate/department-tasks", estateH.ListDepartmentTasks)
				tenant.POST("/estate/department-tasks", middleware.RequireRoles(models.RoleAdmin, models.RoleHeadOfDepartment), estateH.CreateDepartmentTask)
				tenant.PATCH("/estate/department-tasks/:id", estateH.UpdateDepartmentTaskStatus)

				// Secure Imports (Malware Scanned), Legacy Postgres Migration, PDF/DOCX/XLSX Exports & Audit Logs
				tenant.POST("/imports/:entity", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance, models.RoleDeveloper), dataH.UploadExcelImport)
				tenant.GET("/imports/templates/:entity", dataH.DownloadTemplate)
				tenant.POST("/imports/legacy-postgres/inspect", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper), dataH.InspectLegacyPostgres)
				tenant.POST("/imports/legacy-postgres/execute", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper), dataH.ExecuteLegacyPostgresImport)
				tenant.GET("/exports/:entity", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance, models.RoleHeadOfDepartment, models.RoleDeveloper, models.RoleTeacher), dataH.ExportData)
				tenant.GET("/audit-logs", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper, models.RoleFinance), dataH.TenantAuditLogs)

				// Full Update (PUT) & Delete (DELETE) CRUD across all domains (Back Office SUPER_ADMIN + School Admin/Developer)
				fullCrudGuard := middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper)
				tenant.PUT("/students/:id", fullCrudGuard, crudH.UpdateStudent)
				tenant.DELETE("/students/:id", fullCrudGuard, crudH.DeleteStudent)
				tenant.PUT("/staff/:id", fullCrudGuard, crudH.UpdateStaff)
				tenant.DELETE("/staff/:id", fullCrudGuard, crudH.DeleteStaff)
				tenant.PUT("/parents/:id", fullCrudGuard, crudH.UpdateParent)
				tenant.DELETE("/parents/:id", fullCrudGuard, crudH.DeleteParent)
				tenant.PUT("/departments/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.Department{} }, "name", "code", "category", "description", "budget_limit", "head_staff_id", "is_active"))
				tenant.DELETE("/departments/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.Department{} }))
				tenant.PUT("/classes/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.ClassRoom{} }, "name", "grade_level", "stream", "academic_year", "class_teacher_id", "room_number", "capacity", "is_active"))
				tenant.DELETE("/classes/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.ClassRoom{} }))
				tenant.PUT("/units/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.UnitSubject{} }, "code", "name", "department_id", "class_id", "teacher_id", "credits", "schedule_info", "is_active"))
				tenant.DELETE("/units/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.UnitSubject{} }))
				tenant.PUT("/exams/papers/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.ExamPaper{} }, "title", "venue", "duration_mins", "max_score", "scheduled_at"))
				tenant.DELETE("/exams/papers/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.ExamPaper{} }))
				tenant.PUT("/exams/results/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.ExamResult{} }, "score", "max_score", "percentage", "grade", "remarks"))
				tenant.DELETE("/exams/results/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.ExamResult{} }))
				tenant.PUT("/assignments/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.Assignment{} }, "title", "description", "max_score", "due_date", "status"))
				tenant.DELETE("/assignments/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.Assignment{} }))
				tenant.PUT("/finance/fee-structures/:id", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), crudH.UpdateRecord(func() interface{} { return &models.FeeStructure{} }, "title", "category", "amount", "currency", "academic_year", "status"))
				tenant.DELETE("/finance/fee-structures/:id", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), crudH.DeleteRecord(func() interface{} { return &models.FeeStructure{} }))
				tenant.PUT("/finance/invoices/:id", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), crudH.UpdateRecord(func() interface{} { return &models.FeeInvoice{} }, "description", "term_name", "total_amount", "paid_amount", "balance", "status"))
				tenant.DELETE("/finance/invoices/:id", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), crudH.DeleteRecord(func() interface{} { return &models.FeeInvoice{} }))
				tenant.DELETE("/finance/approvals/:id", middleware.RequireRoles(models.RoleAdmin, models.RoleFinance), crudH.DeleteRecord(func() interface{} { return &models.ApprovalRequest{} }))
				tenant.PUT("/estate/library/books/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.LibraryBook{} }, "isbn", "title", "author", "category", "total_copies", "available_copies", "shelf_location"))
				tenant.DELETE("/estate/library/books/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.LibraryBook{} }))
				tenant.DELETE("/estate/library/loans/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.LibraryLoan{} }))
				tenant.PUT("/estate/vehicles/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.Vehicle{} }, "plate_number", "model", "capacity", "mileage_km", "status"))
				tenant.DELETE("/estate/vehicles/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.Vehicle{} }))
				tenant.PUT("/estate/routes/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.TransportRoute{} }, "name", "vehicle_id", "stops", "term_fee", "pickup_time", "is_active"))
				tenant.DELETE("/estate/routes/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.TransportRoute{} }))
				tenant.PUT("/estate/dormitories/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.Dormitory{} }, "name", "gender", "capacity", "occupied_beds", "is_active"))
				tenant.DELETE("/estate/dormitories/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.Dormitory{} }))
				tenant.DELETE("/estate/bed-allocations/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.BedAllocation{} }))
				tenant.PUT("/estate/facilities/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.Facility{} }, "name", "code", "category", "location", "capacity", "condition", "is_available"))
				tenant.DELETE("/estate/facilities/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.Facility{} }))
				tenant.PUT("/estate/assets/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.AssetItem{} }, "asset_tag", "name", "category", "quantity", "unit_cost", "condition", "assigned_to"))
				tenant.DELETE("/estate/assets/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.AssetItem{} }))
				tenant.DELETE("/estate/maintenance/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.MaintenanceTicket{} }))
				tenant.DELETE("/estate/clinic/visits/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.ClinicVisit{} }))
				tenant.PUT("/estate/cafeteria/meals/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.CafeteriaMealPlan{} }, "day_of_week", "meal_type", "menu_items", "calories", "cost_per_day"))
				tenant.DELETE("/estate/cafeteria/meals/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.CafeteriaMealPlan{} }))
				tenant.PUT("/estate/events/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.SchoolEvent{} }, "title", "description", "venue", "estimated_budget", "category", "finance_status"))
				tenant.DELETE("/estate/events/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.SchoolEvent{} }))
				tenant.PUT("/estate/clubs/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.ClubSport{} }, "name", "category", "meeting_day", "member_count", "annual_budget"))
				tenant.DELETE("/estate/clubs/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.ClubSport{} }))
				tenant.PUT("/estate/department-tasks/:id", fullCrudGuard, crudH.UpdateRecord(func() interface{} { return &models.DepartmentTask{} }, "title", "description", "priority", "status"))
				tenant.DELETE("/estate/department-tasks/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.DepartmentTask{} }))
				tenant.DELETE("/roles/:id", fullCrudGuard, crudH.DeleteRecord(func() interface{} { return &models.RoleDefinition{} }))

				// Communications & Invitations (Resend-powered invites & school-wide / targeted broadcasts)
				tenant.POST("/communications/invite", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper, models.RoleHeadOfDepartment), commH.InviteUser)
				tenant.POST("/communications/send", middleware.RequireRoles(models.RoleAdmin, models.RoleDeveloper, models.RoleHeadOfDepartment, models.RoleFinance, models.RoleTeacher), commH.SendCommunication)
			}
		}
	}

	log.Printf("School Estate Backend listening on :%s (base_domain=%s, clamav=%v)", cfg.Port, cfg.BaseDomain, cfg.ClamAVEnabled)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Server exited: %v", err)
	}
}

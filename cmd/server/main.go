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

	emailSvc := services.NewEmailService()
	nginxSvc := services.NewNginxService(cfg.NginxConfigDir, cfg.BaseDomain)

	authH := handlers.NewAuthHandler(tm, cfg)
	backofficeH := handlers.NewBackOfficeHandler(tm, cfg, nginxSvc)
	adminH := handlers.NewSchoolAdminHandler(tm, emailSvc)
	academicH := handlers.NewAcademicHandler()
	financeH := handlers.NewFinanceHandler()
	estateH := handlers.NewEstateHandler()
	dataH := handlers.NewDataIOHandler(tm, cfg)

	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.Default()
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
				bo.PATCH("/organizations/:id/status", backofficeH.ToggleOrganizationStatus)
				bo.PUT("/organizations/:id/branding", backofficeH.UpdateOrganizationBranding)
				bo.GET("/organizations/:id/entities", backofficeH.ListTenantEntities)
				bo.PATCH("/organizations/:id/entities/:type/:entityId/status", backofficeH.ToggleTenantEntityStatus)
				bo.GET("/audit-logs", backofficeH.GlobalAuditLogs)
			}

			// Tenant-Scoped School Estate Endpoints
			tenant := authed.Group("")
			tenant.Use(middleware.ResolveTenant(tm, cfg.BaseDomain))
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
			}
		}
	}

	log.Printf("School Estate Backend listening on :%s (base_domain=%s, clamav=%v)", cfg.Port, cfg.BaseDomain, cfg.ClamAVEnabled)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Server exited: %v", err)
	}
}

package handlers

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/middleware"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/services"
)

type EstateHandler struct {
	emailSvc *services.EmailService
}

func NewEstateHandler(emailSvc *services.EmailService) *EstateHandler {
	return &EstateHandler{emailSvc: emailSvc}
}

// --- Facilities, Assets & Maintenance ---
func (h *EstateHandler) EstateOverview(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var facilities []models.Facility
	var assets []models.AssetItem
	var tickets []models.MaintenanceTicket
	var dorms []models.Dormitory
	var allocations []models.BedAllocation
	var leaveOuts []models.HostelLeaveOut
	var vehicles []models.Vehicle
	var routes []models.TransportRoute
	var books []models.LibraryBook
	var loans []models.LibraryLoan
	var clinic []models.ClinicVisit
	var meals []models.CafeteriaMealPlan
	var events []models.SchoolEvent
	var clubs []models.ClubSport
	var tasks []models.DepartmentTask

	db.Order("name ASC").Find(&facilities)
	db.Order("created_at DESC").Find(&assets)
	db.Order("created_at DESC").Find(&tickets)
	db.Order("name ASC").Find(&dorms)
	db.Preload("Dormitory").Preload("Student").Order("created_at DESC").Find(&allocations)
	db.Preload("Student").Order("created_at DESC").Find(&leaveOuts)
	db.Order("plate_number ASC").Find(&vehicles)
	db.Preload("Vehicle").Order("name ASC").Find(&routes)
	db.Order("title ASC").Find(&books)
	db.Preload("Book").Preload("Student").Order("issued_at DESC").Find(&loans)
	db.Preload("Student").Order("visited_at DESC").Find(&clinic)
	db.Order("day_of_week ASC").Find(&meals)
	db.Preload("Department").Order("start_time DESC").Find(&events)
	db.Order("name ASC").Find(&clubs)
	db.Preload("Department").Preload("AssignedTo").Order("created_at DESC").Find(&tasks)

	c.JSON(http.StatusOK, gin.H{
		"facilities":      facilities,
		"assets":          assets,
		"maintenance":     tickets,
		"dormitories":     dorms,
		"bed_allocations": allocations,
		"leave_outs":      leaveOuts,
		"vehicles":        vehicles,
		"routes":          routes,
		"library_books":   books,
		"library_loans":   loans,
		"clinic_visits":   clinic,
		"cafeteria_meals": meals,
		"events":          events,
		"clubs":           clubs,
		"department_tasks": tasks,
	})
}

func (h *EstateHandler) CreateFacility(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.Facility
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"facility": req})
}

func (h *EstateHandler) CreateAsset(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.AssetItem
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"asset": req})
}

func (h *EstateHandler) CreateMaintenanceTicket(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.MaintenanceTicket
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	req.ReportedByID = uid
	if req.Status == "" {
		req.Status = "OPEN"
	}
	db.Create(&req)

	// If maintenance cost > 0, optionally submit to Finance 2-step approval
	if req.EstimatedCost > 0 {
		db.Create(&models.ApprovalRequest{
			Category:      "RESOURCE_PROCUREMENT",
			ReferenceID:   req.ID.String(),
			Title:         fmt.Sprintf("Maintenance Work Order: %s", req.Title),
			Description:   req.Description,
			Amount:        req.EstimatedCost,
			RequesterID:   uid,
			RequesterName: claims.FullName,
			RequesterRole: claims.Role,
			Status:        "PENDING",
		})
	}
	c.JSON(http.StatusCreated, gin.H{"ticket": req})
}

func (h *EstateHandler) UpdateMaintenanceStatus(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var body struct {
		Status string `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Model(&models.MaintenanceTicket{}).Where("id = ?", c.Param("id")).Update("status", body.Status)
	c.JSON(http.StatusOK, gin.H{"message": "ticket status updated"})
}

// --- Boarding / Hostels ---
func (h *EstateHandler) CreateDormitory(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.Dormitory
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"dormitory": req})
}

func (h *EstateHandler) AllocateBed(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.BedAllocation
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	db.Model(&models.Dormitory{}).Where("id = ?", req.DormitoryID).UpdateColumn("occupied_beds", db.Raw("occupied_beds + 1"))
	c.JSON(http.StatusCreated, gin.H{"allocation": req})
}

func (h *EstateHandler) CreateLeaveOut(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.HostelLeaveOut
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	req.ApprovedBy = &uid
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"leave_out": req})
}

// --- Transport ---
func (h *EstateHandler) CreateVehicle(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.Vehicle
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"vehicle": req})
}

func (h *EstateHandler) CreateTransportRoute(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.TransportRoute
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"route": req})
}

// --- Campus Services (Library, Clinic, Cafeteria) ---
func (h *EstateHandler) CreateLibraryBook(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.LibraryBook
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.AvailableCopies == 0 {
		req.AvailableCopies = req.TotalCopies
	}
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"book": req})
}

func (h *EstateHandler) IssueLibraryLoan(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.LibraryLoan
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.IssuedAt.IsZero() {
		req.IssuedAt = time.Now().UTC()
	}
	if req.DueAt.IsZero() {
		req.DueAt = req.IssuedAt.AddDate(0, 0, 14)
	}
	req.Status = "BORROWED"
	db.Create(&req)
	db.Model(&models.LibraryBook{}).Where("id = ? AND available_copies > 0", req.BookID).UpdateColumn("available_copies", db.Raw("available_copies - 1"))
	c.JSON(http.StatusCreated, gin.H{"loan": req})
}

func (h *EstateHandler) RecordClinicVisit(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.ClinicVisit
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.VisitedAt.IsZero() {
		req.VisitedAt = time.Now().UTC()
	}
	db.Create(&req)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		var stu models.Student
		db.First(&stu, "id = ?", req.StudentID)
		recipients := parentEmailsForStudent(db, req.StudentID)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
			fmt.Sprintf("[%s] School Clinic Notice — %s", orgDisplayName(org), stu.FullName),
			fmt.Sprintf("Your child %s visited the school clinic on %s.\n\nSymptoms: %s\nTreatment Given: %s\nAttended By: %s\n\nPlease contact the school nurse if you have any questions.",
				stu.FullName, req.VisitedAt.Format(time.RFC1123), req.Symptoms, req.Treatment, req.AttendedBy))
	}
	c.JSON(http.StatusCreated, gin.H{"clinic_visit": req})
}

func (h *EstateHandler) CreateMealPlan(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.CafeteriaMealPlan
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"meal_plan": req})
}

// --- School Events (Automatically linked to Finance 2-Step Approval when budget > 0!) ---
func (h *EstateHandler) ListEvents(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var events []models.SchoolEvent
	db.Preload("Department").Order("start_time DESC").Find(&events)
	c.JSON(http.StatusOK, gin.H{"events": events})
}

func (h *EstateHandler) CreateEvent(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.SchoolEvent
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	req.OrganizedByID = uid
	req.OrganizerName = claims.FullName
	if req.EstimatedBudget > 0 {
		req.FinanceStatus = "PENDING_FINANCE"
	} else {
		req.FinanceStatus = "NOT_REQUIRED"
	}
	db.Create(&req)

	var approval *models.ApprovalRequest
	if req.EstimatedBudget > 0 {
		a := models.ApprovalRequest{
			Category:      "EVENT_BUDGET",
			ReferenceID:   req.ID.String(),
			Title:         fmt.Sprintf("Event Budget: %s", req.Title),
			Description:   req.Description,
			Amount:        req.EstimatedBudget,
			DepartmentID:  req.DepartmentID,
			RequesterID:   uid,
			RequesterName: claims.FullName,
			RequesterRole: claims.Role,
			Status:        "PENDING",
		}
		db.Create(&a)
		db.Model(&req).Update("approval_id", a.ID)
		approval = &a
	}

	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		if approval != nil {
			h.emailSvc.SendBulkAsync(orgEmailCfg(org), financeAndAdminEmails(db),
				fmt.Sprintf("[%s] Event Budget Approval Required: %s", orgDisplayName(org), req.Title),
				fmt.Sprintf("A new event requires 2-step finance budget approval.\n\nEvent: %s\nOrganizer: %s\nVenue: %s\nEstimated Budget: %.2f\n\nReview at %s",
					req.Title, claims.FullName, req.Venue, req.EstimatedBudget, h.emailSvc.WebURL()))
		} else {
			h.emailSvc.SendBulkAsync(orgEmailCfg(org), activeEmailsByAudience(db, "ALL_STAFF", nil),
				fmt.Sprintf("[%s] Notice Board: %s", orgDisplayName(org), req.Title),
				fmt.Sprintf("%s\n\nVenue: %s\nPosted by: %s\n\nDetails: %s\n\nPortal: %s",
					req.Title, req.Venue, claims.FullName, req.Description, h.emailSvc.WebURL()))
		}
	}

	c.JSON(http.StatusCreated, gin.H{"event": req, "approval_request": approval})
}

func (h *EstateHandler) CreateClub(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.ClubSport
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Create(&req)
	c.JSON(http.StatusCreated, gin.H{"club": req})
}

// --- HoD Department Tasks / Duties ---
func (h *EstateHandler) ListDepartmentTasks(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("Department").Preload("AssignedTo").Order("created_at DESC")
	if claims.Role == models.RoleNonTeachingStaff || claims.Role == models.RoleTeacher {
		q = q.Where("assigned_to_id = ?", claims.TenantUserID)
	}
	var tasks []models.DepartmentTask
	q.Find(&tasks)
	c.JSON(http.StatusOK, gin.H{"tasks": tasks})
}

func (h *EstateHandler) CreateDepartmentTask(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.DepartmentTask
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	req.AssignedByID = uid
	if req.Status == "" {
		req.Status = "ASSIGNED"
	}
	db.Create(&req)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		if assigneeEmail := staffEmailByID(db, req.AssignedToID); assigneeEmail != "" {
			h.emailSvc.SendAsync(orgEmailCfg(org), assigneeEmail,
				fmt.Sprintf("[%s] New Department Duty Assigned: %s", orgDisplayName(org), req.Title),
				fmt.Sprintf("You have been assigned a department duty by %s.\n\nTask: %s\nPriority: %s\nDetails: %s\n\nView and update status at %s",
					claims.FullName, req.Title, req.Priority, req.Description, h.emailSvc.WebURL()))
		}
	}
	c.JSON(http.StatusCreated, gin.H{"task": req})
}

func (h *EstateHandler) UpdateDepartmentTaskStatus(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var body struct {
		Status string `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Model(&models.DepartmentTask{}).Where("id = ?", c.Param("id")).Update("status", body.Status)
	c.JSON(http.StatusOK, gin.H{"message": "task status updated"})
}

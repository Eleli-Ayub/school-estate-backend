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
	"gorm.io/gorm"
)

type AcademicHandler struct {
	emailSvc *services.EmailService
}

func NewAcademicHandler(emailSvc *services.EmailService) *AcademicHandler {
	return &AcademicHandler{emailSvc: emailSvc}
}

// --- Exams & Scheduling ---
func (h *AcademicHandler) ListExamSeries(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var items []models.ExamSeries
	db.Preload("Term").Order("start_date DESC").Find(&items)
	c.JSON(http.StatusOK, gin.H{"exam_series": items})
}

func (h *AcademicHandler) CreateExamSeries(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.ExamSeries
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	req.CreatedByID = uid
	if req.Status == "" {
		req.Status = "SCHEDULED"
	}
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"exam_series": req})
}

func (h *AcademicHandler) ListExamPapers(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("ExamSeries").Preload("ClassRoom").Preload("Unit").Preload("Invigilator").Order("scheduled_at ASC")

	if seriesID := c.Query("exam_series_id"); seriesID != "" {
		q = q.Where("exam_series_id = ?", seriesID)
	}
	if classID := c.Query("class_id"); classID != "" {
		q = q.Where("class_id = ?", classID)
	}

	switch claims.Role {
	case models.RoleStudent:
		var stu models.Student
		if db.First(&stu, "id = ?", claims.TenantUserID).Error == nil && stu.ClassID != nil {
			q = q.Where("class_id = ?", *stu.ClassID)
		}
	case models.RoleParent:
		classIDs := getParentChildrenClassIDs(db, claims.TenantUserID)
		if len(classIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"exam_papers": []models.ExamPaper{}})
			return
		}
		q = q.Where("class_id IN ?", classIDs)
	case models.RoleTeacher:
		classIDs, unitIDs := getTeacherScope(db, claims.TenantUserID)
		if len(classIDs) > 0 && len(unitIDs) > 0 {
			q = q.Where("class_id IN ? OR unit_id IN ?", classIDs, unitIDs)
		} else if len(classIDs) > 0 {
			q = q.Where("class_id IN ?", classIDs)
		} else if len(unitIDs) > 0 {
			q = q.Where("unit_id IN ?", unitIDs)
		} else {
			c.JSON(http.StatusOK, gin.H{"exam_papers": []models.ExamPaper{}})
			return
		}
	}

	var papers []models.ExamPaper
	q.Find(&papers)
	c.JSON(http.StatusOK, gin.H{"exam_papers": papers})
}

func (h *AcademicHandler) ScheduleExamPaper(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.ExamPaper
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.MaxScore <= 0 {
		req.MaxScore = 100
	}
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		var unit models.UnitSubject
		db.First(&unit, "id = ?", req.UnitID)
		recipients := studentAndParentEmailsForClass(db, req.ClassID)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
			fmt.Sprintf("[%s] Exam Paper Scheduled: %s", orgDisplayName(org), unit.Name),
			fmt.Sprintf("An exam paper has been scheduled.\n\nSubject: %s\nDate & Time: %s\nDuration: %d minutes\nVenue: %s\nMax Score: %.0f\n\nView full exam timetable at %s",
				unit.Name, req.ScheduledAt.Format(time.RFC1123), req.DurationMins, req.Venue, req.MaxScore, h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusCreated, gin.H{"exam_paper": req})
}

// --- Exam Results & Report Cards (Strict Class Teacher vs Subject Teacher Scoping!) ---
func (h *AcademicHandler) ListExamResults(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("ExamPaper").Preload("ExamSeries").Preload("Unit").Preload("Student").Order("created_at DESC")

	if studentID := c.Query("student_id"); studentID != "" {
		q = q.Where("student_id = ?", studentID)
	}
	if seriesID := c.Query("exam_series_id"); seriesID != "" {
		q = q.Where("exam_series_id = ?", seriesID)
	}
	if unitID := c.Query("unit_id"); unitID != "" {
		q = q.Where("unit_id = ?", unitID)
	}

	switch claims.Role {
	case models.RoleStudent:
		q = q.Where("student_id = ?", claims.TenantUserID)
	case models.RoleParent:
		childIDs := getParentChildrenIDs(db, claims.TenantUserID)
		if len(childIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"results": []models.ExamResult{}})
			return
		}
		q = q.Where("student_id IN ?", childIDs)
	case models.RoleTeacher:
		// Class teacher sees ALL results in their class; Subject teacher sees ONLY results for their unit!
		classIDs, unitIDs := getTeacherScope(db, claims.TenantUserID)
		if len(classIDs) > 0 && len(unitIDs) > 0 {
			q = q.Where("class_id IN ? OR unit_id IN ?", classIDs, unitIDs)
		} else if len(classIDs) > 0 {
			q = q.Where("class_id IN ?", classIDs)
		} else if len(unitIDs) > 0 {
			q = q.Where("unit_id IN ?", unitIDs)
		} else {
			c.JSON(http.StatusOK, gin.H{"results": []models.ExamResult{}})
			return
		}
	}

	var results []models.ExamResult
	q.Find(&results)
	c.JSON(http.StatusOK, gin.H{"results": results})
}

func (h *AcademicHandler) EnterExamResult(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req struct {
		ExamPaperID uuid.UUID `json:"exam_paper_id" binding:"required"`
		StudentID   uuid.UUID `json:"student_id" binding:"required"`
		Score       float64   `json:"score" binding:"gte=0"`
		Remarks     string    `json:"remarks"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var paper models.ExamPaper
	if err := db.First(&paper, "id = ?", req.ExamPaperID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "exam paper not found"})
		return
	}

	// Enforce subject-teacher scoping when entering marks
	if claims.Role == models.RoleTeacher {
		classIDs, unitIDs := getTeacherScope(db, claims.TenantUserID)
		allowed := containsUUID(classIDs, paper.ClassID) || containsUUID(unitIDs, paper.UnitID)
		if !allowed {
			c.JSON(http.StatusForbidden, gin.H{"error": "you can only enter marks for your assigned unit or class"})
			return
		}
	}

	maxScore := paper.MaxScore
	if maxScore <= 0 {
		maxScore = 100
	}
	pct := (req.Score / maxScore) * 100
	grade := resolveGrade(db, pct)
	enteredBy, _ := uuid.Parse(claims.TenantUserID)

	var existing models.ExamResult
	if db.Where("exam_paper_id = ? AND student_id = ?", paper.ID, req.StudentID).First(&existing).Error == nil {
		existing.Score = req.Score
		existing.Percentage = pct
		existing.Grade = grade
		existing.Remarks = req.Remarks
		existing.EnteredByID = enteredBy
		db.Save(&existing)
		c.JSON(http.StatusOK, gin.H{"result": existing})
		return
	}

	res := models.ExamResult{
		ExamPaperID:  paper.ID,
		ExamSeriesID: paper.ExamSeriesID,
		ClassID:      paper.ClassID,
		UnitID:       paper.UnitID,
		StudentID:    req.StudentID,
		Score:        req.Score,
		MaxScore:     maxScore,
		Percentage:   pct,
		Grade:        grade,
		Remarks:      req.Remarks,
		EnteredByID:  enteredBy,
	}
	db.Create(&res)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		var stu models.Student
		var unit models.UnitSubject
		db.First(&stu, "id = ?", req.StudentID)
		db.First(&unit, "id = ?", paper.UnitID)
		recipients := append([]string{stu.Email}, parentEmailsForStudent(db, stu.ID)...)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
			fmt.Sprintf("[%s] Exam Result Published: %s (%s)", orgDisplayName(org), stu.FullName, unit.Name),
			fmt.Sprintf("Exam results have been published for %s.\n\nSubject: %s\nScore: %.1f / %.1f (%.1f%%)\nGrade: %s\nRemarks: %s\n\nView full report card at %s",
				stu.FullName, unit.Name, res.Score, res.MaxScore, res.Percentage, res.Grade, res.Remarks, h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusCreated, gin.H{"result": res})
}

// StudentReportCard computes a comprehensive academic report card for a student.
func (h *AcademicHandler) StudentReportCard(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	studentID := c.Param("studentId")

	if claims.Role == models.RoleStudent && claims.TenantUserID != studentID {
		c.JSON(http.StatusForbidden, gin.H{"error": "students can only view their own report card"})
		return
	}
	if claims.Role == models.RoleParent {
		childIDs := getParentChildrenIDs(db, claims.TenantUserID)
		sid, _ := uuid.Parse(studentID)
		if !containsUUID(childIDs, sid) {
			c.JSON(http.StatusForbidden, gin.H{"error": "parents can only view report cards of their linked children"})
			return
		}
	}

	var stu models.Student
	if err := db.Preload("ClassRoom").First(&stu, "id = ?", studentID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "student not found"})
		return
	}

	var results []models.ExamResult
	q := db.Preload("ExamSeries").Preload("ExamPaper").Preload("Unit").Where("student_id = ?", stu.ID)
	if seriesID := c.Query("exam_series_id"); seriesID != "" {
		q = q.Where("exam_series_id = ?", seriesID)
	}
	q.Find(&results)

	var totalPct float64
	for _, r := range results {
		totalPct += r.Percentage
	}
	avgPct := 0.0
	if len(results) > 0 {
		avgPct = totalPct / float64(len(results))
	}
	overallGrade := resolveGrade(db, avgPct)

	c.JSON(http.StatusOK, gin.H{
		"student":       stu,
		"results":       results,
		"average_score": avgPct,
		"overall_grade": overallGrade,
		"subject_count": len(results),
	})
}

// --- Assignments (Create by Teachers/Admins, Submit by Students, Grade by Teachers) ---
func (h *AcademicHandler) ListAssignments(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("ClassRoom").Preload("Unit").Order("due_date DESC")

	switch claims.Role {
	case models.RoleStudent:
		var stu models.Student
		if db.First(&stu, "id = ?", claims.TenantUserID).Error == nil && stu.ClassID != nil {
			q = q.Where("class_id = ?", *stu.ClassID)
		}
	case models.RoleParent:
		classIDs := getParentChildrenClassIDs(db, claims.TenantUserID)
		if len(classIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"assignments": []models.Assignment{}})
			return
		}
		q = q.Where("class_id IN ?", classIDs)
	case models.RoleTeacher:
		classIDs, unitIDs := getTeacherScope(db, claims.TenantUserID)
		if len(classIDs) > 0 && len(unitIDs) > 0 {
			q = q.Where("class_id IN ? OR unit_id IN ?", classIDs, unitIDs)
		} else if len(classIDs) > 0 {
			q = q.Where("class_id IN ?", classIDs)
		} else if len(unitIDs) > 0 {
			q = q.Where("unit_id IN ?", unitIDs)
		}
	}

	var assignments []models.Assignment
	q.Find(&assignments)
	c.JSON(http.StatusOK, gin.H{"assignments": assignments})
}

func (h *AcademicHandler) CreateAssignment(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.Assignment
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	req.CreatedByID = uid
	if req.MaxScore <= 0 {
		req.MaxScore = 100
	}
	if req.Status == "" {
		req.Status = "OPEN"
	}
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		recipients := studentAndParentEmailsForClass(db, req.ClassID)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
			fmt.Sprintf("[%s] New Assignment: %s", orgDisplayName(org), req.Title),
			fmt.Sprintf("A new assignment has been posted.\n\nTitle: %s\nDue Date: %s\nMax Score: %.0f\nDetails: %s\n\nSubmit online or via mobile app: %s",
				req.Title, req.DueDate.Format(time.RFC1123), req.MaxScore, req.Description, h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusCreated, gin.H{"assignment": req})
}

func (h *AcademicHandler) SubmitAssignment(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	assignID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid assignment id"})
		return
	}

	var body struct {
		ContentText   string `json:"content_text" binding:"required"`
		AttachmentURL string `json:"attachment_url"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var assign models.Assignment
	if err := db.First(&assign, "id = ?", assignID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "assignment not found"})
		return
	}

	stuID, _ := uuid.Parse(claims.TenantUserID)
	now := time.Now().UTC()
	status := "SUBMITTED"
	if now.After(assign.DueDate) {
		status = "LATE"
	}

	var existing models.AssignmentSubmission
	if db.Where("assignment_id = ? AND student_id = ?", assignID, stuID).First(&existing).Error == nil {
		existing.ContentText = body.ContentText
		existing.AttachmentURL = body.AttachmentURL
		existing.SubmittedAt = now
		existing.Status = status
		db.Save(&existing)
		c.JSON(http.StatusOK, gin.H{"submission": existing})
		return
	}

	sub := models.AssignmentSubmission{
		AssignmentID:  assignID,
		StudentID:     stuID,
		ContentText:   body.ContentText,
		AttachmentURL: body.AttachmentURL,
		SubmittedAt:   now,
		Status:        status,
	}
	db.Create(&sub)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		if teacherEmail := staffEmailByID(db, assign.CreatedByID); teacherEmail != "" {
			h.emailSvc.SendAsync(orgEmailCfg(org), teacherEmail,
				fmt.Sprintf("[%s] Assignment Submitted: %s", orgDisplayName(org), assign.Title),
				fmt.Sprintf("Student %s submitted assignment \"%s\" (%s).\n\nReview and grade at %s",
					claims.FullName, assign.Title, status, h.emailSvc.WebURL()))
		}
	}
	c.JSON(http.StatusCreated, gin.H{"submission": sub})
}

func (h *AcademicHandler) ListSubmissions(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	assignID := c.Param("id")
	q := db.Preload("Student").Where("assignment_id = ?", assignID)
	if claims.Role == models.RoleStudent {
		q = q.Where("student_id = ?", claims.TenantUserID)
	}
	var subs []models.AssignmentSubmission
	q.Order("submitted_at DESC").Find(&subs)
	c.JSON(http.StatusOK, gin.H{"submissions": subs})
}

func (h *AcademicHandler) GradeSubmission(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	subID := c.Param("subId")
	var body struct {
		Score    float64 `json:"score" binding:"gte=0"`
		Feedback string  `json:"feedback"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var sub models.AssignmentSubmission
	if err := db.First(&sub, "id = ?", subID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		return
	}
	graderID, _ := uuid.Parse(claims.TenantUserID)
	now := time.Now().UTC()
	sub.Score = &body.Score
	sub.Feedback = body.Feedback
	sub.GradedByID = &graderID
	sub.GradedAt = &now
	sub.Status = "GRADED"
	db.Save(&sub)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		var stu models.Student
		var assign models.Assignment
		db.First(&stu, "id = ?", sub.StudentID)
		db.First(&assign, "id = ?", sub.AssignmentID)
		recipients := append([]string{stu.Email}, parentEmailsForStudent(db, stu.ID)...)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
			fmt.Sprintf("[%s] Assignment Graded: %s", orgDisplayName(org), assign.Title),
			fmt.Sprintf("Assignment \"%s\" for %s has been graded.\n\nScore: %.1f / %.0f\nFeedback: %s\n\nView details at %s",
				assign.Title, stu.FullName, body.Score, assign.MaxScore, body.Feedback, h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusOK, gin.H{"submission": sub})
}

// --- Helpers ---
func getTeacherScope(db *gorm.DB, teacherID string) (classIDs []uuid.UUID, unitIDs []uuid.UUID) {
	db.Model(&models.ClassRoom{}).Where("class_teacher_id = ?", teacherID).Pluck("id", &classIDs)
	db.Model(&models.UnitSubject{}).Where("teacher_id = ?", teacherID).Pluck("id", &unitIDs)
	return
}

func getParentChildrenIDs(db *gorm.DB, parentID string) []uuid.UUID {
	var ids []uuid.UUID
	db.Model(&models.ParentStudentLink{}).Where("parent_id = ?", parentID).Pluck("student_id", &ids)
	return ids
}

func getParentChildrenClassIDs(db *gorm.DB, parentID string) []uuid.UUID {
	childIDs := getParentChildrenIDs(db, parentID)
	if len(childIDs) == 0 {
		return nil
	}
	var classIDs []uuid.UUID
	db.Model(&models.Student{}).Where("id IN ? AND class_id IS NOT NULL", childIDs).Pluck("class_id", &classIDs)
	return classIDs
}

func containsUUID(list []uuid.UUID, target uuid.UUID) bool {
	for _, id := range list {
		if id == target {
			return true
		}
	}
	return false
}

func resolveGrade(db *gorm.DB, pct float64) string {
	var scales []models.GradingScale
	db.Order("min_score DESC").Find(&scales)
	for _, s := range scales {
		if pct >= s.MinScore {
			return s.Grade
		}
	}
	return "N/A"
}

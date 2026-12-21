package handlers

import (
	"crypto/rand"
	"encoding/hex"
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

type CommunicationsHandler struct {
	tm       *database.TenantManager
	emailSvc *services.EmailService
}

func NewCommunicationsHandler(tm *database.TenantManager, emailSvc *services.EmailService) *CommunicationsHandler {
	return &CommunicationsHandler{tm: tm, emailSvc: emailSvc}
}

func randomTempPassword() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "Sch@" + hex.EncodeToString(b)
}

// InviteUser sends an email invitation via Resend to any new or existing user (Staff, Teacher, Writer/Contributor,
// HoD, Finance, Admin, Developer, Student, or Parent), optionally creating their login account automatically.
func (h *CommunicationsHandler) InviteUser(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	claims := middleware.GetClaims(c)

	var req struct {
		FullName      string     `json:"full_name" binding:"required"`
		Email         string     `json:"email" binding:"required,email"`
		Phone         string     `json:"phone"`
		Role          string     `json:"role" binding:"required"` // TEACHER | WRITER | STAFF | NON_TEACHING_STAFF | ADMIN | FINANCE | HEAD_OF_DEPARTMENT | DEVELOPER | STUDENT | PARENT
		Designation   string     `json:"designation"`
		DepartmentID  *uuid.UUID `json:"department_id"`
		ClassID       *uuid.UUID `json:"class_id"`
		CustomMessage string     `json:"custom_message"`
		CreateAccount *bool      `json:"create_account"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	phone := strings.TrimSpace(req.Phone)
	roleInput := strings.ToUpper(strings.TrimSpace(req.Role))
	designation := strings.TrimSpace(req.Designation)
	createAcct := true
	if req.CreateAccount != nil {
		createAcct = *req.CreateAccount
	}

	// Normalize friendly invite roles like WRITER / STAFF into our RBAC model while keeping exact Designation label
	mappedRole := roleInput
	staffType := "NON_TEACHING"
	switch roleInput {
	case "WRITER", "CONTENT_WRITER", "AUTHOR", "EDITOR":
		mappedRole = models.RoleNonTeachingStaff
		staffType = "NON_TEACHING"
		if designation == "" {
			designation = "Writer / Contributor"
		}
	case "STAFF":
		mappedRole = models.RoleNonTeachingStaff
		staffType = "NON_TEACHING"
	case models.RoleTeacher:
		staffType = "TEACHING"
	case models.RoleAdmin:
		staffType = "ADMIN"
	case models.RoleFinance:
		staffType = "FINANCE"
	case models.RoleHeadOfDepartment:
		staffType = "TEACHING"
	case models.RoleDeveloper:
		staffType = "DEVELOPER"
	}

	var tempPassword string
	accountCreated := false

	if createAcct {
		var existing models.GlobalUserIdentity
		if h.tm.MasterDB().Where("LOWER(email) = ? AND organization_id = ?", email, org.ID).First(&existing).Error != nil {
			tempPassword = randomTempPassword()
			hash, _ := security.HashPassword(tempPassword)
			now := time.Now().UTC()
			if phone == "" {
				phone = fmt.Sprintf("+2547%08d", now.UnixNano()%100000000)
			}

			switch mappedRole {
			case models.RoleStudent:
				stu := models.Student{
					AdmissionNo:    fmt.Sprintf("ADM-%d", now.Unix()%1000000),
					FullName:       req.FullName,
					Email:          email,
					Phone:          phone,
					ClassID:        req.ClassID,
					BoardingStatus: "DAY",
					EnrolledAt:     now,
					IsActive:       true,
				}
				if db.Create(&stu).Error == nil {
					db.Create(&models.StudentSavingsAccount{StudentID: stu.ID, Balance: 0, Currency: "USD"})
					h.tm.MasterDB().Create(&models.GlobalUserIdentity{
						OrganizationID: org.ID,
						TenantUserID:   stu.ID,
						Email:          email,
						Phone:          phone,
						FullName:       req.FullName,
						PasswordHash:   hash,
						Role:           models.RoleStudent,
						IsActive:       true,
					})
					accountCreated = true
				}
			case models.RoleParent:
				par := models.ParentGuardian{
					FullName:     req.FullName,
					Email:        email,
					Phone:        phone,
					Relationship: "Guardian",
					IsActive:     true,
				}
				if db.Create(&par).Error == nil {
					h.tm.MasterDB().Create(&models.GlobalUserIdentity{
						OrganizationID: org.ID,
						TenantUserID:   par.ID,
						Email:          email,
						Phone:          phone,
						FullName:       req.FullName,
						PasswordHash:   hash,
						Role:           models.RoleParent,
						IsActive:       true,
					})
					accountCreated = true
				}
			default:
				if designation == "" {
					designation = strings.ReplaceAll(roleInput, "_", " ")
				}
				st := models.Staff{
					EmployeeNo:   fmt.Sprintf("INV-%d", now.Unix()%1000000),
					FullName:     req.FullName,
					Email:        email,
					Phone:        phone,
					StaffType:    staffType,
					Role:         mappedRole,
					Designation:  designation,
					DepartmentID: req.DepartmentID,
					DateJoined:   now,
					IsActive:     true,
				}
				if db.Create(&st).Error == nil {
					h.tm.MasterDB().Create(&models.GlobalUserIdentity{
						OrganizationID: org.ID,
						TenantUserID:   st.ID,
						Email:          email,
						Phone:          phone,
						FullName:       req.FullName,
						PasswordHash:   hash,
						Role:           mappedRole,
						DepartmentID:   req.DepartmentID,
						IsActive:       true,
					})
					accountCreated = true
				}
			}
		}
	}

	portalURL := h.emailSvc.WebURL()
	roleLabel := roleInput
	if designation != "" {
		roleLabel = fmt.Sprintf("%s (%s)", designation, roleInput)
	}
	var bodyLines []string
	bodyLines = append(bodyLines, fmt.Sprintf("Hello %s,", req.FullName))
	bodyLines = append(bodyLines, "")
	bodyLines = append(bodyLines, fmt.Sprintf("%s has invited you to join %s on School Estate as %s.", claims.FullName, orgDisplayName(org), roleLabel))
	if req.CustomMessage != "" {
		bodyLines = append(bodyLines, "", "Message:", req.CustomMessage)
	}
	bodyLines = append(bodyLines, "", fmt.Sprintf("Portal URL: %s", portalURL), fmt.Sprintf("Sign-in Email: %s", email))
	if tempPassword != "" {
		bodyLines = append(bodyLines, fmt.Sprintf("Temporary Password: %s", tempPassword), "Please sign in and update your password immediately under Account Settings.")
	} else {
		bodyLines = append(bodyLines, "Sign in with your existing School Estate password.")
	}
	bodyLines = append(bodyLines, "", fmt.Sprintf("Regards,\n%s", orgDisplayName(org)))

	subject := fmt.Sprintf("[%s] You're invited to join School Estate (%s)", orgDisplayName(org), roleLabel)
	if err := h.emailSvc.SendEmail(orgEmailCfg(org), email, subject, strings.Join(bodyLines, "\n")); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "account prepared, but invitation email failed: " + err.Error(), "account_created": accountCreated})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":         fmt.Sprintf("Invitation email sent via Resend to %s", email),
		"email":           email,
		"role":            roleLabel,
		"account_created": accountCreated,
	})
}

// SendCommunication sends a direct or broadcast email communication via Resend to individuals or school groups.
func (h *CommunicationsHandler) SendCommunication(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	claims := middleware.GetClaims(c)

	var req struct {
		Audience   string     `json:"audience" binding:"required"` // CUSTOM | ALL_STAFF | TEACHERS | PARENTS | STUDENTS | CLASS | EVERYONE
		ClassID    *uuid.UUID `json:"class_id"`
		Recipients []string   `json:"recipients"`
		Subject    string     `json:"subject" binding:"required"`
		Message    string     `json:"message" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	aud := strings.ToUpper(strings.TrimSpace(req.Audience))
	recipients := append([]string{}, req.Recipients...)
	if aud != "CUSTOM" {
		recipients = append(recipients, activeEmailsByAudience(db, aud, req.ClassID)...)
	}
	if len(recipients) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no valid recipient email addresses found for the selected audience"})
		return
	}

	fullSubject := fmt.Sprintf("[%s] %s", orgDisplayName(org), strings.TrimSpace(req.Subject))
	fullBody := fmt.Sprintf("%s\n\n--\nSent by %s (%s)\n%s | %s",
		strings.TrimSpace(req.Message), claims.FullName, claims.Role, orgDisplayName(org), h.emailSvc.WebURL())

	// Single custom recipient -> send synchronously for immediate feedback; multi-recipient -> async paced bulk send
	if len(recipients) == 1 {
		if err := h.emailSvc.SendEmail(orgEmailCfg(org), recipients[0], fullSubject, fullBody); err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "email dispatch failed: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("Email sent via Resend to %s", recipients[0]), "recipient_count": 1})
		return
	}

	count := h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients, fullSubject, fullBody)
	c.JSON(http.StatusOK, gin.H{
		"message":         fmt.Sprintf("Queued Resend communication to %d recipient(s)", count),
		"recipient_count": count,
	})
}

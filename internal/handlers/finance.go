package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/middleware"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/services"
)

type FinanceHandler struct {
	emailSvc *services.EmailService
}

func NewFinanceHandler(emailSvc *services.EmailService) *FinanceHandler {
	return &FinanceHandler{emailSvc: emailSvc}
}

// --- Fee Structures ---
func (h *FinanceHandler) ListFeeStructures(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var items []models.FeeStructure
	db.Preload("ClassRoom").Preload("Term").Order("created_at DESC").Find(&items)
	c.JSON(http.StatusOK, gin.H{"fee_structures": items})
}

func (h *FinanceHandler) CreateFeeStructure(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req models.FeeStructure
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	req.CreatedByID = uid
	if req.Currency == "" {
		req.Currency = "USD"
	}
	req.Status = "PENDING_APPROVAL"
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Route through 2-step Maker-Checker Finance Approval
	approval := models.ApprovalRequest{
		Category:      "FEE_STRUCTURE",
		ReferenceID:   req.ID.String(),
		Title:         fmt.Sprintf("New Fee Structure: %s (%s %.2f)", req.Title, req.Currency, req.Amount),
		Description:   fmt.Sprintf("Academic Year %s | Category: %s", req.AcademicYear, req.Category),
		Amount:        req.Amount,
		RequesterID:   uid,
		RequesterName: claims.FullName,
		RequesterRole: claims.Role,
		Status:        "PENDING",
	}
	db.Create(&approval)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), financeAndAdminEmails(db),
			fmt.Sprintf("[%s] Approval Required: %s", orgDisplayName(org), approval.Title),
			fmt.Sprintf("A new fee structure requires 2-step approval.\n\nRequested by: %s (%s)\nTitle: %s\nAmount: %s %.2f\n\nReview & approve at %s",
				claims.FullName, claims.Role, req.Title, req.Currency, req.Amount, h.emailSvc.WebURL()))
	}

	c.JSON(http.StatusCreated, gin.H{"fee_structure": req, "approval_request": approval})
}

// --- Invoices & Parent/Student Fee Status ---
func (h *FinanceHandler) ListInvoices(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("Student").Preload("Student.ClassRoom").Order("created_at DESC")

	if claims.Role == models.RoleParent {
		childIDs := getParentChildrenIDs(db, claims.TenantUserID)
		if len(childIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"invoices": []models.FeeInvoice{}, "summary": gin.H{"total_billed": 0, "total_paid": 0, "balance": 0}})
			return
		}
		q = q.Where("student_id IN ?", childIDs)
	} else if claims.Role == models.RoleStudent {
		q = q.Where("student_id = ?", claims.TenantUserID)
	} else if stuID := c.Query("student_id"); stuID != "" {
		q = q.Where("student_id = ?", stuID)
	}

	var invoices []models.FeeInvoice
	q.Find(&invoices)

	var billed, paid float64
	for _, inv := range invoices {
		billed += inv.TotalAmount
		paid += inv.PaidAmount
	}

	c.JSON(http.StatusOK, gin.H{
		"invoices": invoices,
		"summary": gin.H{
			"total_billed": billed,
			"total_paid":   paid,
			"balance":      billed - paid,
		},
	})
}

func (h *FinanceHandler) CreateInvoice(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var req models.FeeInvoice
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.InvoiceNo == "" {
		req.InvoiceNo = fmt.Sprintf("INV-%d", time.Now().Unix())
	}
	req.Balance = req.TotalAmount - req.PaidAmount
	if req.Balance <= 0 {
		req.Balance = 0
		req.Status = "PAID"
	} else if req.PaidAmount > 0 {
		req.Status = "PARTIAL"
	} else {
		req.Status = "UNPAID"
	}
	if err := db.Create(&req).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		var stu models.Student
		db.First(&stu, "id = ?", req.StudentID)
		recipients := parentEmailsForStudent(db, req.StudentID)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
			fmt.Sprintf("[%s] Fee Invoice %s — %s", orgDisplayName(org), req.InvoiceNo, stu.FullName),
			fmt.Sprintf("A new fee invoice has been issued for %s.\n\nInvoice No: %s\nTerm: %s\nTotal Amount: %.2f\nBalance Due: %.2f\nStatus: %s\n\nView statement at %s",
				stu.FullName, req.InvoiceNo, req.TermName, req.TotalAmount, req.Balance, req.Status, h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusCreated, gin.H{"invoice": req})
}

// --- Payments ---
func (h *FinanceHandler) ListPayments(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("Student").Order("paid_at DESC")

	if claims.Role == models.RoleParent {
		childIDs := getParentChildrenIDs(db, claims.TenantUserID)
		if len(childIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"payments": []models.FeePayment{}})
			return
		}
		q = q.Where("student_id IN ?", childIDs)
	} else if claims.Role == models.RoleStudent {
		q = q.Where("student_id = ?", claims.TenantUserID)
	} else if stuID := c.Query("student_id"); stuID != "" {
		q = q.Where("student_id = ?", stuID)
	}

	var payments []models.FeePayment
	q.Find(&payments)
	c.JSON(http.StatusOK, gin.H{"payments": payments})
}

func (h *FinanceHandler) RecordPayment(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req struct {
		StudentID     uuid.UUID  `json:"student_id" binding:"required"`
		InvoiceID     *uuid.UUID `json:"invoice_id"`
		Amount        float64    `json:"amount" binding:"gt=0"`
		PaymentMethod string     `json:"payment_method" binding:"required"`
		ReferenceCode string     `json:"reference_code"`
		Notes         string     `json:"notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	recBy, _ := uuid.Parse(claims.TenantUserID)
	invID := req.InvoiceID
	var inv models.FeeInvoice
	if invID != nil {
		if db.First(&inv, "id = ?", *invID).Error == nil {
			applyPaymentToInvoice(&inv, req.Amount)
			db.Save(&inv)
		}
	} else {
		if db.Where("student_id = ? AND status IN ?", req.StudentID, []string{"UNPAID", "PARTIAL", "OVERDUE"}).
			Order("created_at ASC").First(&inv).Error == nil {
			invID = &inv.ID
			applyPaymentToInvoice(&inv, req.Amount)
			db.Save(&inv)
		}
	}

	payment := models.FeePayment{
		ReceiptNo:     fmt.Sprintf("RCP-%d", time.Now().UnixNano()%100000000),
		StudentID:     req.StudentID,
		InvoiceID:     invID,
		Amount:        req.Amount,
		PaymentMethod: strings.ToUpper(req.PaymentMethod),
		ReferenceCode: req.ReferenceCode,
		PaidAt:        time.Now().UTC(),
		RecordedByID:  recBy,
		Notes:         req.Notes,
	}
	db.Create(&payment)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		var stu models.Student
		db.First(&stu, "id = ?", req.StudentID)
		recipients := parentEmailsForStudent(db, req.StudentID)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
			fmt.Sprintf("[%s] Fee Payment Receipt %s", orgDisplayName(org), payment.ReceiptNo),
			fmt.Sprintf("Thank you! A fee payment has been recorded for %s.\n\nReceipt No: %s\nAmount Paid: %.2f\nMethod: %s\nReference: %s\nRemaining Invoice Balance: %.2f\n\nView full statement at %s",
				stu.FullName, payment.ReceiptNo, payment.Amount, payment.PaymentMethod, payment.ReferenceCode, inv.Balance, h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusCreated, gin.H{"payment": payment})
}

func applyPaymentToInvoice(inv *models.FeeInvoice, amt float64) {
	inv.PaidAmount += amt
	inv.Balance = inv.TotalAmount - inv.PaidAmount
	if inv.Balance <= 0 {
		inv.Balance = 0
		inv.Status = "PAID"
	} else {
		inv.Status = "PARTIAL"
	}
}

// --- Fee Returns / Refunds (2-Step Maker-Checker) ---
func (h *FinanceHandler) ListFeeReturns(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	var items []models.FeeReturn
	db.Preload("Student").Order("created_at DESC").Find(&items)
	c.JSON(http.StatusOK, gin.H{"fee_returns": items})
}

func (h *FinanceHandler) RequestFeeReturn(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req struct {
		StudentID uuid.UUID  `json:"student_id" binding:"required"`
		PaymentID *uuid.UUID `json:"payment_id"`
		Amount    float64    `json:"amount" binding:"gt=0"`
		Reason    string     `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	fr := models.FeeReturn{
		StudentID:   req.StudentID,
		PaymentID:   req.PaymentID,
		Amount:      req.Amount,
		Reason:      req.Reason,
		Status:      "PENDING",
		RequestedBy: uid,
	}
	db.Create(&fr)

	approval := models.ApprovalRequest{
		Category:      "FEE_RETURN",
		ReferenceID:   fr.ID.String(),
		Title:         fmt.Sprintf("Fee Return / Refund Request (%.2f)", req.Amount),
		Description:   req.Reason,
		Amount:        req.Amount,
		RequesterID:   uid,
		RequesterName: claims.FullName,
		RequesterRole: claims.Role,
		Status:        "PENDING",
	}
	db.Create(&approval)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), financeAndAdminEmails(db),
			fmt.Sprintf("[%s] Approval Required: %s", orgDisplayName(org), approval.Title),
			fmt.Sprintf("A fee return / refund request requires 2-step approval.\n\nRequested by: %s (%s)\nAmount: %.2f\nReason: %s\n\nReview at %s",
				claims.FullName, claims.Role, req.Amount, req.Reason, h.emailSvc.WebURL()))
	}

	c.JSON(http.StatusCreated, gin.H{"fee_return": fr, "approval_request": approval})
}

// --- Student Savings ---
func (h *FinanceHandler) ListStudentSavings(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	q := db.Preload("Student").Order("updated_at DESC")

	if claims.Role == models.RoleParent {
		childIDs := getParentChildrenIDs(db, claims.TenantUserID)
		if len(childIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"accounts": []models.StudentSavingsAccount{}})
			return
		}
		q = q.Where("student_id IN ?", childIDs)
	} else if claims.Role == models.RoleStudent {
		q = q.Where("student_id = ?", claims.TenantUserID)
	}

	var accounts []models.StudentSavingsAccount
	q.Find(&accounts)
	c.JSON(http.StatusOK, gin.H{"accounts": accounts})
}

func (h *FinanceHandler) CreateSavingsTransaction(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req struct {
		StudentID   uuid.UUID `json:"student_id" binding:"required"`
		Type        string    `json:"type" binding:"required"` // DEPOSIT | WITHDRAWAL
		Amount      float64   `json:"amount" binding:"gt=0"`
		Description string    `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var acct models.StudentSavingsAccount
	if db.Where("student_id = ?", req.StudentID).First(&acct).Error != nil {
		acct = models.StudentSavingsAccount{StudentID: req.StudentID, Balance: 0, Currency: "USD"}
		db.Create(&acct)
	}

	uid, _ := uuid.Parse(claims.TenantUserID)
	txType := strings.ToUpper(req.Type)

	if txType == "DEPOSIT" {
		tx := models.SavingsTransaction{
			AccountID:   acct.ID,
			StudentID:   req.StudentID,
			Type:        "DEPOSIT",
			Amount:      req.Amount,
			Description: req.Description,
			Status:      "APPROVED",
			RequestedBy: uid,
			ApprovedBy:  &uid,
		}
		db.Create(&tx)
		acct.Balance += req.Amount
		db.Save(&acct)
		if h.emailSvc != nil {
			org := middleware.GetTenantOrg(c)
			var stu models.Student
			db.First(&stu, "id = ?", req.StudentID)
			recipients := parentEmailsForStudent(db, req.StudentID)
			h.emailSvc.SendBulkAsync(orgEmailCfg(org), recipients,
				fmt.Sprintf("[%s] Student Savings Deposit — %s", orgDisplayName(org), stu.FullName),
				fmt.Sprintf("A savings deposit of %s %.2f was credited to %s's account.\nNew Balance: %s %.2f\nNotes: %s",
					acct.Currency, req.Amount, stu.FullName, acct.Currency, acct.Balance, req.Description))
		}
		c.JSON(http.StatusCreated, gin.H{"transaction": tx, "account": acct})
		return
	}

	// Withdrawals MUST go through 2-step Maker-Checker Finance Approval!
	if acct.Balance < req.Amount {
		c.JSON(http.StatusBadRequest, gin.H{"error": "insufficient student savings balance"})
		return
	}
	tx := models.SavingsTransaction{
		AccountID:   acct.ID,
		StudentID:   req.StudentID,
		Type:        "WITHDRAWAL",
		Amount:      req.Amount,
		Description: req.Description,
		Status:      "PENDING",
		RequestedBy: uid,
	}
	db.Create(&tx)

	approval := models.ApprovalRequest{
		Category:      "SAVINGS_WITHDRAWAL",
		ReferenceID:   tx.ID.String(),
		Title:         fmt.Sprintf("Student Savings Withdrawal (%.2f)", req.Amount),
		Description:   req.Description,
		Amount:        req.Amount,
		RequesterID:   uid,
		RequesterName: claims.FullName,
		RequesterRole: claims.Role,
		Status:        "PENDING",
	}
	db.Create(&approval)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), financeAndAdminEmails(db),
			fmt.Sprintf("[%s] Approval Required: %s", orgDisplayName(org), approval.Title),
			fmt.Sprintf("A student savings withdrawal requires 2-step finance approval.\n\nRequested by: %s\nAmount: %.2f\nNotes: %s\n\nReview at %s",
				claims.FullName, req.Amount, req.Description, h.emailSvc.WebURL()))
	}

	c.JSON(http.StatusCreated, gin.H{"transaction": tx, "approval_request": approval, "message": "withdrawal submitted for 2-step finance approval"})
}

// --- 2-Step Maker-Checker Finance & Major Activity Approvals ---
func (h *FinanceHandler) ListApprovals(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	q := db.Preload("Department").Order("created_at DESC")
	if status := c.Query("status"); status != "" {
		q = q.Where("status = ?", strings.ToUpper(status))
	}
	if cat := c.Query("category"); cat != "" {
		q = q.Where("category = ?", strings.ToUpper(cat))
	}
	var items []models.ApprovalRequest
	q.Find(&items)
	c.JSON(http.StatusOK, gin.H{"approvals": items})
}

func (h *FinanceHandler) CreateApprovalRequest(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	var req struct {
		Category     string     `json:"category" binding:"required"`
		ReferenceID  string     `json:"reference_id"`
		Title        string     `json:"title" binding:"required"`
		Description  string     `json:"description"`
		Amount       float64    `json:"amount"`
		DepartmentID *uuid.UUID `json:"department_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid, _ := uuid.Parse(claims.TenantUserID)
	item := models.ApprovalRequest{
		Category:      strings.ToUpper(req.Category),
		ReferenceID:   req.ReferenceID,
		Title:         req.Title,
		Description:   req.Description,
		Amount:        req.Amount,
		DepartmentID:  req.DepartmentID,
		RequesterID:   uid,
		RequesterName: claims.FullName,
		RequesterRole: claims.Role,
		Status:        "PENDING",
	}
	db.Create(&item)
	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		h.emailSvc.SendBulkAsync(orgEmailCfg(org), financeAndAdminEmails(db),
			fmt.Sprintf("[%s] Approval Required: %s", orgDisplayName(org), item.Title),
			fmt.Sprintf("A new %s approval request has been submitted.\n\nRequested by: %s (%s)\nAmount: %.2f\nDetails: %s\n\nReview at %s",
				item.Category, claims.FullName, claims.Role, item.Amount, item.Description, h.emailSvc.WebURL()))
	}
	c.JSON(http.StatusCreated, gin.H{"approval": item})
}

// DecideApproval enforces strict 2-step transparency:
// 1. Primary approver: FINANCE; Secondary approver: ADMIN.
// 2. Approver CANNOT be the same user who created the request!
// 3. Automatically updates the linked Event, FeeReturn, FeeStructure, or SavingsTransaction.
func (h *FinanceHandler) DecideApproval(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	claims := middleware.GetClaims(c)
	if claims.Role != models.RoleFinance && claims.Role != models.RoleAdmin && claims.Role != models.RoleSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "only Finance (primary), Administration (secondary), or Back Office may approve requests"})
		return
	}

	var body struct {
		Decision string `json:"decision" binding:"required"` // APPROVED | REJECTED
		Note     string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	decision := strings.ToUpper(strings.TrimSpace(body.Decision))
	if decision != "APPROVED" && decision != "REJECTED" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "decision must be APPROVED or REJECTED"})
		return
	}

	var approval models.ApprovalRequest
	if err := db.First(&approval, "id = ?", c.Param("id")).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "approval request not found"})
		return
	}
	if approval.Status != "PENDING" {
		c.JSON(http.StatusConflict, gin.H{"error": "this approval request has already been decided"})
		return
	}

	approverID, _ := uuid.Parse(claims.TenantUserID)
	// STRICT MAKER-CHECKER ENFORCEMENT!
	if approval.RequesterID == approverID {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "two-step approval rule violation: the person who requested this activity cannot approve their own request",
			"code":  "SELF_APPROVAL_FORBIDDEN",
		})
		return
	}

	now := time.Now().UTC()
	approval.Status = decision
	approval.ApproverID = &approverID
	approval.ApproverName = claims.FullName
	approval.ApproverRole = claims.Role
	approval.DecisionNote = body.Note
	approval.DecidedAt = &now
	db.Save(&approval)

	// Propagate decision to linked domain object
	switch approval.Category {
	case "EVENT_BUDGET":
		db.Model(&models.SchoolEvent{}).Where("id = ?", approval.ReferenceID).Update("finance_status", decision)
	case "FEE_STRUCTURE":
		newStatus := "ARCHIVED"
		if decision == "APPROVED" {
			newStatus = "APPROVED"
		}
		db.Model(&models.FeeStructure{}).Where("id = ?", approval.ReferenceID).Updates(map[string]interface{}{
			"status":         newStatus,
			"approved_by_id": &approverID,
		})
	case "FEE_RETURN":
		db.Model(&models.FeeReturn{}).Where("id = ?", approval.ReferenceID).Updates(map[string]interface{}{
			"status":        decision,
			"approved_by":   &approverID,
			"approval_note": body.Note,
		})
	case "SAVINGS_WITHDRAWAL":
		var stx models.SavingsTransaction
		if db.First(&stx, "id = ?", approval.ReferenceID).Error == nil {
			stx.Status = decision
			stx.ApprovedBy = &approverID
			db.Save(&stx)
			if decision == "APPROVED" {
				var acct models.StudentSavingsAccount
				if db.First(&acct, "id = ?", stx.AccountID).Error == nil {
					acct.Balance -= stx.Amount
					if acct.Balance < 0 {
						acct.Balance = 0
					}
					db.Save(&acct)
				}
			}
		}
	}

	if h.emailSvc != nil {
		org := middleware.GetTenantOrg(c)
		if reqEmail := staffEmailByID(db, approval.RequesterID); reqEmail != "" {
			h.emailSvc.SendAsync(orgEmailCfg(org), reqEmail,
				fmt.Sprintf("[%s] Approval %s: %s", orgDisplayName(org), decision, approval.Title),
				fmt.Sprintf("Your approval request \"%s\" (Amount: %.2f) has been %s by %s (%s).\nNote: %s\n\nPortal: %s",
					approval.Title, approval.Amount, decision, claims.FullName, claims.Role, body.Note, h.emailSvc.WebURL()))
		}
	}

	c.JSON(http.StatusOK, gin.H{"approval": approval, "message": "approval request " + strings.ToLower(decision)})
}

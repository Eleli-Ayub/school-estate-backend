package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// FeeStructure configures school fees per class/term.
type FeeStructure struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Title        string     `gorm:"size:200;not null" json:"title"`
	ClassID      *uuid.UUID `gorm:"type:uuid;index" json:"class_id,omitempty"`
	TermID       *uuid.UUID `gorm:"type:uuid;index" json:"term_id,omitempty"`
	AcademicYear string     `gorm:"size:32;not null" json:"academic_year"`
	Category     string     `gorm:"size:64;not null" json:"category"` // TUITION | BOARDING | TRANSPORT | ACTIVITY | LAB | GENERAL
	Amount       float64    `gorm:"not null" json:"amount"`
	Currency     string     `gorm:"size:12;default:'USD'" json:"currency"`
	DueDate      *time.Time `json:"due_date,omitempty"`
	Status       string     `gorm:"size:32;default:'APPROVED'" json:"status"` // PENDING_APPROVAL | APPROVED | ARCHIVED
	CreatedByID  uuid.UUID  `gorm:"type:uuid" json:"created_by_id"`
	ApprovedByID *uuid.UUID `gorm:"type:uuid" json:"approved_by_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	ClassRoom *ClassRoom    `gorm:"foreignKey:ClassID" json:"class_room,omitempty"`
	Term      *AcademicTerm `gorm:"foreignKey:TermID" json:"term,omitempty"`
}

func (f *FeeStructure) BeforeCreate(tx *gorm.DB) error {
	if f.ID == uuid.Nil {
		f.ID = uuid.New()
	}
	return nil
}

// FeeInvoice tracks what a specific student owes and their payment status.
type FeeInvoice struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	InvoiceNo      string     `gorm:"size:64;uniqueIndex;not null" json:"invoice_no"`
	StudentID      uuid.UUID  `gorm:"type:uuid;index;not null" json:"student_id"`
	FeeStructureID *uuid.UUID `gorm:"type:uuid;index" json:"fee_structure_id,omitempty"`
	AcademicYear   string     `gorm:"size:32;not null" json:"academic_year"`
	TermName       string     `gorm:"size:64" json:"term_name"`
	Description    string     `gorm:"size:300" json:"description"`
	TotalAmount    float64    `gorm:"not null" json:"total_amount"`
	PaidAmount     float64    `gorm:"default:0;not null" json:"paid_amount"`
	Balance        float64    `gorm:"not null" json:"balance"`
	Status         string     `gorm:"size:32;default:'UNPAID'" json:"status"` // UNPAID | PARTIAL | PAID | OVERDUE | REFUNDED
	DueDate        *time.Time `json:"due_date,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	Student *Student `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (i *FeeInvoice) BeforeCreate(tx *gorm.DB) error {
	if i.ID == uuid.Nil {
		i.ID = uuid.New()
	}
	return nil
}

// FeePayment records payments (manual or Excel bulk import).
type FeePayment struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	ReceiptNo     string     `gorm:"size:64;uniqueIndex;not null" json:"receipt_no"`
	StudentID     uuid.UUID  `gorm:"type:uuid;index;not null" json:"student_id"`
	InvoiceID     *uuid.UUID `gorm:"type:uuid;index" json:"invoice_id,omitempty"`
	Amount        float64    `gorm:"not null" json:"amount"`
	PaymentMethod string     `gorm:"size:40;not null" json:"payment_method"` // BANK | MOBILE_MONEY | CASH | CARD | EXCEL_IMPORT
	ReferenceCode string     `gorm:"size:120" json:"reference_code"`
	PaidAt        time.Time  `json:"paid_at"`
	RecordedByID  uuid.UUID  `gorm:"type:uuid" json:"recorded_by_id"`
	Notes         string     `gorm:"size:300" json:"notes"`
	CreatedAt     time.Time  `json:"created_at"`

	Student *Student `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (p *FeePayment) BeforeCreate(tx *gorm.DB) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return nil
}

// FeeReturn tracks fee returns / refunds (requires 2-step maker-checker Finance approval).
type FeeReturn struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	StudentID    uuid.UUID  `gorm:"type:uuid;index;not null" json:"student_id"`
	PaymentID    *uuid.UUID `gorm:"type:uuid" json:"payment_id,omitempty"`
	Amount       float64    `gorm:"not null" json:"amount"`
	Reason       string     `gorm:"type:text;not null" json:"reason"`
	Status       string     `gorm:"size:32;default:'PENDING'" json:"status"` // PENDING | APPROVED | REJECTED | DISBURSED
	RequestedBy  uuid.UUID  `gorm:"type:uuid;not null" json:"requested_by"`
	ApprovedBy   *uuid.UUID `gorm:"type:uuid" json:"approved_by,omitempty"`
	ApprovalNote string     `gorm:"size:300" json:"approval_note,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	Student *Student `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (r *FeeReturn) BeforeCreate(tx *gorm.DB) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	return nil
}

// StudentSavingsAccount tracks a student's pocket money / savings balance managed by Finance.
type StudentSavingsAccount struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	StudentID uuid.UUID `gorm:"type:uuid;uniqueIndex;not null" json:"student_id"`
	Balance   float64   `gorm:"default:0;not null" json:"balance"`
	Currency  string    `gorm:"size:12;default:'USD'" json:"currency"`
	UpdatedAt time.Time `json:"updated_at"`
	CreatedAt time.Time `json:"created_at"`

	Student *Student `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (a *StudentSavingsAccount) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// SavingsTransaction tracks deposits and 2-step approved withdrawals on a student's savings.
type SavingsTransaction struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	AccountID   uuid.UUID  `gorm:"type:uuid;index;not null" json:"account_id"`
	StudentID   uuid.UUID  `gorm:"type:uuid;index;not null" json:"student_id"`
	Type        string     `gorm:"size:24;not null" json:"type"` // DEPOSIT | WITHDRAWAL
	Amount      float64    `gorm:"not null" json:"amount"`
	Description string     `gorm:"size:300" json:"description"`
	Status      string     `gorm:"size:32;default:'PENDING'" json:"status"` // PENDING | APPROVED | REJECTED
	RequestedBy uuid.UUID  `gorm:"type:uuid;not null" json:"requested_by"`
	ApprovedBy  *uuid.UUID `gorm:"type:uuid" json:"approved_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (t *SavingsTransaction) BeforeCreate(tx *gorm.DB) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	return nil
}

// ApprovalRequest enforces strict 2-step Maker-Checker workflow across finances, events, resources, fee returns, and savings.
// Rule enforced in handler: ApproverID MUST NOT equal RequesterID.
// Primary approvers: Finance Manager (or Finance); Secondary approvers: School Administration (MD / Principal).
type ApprovalRequest struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Category       string     `gorm:"size:64;index;not null" json:"category"` // EVENT_BUDGET | FEE_RETURN | RESOURCE_PROCUREMENT | SAVINGS_WITHDRAWAL | FEE_STRUCTURE | MAJOR_ACTIVITY
	ReferenceID    string     `gorm:"size:120;index" json:"reference_id"`
	Title          string     `gorm:"size:255;not null" json:"title"`
	Description    string     `gorm:"type:text" json:"description"`
	Amount         float64    `gorm:"default:0" json:"amount"`
	DepartmentID   *uuid.UUID `gorm:"type:uuid;index" json:"department_id,omitempty"`
	RequesterID    uuid.UUID  `gorm:"type:uuid;index;not null" json:"requester_id"`
	RequesterName  string     `gorm:"size:200" json:"requester_name"`
	RequesterRole  string     `gorm:"size:40" json:"requester_role"`
	Status         string     `gorm:"size:32;index;default:'PENDING'" json:"status"` // PENDING | APPROVED | REJECTED
	ApproverID     *uuid.UUID `gorm:"type:uuid" json:"approver_id,omitempty"`
	ApproverName   string     `gorm:"size:200" json:"approver_name,omitempty"`
	ApproverRole   string     `gorm:"size:40" json:"approver_role,omitempty"`
	DecisionNote   string     `gorm:"type:text" json:"decision_note,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	PayloadJSON    string     `gorm:"type:text" json:"payload_json,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	Department *Department `gorm:"foreignKey:DepartmentID" json:"department,omitempty"`
}

func (a *ApprovalRequest) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

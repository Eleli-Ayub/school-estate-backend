package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ExamSeries represents an examination cycle (e.g., Mid-Term Exam, End-Term Exam).
type ExamSeries struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Title        string     `gorm:"size:200;not null" json:"title"`
	TermID       *uuid.UUID `gorm:"type:uuid;index" json:"term_id,omitempty"`
	AcademicYear string     `gorm:"size:32;not null" json:"academic_year"`
	StartDate    time.Time  `json:"start_date"`
	EndDate      time.Time  `json:"end_date"`
	Status       string     `gorm:"size:32;default:'SCHEDULED'" json:"status"` // DRAFT | SCHEDULED | ONGOING | PUBLISHED
	CreatedByID  uuid.UUID  `gorm:"type:uuid" json:"created_by_id"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	Term *AcademicTerm `gorm:"foreignKey:TermID" json:"term,omitempty"`
}

func (e *ExamSeries) BeforeCreate(tx *gorm.DB) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return nil
}

// ExamPaper represents an individual scheduled exam paper for a class/unit.
type ExamPaper struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	ExamSeriesID  uuid.UUID  `gorm:"type:uuid;index;not null" json:"exam_series_id"`
	ClassID       uuid.UUID  `gorm:"type:uuid;index;not null" json:"class_id"`
	UnitID        uuid.UUID  `gorm:"type:uuid;index;not null" json:"unit_id"`
	InvigilatorID *uuid.UUID `gorm:"type:uuid" json:"invigilator_id,omitempty"`
	Title         string     `gorm:"size:200;not null" json:"title"`
	ScheduledAt   time.Time  `json:"scheduled_at"`
	DurationMins  int        `gorm:"default:120" json:"duration_mins"`
	Venue         string     `gorm:"size:120" json:"venue"`
	MaxScore      float64    `gorm:"default:100" json:"max_score"`
	Instructions  string     `gorm:"type:text" json:"instructions"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	ExamSeries  *ExamSeries  `gorm:"foreignKey:ExamSeriesID" json:"exam_series,omitempty"`
	ClassRoom   *ClassRoom   `gorm:"foreignKey:ClassID" json:"class_room,omitempty"`
	Unit        *UnitSubject `gorm:"foreignKey:UnitID" json:"unit,omitempty"`
	Invigilator *Staff       `gorm:"foreignKey:InvigilatorID" json:"invigilator,omitempty"`
}

func (p *ExamPaper) BeforeCreate(tx *gorm.DB) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return nil
}

// ExamResult stores a student's score, auto-calculated grade, and teacher remarks.
type ExamResult struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	ExamPaperID  uuid.UUID `gorm:"type:uuid;index:idx_paper_student,unique;not null" json:"exam_paper_id"`
	ExamSeriesID uuid.UUID `gorm:"type:uuid;index;not null" json:"exam_series_id"`
	ClassID      uuid.UUID `gorm:"type:uuid;index;not null" json:"class_id"`
	UnitID       uuid.UUID `gorm:"type:uuid;index;not null" json:"unit_id"`
	StudentID    uuid.UUID `gorm:"type:uuid;index:idx_paper_student,unique;not null" json:"student_id"`
	Score        float64   `gorm:"not null" json:"score"`
	MaxScore     float64   `gorm:"default:100" json:"max_score"`
	Percentage   float64   `json:"percentage"`
	Grade        string    `gorm:"size:16" json:"grade"`
	Remarks      string    `gorm:"size:300" json:"remarks"`
	EnteredByID  uuid.UUID `gorm:"type:uuid" json:"entered_by_id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`

	ExamPaper  *ExamPaper   `gorm:"foreignKey:ExamPaperID" json:"exam_paper,omitempty"`
	ExamSeries *ExamSeries  `gorm:"foreignKey:ExamSeriesID" json:"exam_series,omitempty"`
	Unit       *UnitSubject `gorm:"foreignKey:UnitID" json:"unit,omitempty"`
	Student    *Student     `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (r *ExamResult) BeforeCreate(tx *gorm.DB) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	return nil
}

// Assignment created by a teacher or admin for a class & unit.
type Assignment struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	ClassID       uuid.UUID `gorm:"type:uuid;index;not null" json:"class_id"`
	UnitID        uuid.UUID `gorm:"type:uuid;index;not null" json:"unit_id"`
	CreatedByID   uuid.UUID `gorm:"type:uuid;index;not null" json:"created_by_id"`
	Title         string    `gorm:"size:255;not null" json:"title"`
	Description   string    `gorm:"type:text" json:"description"`
	DueDate       time.Time `json:"due_date"`
	MaxScore      float64   `gorm:"default:100" json:"max_score"`
	AttachmentURL string    `gorm:"type:text" json:"attachment_url,omitempty"`
	Status        string    `gorm:"size:32;default:'OPEN'" json:"status"` // OPEN | CLOSED
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`

	ClassRoom *ClassRoom   `gorm:"foreignKey:ClassID" json:"class_room,omitempty"`
	Unit      *UnitSubject `gorm:"foreignKey:UnitID" json:"unit,omitempty"`
}

func (a *Assignment) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// AssignmentSubmission stores a student's work and teacher grading/feedback.
type AssignmentSubmission struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	AssignmentID  uuid.UUID  `gorm:"type:uuid;index:idx_assign_student,unique;not null" json:"assignment_id"`
	StudentID     uuid.UUID  `gorm:"type:uuid;index:idx_assign_student,unique;not null" json:"student_id"`
	ContentText   string     `gorm:"type:text" json:"content_text"`
	AttachmentURL string     `gorm:"type:text" json:"attachment_url,omitempty"`
	SubmittedAt   time.Time  `json:"submitted_at"`
	Score         *float64   `json:"score,omitempty"`
	Feedback      string     `gorm:"type:text" json:"feedback,omitempty"`
	GradedByID    *uuid.UUID `gorm:"type:uuid" json:"graded_by_id,omitempty"`
	GradedAt      *time.Time `json:"graded_at,omitempty"`
	Status        string     `gorm:"size:32;default:'SUBMITTED'" json:"status"` // SUBMITTED | GRADED | LATE
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	Assignment *Assignment `gorm:"foreignKey:AssignmentID" json:"assignment,omitempty"`
	Student    *Student    `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (s *AssignmentSubmission) BeforeCreate(tx *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}

package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RoleDefinition allows School Administration and School Developer to configure custom role permissions.
type RoleDefinition struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	Code            string    `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Name            string    `gorm:"size:120;not null" json:"name"`
	Category        string    `gorm:"size:40;not null" json:"category"` // ADMIN | FINANCE | HOD | DEVELOPER | ACADEMIC | ESTATE | PORTAL
	PermissionsJSON string    `gorm:"type:text;not null;default:'[]'" json:"permissions_json"`
	Description     string    `gorm:"size:300" json:"description"`
	IsSystem        bool      `gorm:"default:false" json:"is_system"`
	UpdatedBy       string    `gorm:"size:200" json:"updated_by"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (r *RoleDefinition) BeforeCreate(tx *gorm.DB) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	return nil
}

// Department covers both academic (Math, English, Languages, Sciences) and non-academic/estate departments
// (Finance, Security, Maintenance, Catering, Transport, Boarding, Library, Clinic).
type Department struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Name        string     `gorm:"size:150;uniqueIndex;not null" json:"name"`
	Code        string     `gorm:"size:40;uniqueIndex;not null" json:"code"`
	Category    string     `gorm:"size:32;not null;default:'ACADEMIC'" json:"category"` // ACADEMIC | FINANCE | ADMINISTRATION | ESTATE | SUPPORT
	HeadStaffID *uuid.UUID `gorm:"type:uuid;index" json:"head_staff_id,omitempty"`
	Description string     `gorm:"type:text" json:"description"`
	BudgetLimit float64    `gorm:"default:0" json:"budget_limit"`
	IsActive    bool       `gorm:"default:true;not null" json:"is_active"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (d *Department) BeforeCreate(tx *gorm.DB) error {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	return nil
}

// Staff represents Teaching Staff, Non-Teaching Staff, HoDs, Finance Staff, School Administration, and School Developers.
type Staff struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	EmployeeNo    string     `gorm:"size:64;uniqueIndex;not null" json:"employee_no"`
	FullName      string     `gorm:"size:200;not null" json:"full_name"`
	Email         string     `gorm:"size:200;uniqueIndex;not null" json:"email"`
	Phone         string     `gorm:"size:64;uniqueIndex;not null" json:"phone"`
	StaffType     string     `gorm:"size:32;not null" json:"staff_type"` // TEACHING | NON_TEACHING | ADMIN | FINANCE | DEVELOPER
	Role          string     `gorm:"size:40;not null" json:"role"`
	AdminTier     string     `gorm:"size:40" json:"admin_tier,omitempty"`
	Designation   string     `gorm:"size:120" json:"designation"`
	DepartmentID  *uuid.UUID `gorm:"type:uuid;index" json:"department_id,omitempty"`
	Salary        float64    `gorm:"default:0" json:"salary"`
	DateJoined    time.Time  `json:"date_joined"`
	IsActive      bool       `gorm:"default:true;not null" json:"is_active"`
	AvatarURL     string     `gorm:"type:text" json:"avatar_url,omitempty"`
	Address       string     `gorm:"type:text" json:"address"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	Department *Department `gorm:"foreignKey:DepartmentID" json:"department,omitempty"`
}

func (s *Staff) BeforeCreate(tx *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}

// ClassRoom represents a school class / stream (e.g., Grade 10 East, Form 4 North).
type ClassRoom struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Name           string     `gorm:"size:120;uniqueIndex;not null" json:"name"`
	GradeLevel     string     `gorm:"size:64;not null" json:"grade_level"`
	Stream         string     `gorm:"size:64" json:"stream"`
	AcademicYear   string     `gorm:"size:32;not null" json:"academic_year"`
	ClassTeacherID *uuid.UUID `gorm:"type:uuid;index" json:"class_teacher_id,omitempty"`
	RoomNumber     string     `gorm:"size:64" json:"room_number"`
	Capacity       int        `gorm:"default:40" json:"capacity"`
	IsActive       bool       `gorm:"default:true;not null" json:"is_active"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	ClassTeacher *Staff `gorm:"foreignKey:ClassTeacherID" json:"class_teacher,omitempty"`
}

func (c *ClassRoom) BeforeCreate(tx *gorm.DB) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return nil
}

// UnitSubject represents a subject/unit taught within a class by a specific Subject Teacher.
type UnitSubject struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Code         string     `gorm:"size:40;not null;index" json:"code"`
	Name         string     `gorm:"size:150;not null" json:"name"`
	DepartmentID *uuid.UUID `gorm:"type:uuid;index" json:"department_id,omitempty"`
	ClassID      uuid.UUID  `gorm:"type:uuid;index;not null" json:"class_id"`
	TeacherID    *uuid.UUID `gorm:"type:uuid;index" json:"teacher_id,omitempty"`
	Credits      int        `gorm:"default:1" json:"credits"`
	ScheduleInfo string     `gorm:"size:255" json:"schedule_info"`
	IsActive     bool       `gorm:"default:true;not null" json:"is_active"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	Department *Department `gorm:"foreignKey:DepartmentID" json:"department,omitempty"`
	ClassRoom  *ClassRoom  `gorm:"foreignKey:ClassID" json:"class_room,omitempty"`
	Teacher    *Staff      `gorm:"foreignKey:TeacherID" json:"teacher,omitempty"`
}

func (u *UnitSubject) BeforeCreate(tx *gorm.DB) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	return nil
}

// Student represents an enrolled student in a school.
type Student struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	AdmissionNo    string     `gorm:"size:64;uniqueIndex;not null" json:"admission_no"`
	FullName       string     `gorm:"size:200;not null" json:"full_name"`
	Email          string     `gorm:"size:200;uniqueIndex;not null" json:"email"`
	Phone          string     `gorm:"size:64" json:"phone"`
	Gender         string     `gorm:"size:24" json:"gender"`
	DateOfBirth    string     `gorm:"size:32" json:"date_of_birth"`
	ClassID        *uuid.UUID `gorm:"type:uuid;index" json:"class_id,omitempty"`
	BoardingStatus string     `gorm:"size:32;default:'DAY'" json:"boarding_status"` // DAY | BOARDER
	GuardianName   string     `gorm:"size:200" json:"guardian_name"`
	GuardianPhone  string     `gorm:"size:64" json:"guardian_phone"`
	MedicalNotes   string     `gorm:"type:text" json:"medical_notes"`
	IsActive       bool       `gorm:"default:true;not null" json:"is_active"`
	EnrolledAt     time.Time  `json:"enrolled_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	ClassRoom *ClassRoom `gorm:"foreignKey:ClassID" json:"class_room,omitempty"`
}

func (s *Student) BeforeCreate(tx *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}

// StudentUnitEnrollment maps students to specific units/subjects (enables strict Subject Teacher scoping).
type StudentUnitEnrollment struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	StudentID uuid.UUID `gorm:"type:uuid;index:idx_stu_unit,unique;not null" json:"student_id"`
	UnitID    uuid.UUID `gorm:"type:uuid;index:idx_stu_unit,unique;not null" json:"unit_id"`
	IsActive  bool      `gorm:"default:true;not null" json:"is_active"`
	CreatedAt time.Time `json:"created_at"`

	Student *Student     `gorm:"foreignKey:StudentID" json:"student,omitempty"`
	Unit    *UnitSubject `gorm:"foreignKey:UnitID" json:"unit,omitempty"`
}

func (e *StudentUnitEnrollment) BeforeCreate(tx *gorm.DB) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return nil
}

// ParentGuardian represents a parent or guardian linked to one or more students.
type ParentGuardian struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	FullName     string    `gorm:"size:200;not null" json:"full_name"`
	Email        string    `gorm:"size:200;uniqueIndex;not null" json:"email"`
	Phone        string    `gorm:"size:64;uniqueIndex;not null" json:"phone"`
	Relationship string    `gorm:"size:64;default:'Guardian'" json:"relationship"`
	Occupation   string    `gorm:"size:120" json:"occupation"`
	Address      string    `gorm:"type:text" json:"address"`
	IsActive     bool      `gorm:"default:true;not null" json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (p *ParentGuardian) BeforeCreate(tx *gorm.DB) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return nil
}

// ParentStudentLink connects a ParentGuardian to a Student.
type ParentStudentLink struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	ParentID     uuid.UUID `gorm:"type:uuid;index:idx_parent_stu,unique;not null" json:"parent_id"`
	StudentID    uuid.UUID `gorm:"type:uuid;index:idx_parent_stu,unique;not null" json:"student_id"`
	Relationship string    `gorm:"size:64;default:'Parent'" json:"relationship"`
	IsPrimary    bool      `gorm:"default:true" json:"is_primary"`
	CreatedAt    time.Time `json:"created_at"`

	Parent  *ParentGuardian `gorm:"foreignKey:ParentID" json:"parent,omitempty"`
	Student *Student        `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (l *ParentStudentLink) BeforeCreate(tx *gorm.DB) error {
	if l.ID == uuid.Nil {
		l.ID = uuid.New()
	}
	return nil
}

// AcademicTerm configures custom school terms / semesters.
type AcademicTerm struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	Name         string    `gorm:"size:100;not null" json:"name"` // e.g., "Term 1 2026"
	AcademicYear string    `gorm:"size:32;not null" json:"academic_year"`
	StartDate    time.Time `json:"start_date"`
	EndDate      time.Time `json:"end_date"`
	IsCurrent    bool      `gorm:"default:false" json:"is_current"`
	CreatedAt    time.Time `json:"created_at"`
}

func (t *AcademicTerm) BeforeCreate(tx *gorm.DB) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	return nil
}

// GradingScale allows each school to customize its grading bands.
type GradingScale struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	Grade     string    `gorm:"size:16;not null" json:"grade"` // A, A-, B+, etc.
	MinScore  float64   `gorm:"not null" json:"min_score"`
	MaxScore  float64   `gorm:"not null" json:"max_score"`
	Points    float64   `gorm:"not null" json:"points"`
	Remarks   string    `gorm:"size:120" json:"remarks"`
	CreatedAt time.Time `json:"created_at"`
}

func (g *GradingScale) BeforeCreate(tx *gorm.DB) error {
	if g.ID == uuid.Nil {
		g.ID = uuid.New()
	}
	return nil
}

package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Facility represents buildings, classrooms, labs, halls, sports grounds, and estate spaces.
type Facility struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Name         string     `gorm:"size:180;not null" json:"name"`
	Code         string     `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Category     string     `gorm:"size:64;not null" json:"category"` // CLASSROOM | LAB | HALL | SPORTS_FIELD | OFFICE | WORKSHOP | DINING
	DepartmentID *uuid.UUID `gorm:"type:uuid;index" json:"department_id,omitempty"`
	Location     string     `gorm:"size:200" json:"location"`
	Capacity     int        `gorm:"default:0" json:"capacity"`
	Condition    string     `gorm:"size:32;default:'GOOD'" json:"condition"` // GOOD | FAIR | NEEDS_REPAIR | UNDER_MAINTENANCE
	IsAvailable  bool       `gorm:"default:true" json:"is_available"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (f *Facility) BeforeCreate(tx *gorm.DB) error {
	if f.ID == uuid.Nil {
		f.ID = uuid.New()
	}
	return nil
}

// AssetItem tracks school equipment, inventory, computers, furniture, lab apparatus.
type AssetItem struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	AssetTag      string     `gorm:"size:64;uniqueIndex;not null" json:"asset_tag"`
	Name          string     `gorm:"size:200;not null" json:"name"`
	Category      string     `gorm:"size:64;not null" json:"category"` // IT | FURNITURE | LAB_EQUIPMENT | SPORTS | KITCHEN | VEHICLE_PART
	DepartmentID  *uuid.UUID `gorm:"type:uuid;index" json:"department_id,omitempty"`
	FacilityID    *uuid.UUID `gorm:"type:uuid;index" json:"facility_id,omitempty"`
	Quantity      int        `gorm:"default:1" json:"quantity"`
	UnitCost      float64    `gorm:"default:0" json:"unit_cost"`
	Condition     string     `gorm:"size:32;default:'GOOD'" json:"condition"` // GOOD | DAMAGED | LOST | RETIRED
	AssignedTo    string     `gorm:"size:200" json:"assigned_to"`
	PurchasedAt   *time.Time `json:"purchased_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (a *AssetItem) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// MaintenanceTicket tracks estate repairs & facility work orders.
type MaintenanceTicket struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Title         string     `gorm:"size:200;not null" json:"title"`
	Description   string     `gorm:"type:text" json:"description"`
	FacilityID    *uuid.UUID `gorm:"type:uuid;index" json:"facility_id,omitempty"`
	AssetID       *uuid.UUID `gorm:"type:uuid;index" json:"asset_id,omitempty"`
	Priority      string     `gorm:"size:24;default:'MEDIUM'" json:"priority"` // LOW | MEDIUM | HIGH | CRITICAL
	Status        string     `gorm:"size:32;default:'OPEN'" json:"status"`     // OPEN | IN_PROGRESS | RESOLVED | CLOSED
	EstimatedCost float64    `gorm:"default:0" json:"estimated_cost"`
	ReportedByID  uuid.UUID  `gorm:"type:uuid" json:"reported_by_id"`
	AssignedToID  *uuid.UUID `gorm:"type:uuid" json:"assigned_to_id,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (m *MaintenanceTicket) BeforeCreate(tx *gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}

// Dormitory represents a boarding hostel / house.
type Dormitory struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Name         string     `gorm:"size:120;uniqueIndex;not null" json:"name"`
	Gender       string     `gorm:"size:24;not null" json:"gender"` // BOYS | GIRLS | MIXED
	Capacity     int        `gorm:"not null" json:"capacity"`
	OccupiedBeds int        `gorm:"default:0" json:"occupied_beds"`
	WardenID     *uuid.UUID `gorm:"type:uuid" json:"warden_id,omitempty"`
	IsActive     bool       `gorm:"default:true" json:"is_active"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (d *Dormitory) BeforeCreate(tx *gorm.DB) error {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	return nil
}

// BedAllocation assigns a boarding student to a dormitory & bed.
type BedAllocation struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	DormitoryID uuid.UUID `gorm:"type:uuid;index;not null" json:"dormitory_id"`
	StudentID   uuid.UUID `gorm:"type:uuid;uniqueIndex;not null" json:"student_id"`
	BedNumber   string    `gorm:"size:32;not null" json:"bed_number"`
	AcademicYr  string    `gorm:"size:32" json:"academic_year"`
	Status      string    `gorm:"size:32;default:'ACTIVE'" json:"status"`
	CreatedAt   time.Time `json:"created_at"`

	Dormitory *Dormitory `gorm:"foreignKey:DormitoryID" json:"dormitory,omitempty"`
	Student   *Student   `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (b *BedAllocation) BeforeCreate(tx *gorm.DB) error {
	if b.ID == uuid.Nil {
		b.ID = uuid.New()
	}
	return nil
}

// HostelLeaveOut tracks student exeat / leave-out passes.
type HostelLeaveOut struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	StudentID   uuid.UUID  `gorm:"type:uuid;index;not null" json:"student_id"`
	Reason      string     `gorm:"type:text;not null" json:"reason"`
	DepartAt    time.Time  `json:"depart_at"`
	ExpectedRet time.Time  `json:"expected_return"`
	ReturnedAt  *time.Time `json:"returned_at,omitempty"`
	Status      string     `gorm:"size:32;default:'APPROVED'" json:"status"` // PENDING | APPROVED | OUT | RETURNED
	ApprovedBy  *uuid.UUID `gorm:"type:uuid" json:"approved_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`

	Student *Student `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (h *HostelLeaveOut) BeforeCreate(tx *gorm.DB) error {
	if h.ID == uuid.Nil {
		h.ID = uuid.New()
	}
	return nil
}

// Vehicle represents school buses and estate fleet vehicles.
type Vehicle struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	PlateNumber  string     `gorm:"size:32;uniqueIndex;not null" json:"plate_number"`
	Model        string     `gorm:"size:120;not null" json:"model"`
	Capacity     int        `gorm:"not null" json:"capacity"`
	DriverID     *uuid.UUID `gorm:"type:uuid" json:"driver_id,omitempty"`
	Status       string     `gorm:"size:32;default:'ACTIVE'" json:"status"` // ACTIVE | MAINTENANCE | RETIRED
	LastService  *time.Time `json:"last_service,omitempty"`
	MileageKM    int        `gorm:"default:0" json:"mileage_km"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (v *Vehicle) BeforeCreate(tx *gorm.DB) error {
	if v.ID == uuid.Nil {
		v.ID = uuid.New()
	}
	return nil
}

// TransportRoute defines school bus routes and stops.
type TransportRoute struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Name       string     `gorm:"size:150;not null" json:"name"`
	VehicleID  *uuid.UUID `gorm:"type:uuid;index" json:"vehicle_id,omitempty"`
	Stops      string     `gorm:"type:text" json:"stops"` // comma-separated or JSON stops
	TermFee    float64    `gorm:"default:0" json:"term_fee"`
	PickupTime string     `gorm:"size:32" json:"pickup_time"`
	IsActive   bool       `gorm:"default:true" json:"is_active"`
	CreatedAt  time.Time  `json:"created_at"`

	Vehicle *Vehicle `gorm:"foreignKey:VehicleID" json:"vehicle,omitempty"`
}

func (r *TransportRoute) BeforeCreate(tx *gorm.DB) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	return nil
}

// LibraryBook represents library catalog books.
type LibraryBook struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	ISBN            string    `gorm:"size:64;index" json:"isbn"`
	Title           string    `gorm:"size:255;not null" json:"title"`
	Author          string    `gorm:"size:200;not null" json:"author"`
	Category        string    `gorm:"size:80" json:"category"`
	TotalCopies     int       `gorm:"default:1" json:"total_copies"`
	AvailableCopies int       `gorm:"default:1" json:"available_copies"`
	ShelfLocation   string    `gorm:"size:64" json:"shelf_location"`
	CreatedAt       time.Time `json:"created_at"`
}

func (b *LibraryBook) BeforeCreate(tx *gorm.DB) error {
	if b.ID == uuid.Nil {
		b.ID = uuid.New()
	}
	return nil
}

// LibraryLoan tracks book borrowing and returns.
type LibraryLoan struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	BookID     uuid.UUID  `gorm:"type:uuid;index;not null" json:"book_id"`
	StudentID  uuid.UUID  `gorm:"type:uuid;index;not null" json:"student_id"`
	IssuedAt   time.Time  `json:"issued_at"`
	DueAt      time.Time  `json:"due_at"`
	ReturnedAt *time.Time `json:"returned_at,omitempty"`
	Status     string     `gorm:"size:32;default:'BORROWED'" json:"status"` // BORROWED | RETURNED | OVERDUE
	CreatedAt  time.Time  `json:"created_at"`

	Book    *LibraryBook `gorm:"foreignKey:BookID" json:"book,omitempty"`
	Student *Student     `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (l *LibraryLoan) BeforeCreate(tx *gorm.DB) error {
	if l.ID == uuid.Nil {
		l.ID = uuid.New()
	}
	return nil
}

// ClinicVisit records infirmary / school health clinic logs.
type ClinicVisit struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	StudentID   uuid.UUID `gorm:"type:uuid;index;not null" json:"student_id"`
	Symptoms    string    `gorm:"type:text;not null" json:"symptoms"`
	Diagnosis   string    `gorm:"type:text" json:"diagnosis"`
	Treatment   string    `gorm:"type:text" json:"treatment"`
	AttendedBy  string    `gorm:"size:150" json:"attended_by"`
	ParentNotif bool      `gorm:"default:false" json:"parent_notified"`
	VisitedAt   time.Time `json:"visited_at"`
	CreatedAt   time.Time `json:"created_at"`

	Student *Student `gorm:"foreignKey:StudentID" json:"student,omitempty"`
}

func (c *ClinicVisit) BeforeCreate(tx *gorm.DB) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return nil
}

// CafeteriaMealPlan manages school dining / catering schedules.
type CafeteriaMealPlan struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	DayOfWeek  string    `gorm:"size:24;not null" json:"day_of_week"`
	MealType   string    `gorm:"size:32;not null" json:"meal_type"` // BREAKFAST | LUNCH | DINNER | SNACK
	MenuItems  string    `gorm:"type:text;not null" json:"menu_items"`
	Calories   int       `gorm:"default:0" json:"calories"`
	CostPerDay float64   `gorm:"default:0" json:"cost_per_day"`
	CreatedAt  time.Time `json:"created_at"`
}

func (m *CafeteriaMealPlan) BeforeCreate(tx *gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}

// SchoolEvent represents department or school-wide events (e.g., Math Symposium, Sports Day).
// Events with budgets automatically create a 2-step ApprovalRequest for Finance!
type SchoolEvent struct {
	ID              uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Title           string     `gorm:"size:255;not null" json:"title"`
	Description     string     `gorm:"type:text" json:"description"`
	DepartmentID    *uuid.UUID `gorm:"type:uuid;index" json:"department_id,omitempty"`
	Category        string     `gorm:"size:64;default:'ACADEMIC'" json:"category"` // ACADEMIC | SPORTS | CULTURAL | CLUB | ESTATE | GENERAL
	Venue           string     `gorm:"size:200" json:"venue"`
	StartTime       time.Time  `json:"start_time"`
	EndTime         time.Time  `json:"end_time"`
	EstimatedBudget float64    `gorm:"default:0" json:"estimated_budget"`
	FinanceStatus   string     `gorm:"size:32;default:'NOT_REQUIRED'" json:"finance_status"` // NOT_REQUIRED | PENDING_FINANCE | APPROVED | REJECTED
	ApprovalID      *uuid.UUID `gorm:"type:uuid" json:"approval_id,omitempty"`
	OrganizedByID   uuid.UUID  `gorm:"type:uuid" json:"organized_by_id"`
	OrganizerName   string     `gorm:"size:200" json:"organizer_name"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`

	Department *Department `gorm:"foreignKey:DepartmentID" json:"department,omitempty"`
}

func (e *SchoolEvent) BeforeCreate(tx *gorm.DB) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return nil
}

// ClubSport tracks co-curricular clubs and sports teams.
type ClubSport struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Name         string     `gorm:"size:150;uniqueIndex;not null" json:"name"`
	Category     string     `gorm:"size:32;not null" json:"category"` // CLUB | SPORT | SOCIETY
	PatronID     *uuid.UUID `gorm:"type:uuid" json:"patron_id,omitempty"`
	MeetingDay   string     `gorm:"size:64" json:"meeting_day"`
	MemberCount  int        `gorm:"default:0" json:"member_count"`
	AnnualBudget float64    `gorm:"default:0" json:"annual_budget"`
	CreatedAt    time.Time  `json:"created_at"`
}

func (c *ClubSport) BeforeCreate(tx *gorm.DB) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return nil
}

// DepartmentTask lets Heads of Department assign duties, tasks, and classes within their department.
type DepartmentTask struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	DepartmentID  uuid.UUID  `gorm:"type:uuid;index;not null" json:"department_id"`
	Title         string     `gorm:"size:255;not null" json:"title"`
	Description   string     `gorm:"type:text" json:"description"`
	AssignedToID  uuid.UUID  `gorm:"type:uuid;index;not null" json:"assigned_to_id"`
	AssignedByID  uuid.UUID  `gorm:"type:uuid;not null" json:"assigned_by_id"`
	DueDate       *time.Time `json:"due_date,omitempty"`
	Priority      string     `gorm:"size:24;default:'MEDIUM'" json:"priority"`
	Status        string     `gorm:"size:32;default:'ASSIGNED'" json:"status"` // ASSIGNED | IN_PROGRESS | COMPLETED
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	Department *Department `gorm:"foreignKey:DepartmentID" json:"department,omitempty"`
	AssignedTo *Staff      `gorm:"foreignKey:AssignedToID" json:"assigned_to,omitempty"`
}

func (t *DepartmentTask) BeforeCreate(tx *gorm.DB) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	return nil
}

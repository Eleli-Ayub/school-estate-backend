package handlers

import (
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/models"
	"gorm.io/gorm"
)

func orgEmailCfg(org *models.Organization) *models.OrganizationEmailConfig {
	if org == nil {
		return nil
	}
	return org.EmailConfig
}

func orgDisplayName(org *models.Organization) string {
	if org != nil && org.Name != "" {
		return org.Name
	}
	return "School Estate"
}

func parentEmailsForStudent(db *gorm.DB, studentID uuid.UUID) []string {
	var links []models.ParentStudentLink
	db.Where("student_id = ?", studentID).Find(&links)
	if len(links) == 0 {
		return nil
	}
	parentIDs := make([]uuid.UUID, 0, len(links))
	for _, l := range links {
		parentIDs = append(parentIDs, l.ParentID)
	}
	var emails []string
	db.Model(&models.ParentGuardian{}).Where("id IN ? AND is_active = true", parentIDs).Pluck("email", &emails)
	return emails
}

func studentEmailsForClass(db *gorm.DB, classID uuid.UUID) []string {
	var emails []string
	db.Model(&models.Student{}).Where("class_id = ? AND is_active = true", classID).Pluck("email", &emails)
	return emails
}

func studentAndParentEmailsForClass(db *gorm.DB, classID uuid.UUID) []string {
	var students []models.Student
	db.Where("class_id = ? AND is_active = true", classID).Find(&students)
	out := make([]string, 0, len(students)*2)
	for _, s := range students {
		if s.Email != "" {
			out = append(out, s.Email)
		}
		out = append(out, parentEmailsForStudent(db, s.ID)...)
	}
	return out
}

func financeAndAdminEmails(db *gorm.DB) []string {
	var emails []string
	db.Model(&models.Staff{}).
		Where("is_active = true AND role IN ?", []string{models.RoleFinance, models.RoleAdmin}).
		Pluck("email", &emails)
	return emails
}

func staffEmailByID(db *gorm.DB, staffID uuid.UUID) string {
	var s models.Staff
	if db.Select("email").First(&s, "id = ?", staffID).Error == nil {
		return s.Email
	}
	return ""
}

func activeEmailsByAudience(db *gorm.DB, audience string, classID *uuid.UUID) []string {
	var out []string
	switch audience {
	case "ALL_STAFF":
		db.Model(&models.Staff{}).Where("is_active = true").Pluck("email", &out)
	case "TEACHERS":
		db.Model(&models.Staff{}).Where("is_active = true AND role = ?", models.RoleTeacher).Pluck("email", &out)
	case "PARENTS":
		db.Model(&models.ParentGuardian{}).Where("is_active = true").Pluck("email", &out)
	case "STUDENTS":
		db.Model(&models.Student{}).Where("is_active = true").Pluck("email", &out)
	case "CLASS":
		if classID != nil {
			out = studentAndParentEmailsForClass(db, *classID)
		}
	case "EVERYONE":
		var staffEmails, parentEmails, studentEmails []string
		db.Model(&models.Staff{}).Where("is_active = true").Pluck("email", &staffEmails)
		db.Model(&models.ParentGuardian{}).Where("is_active = true").Pluck("email", &parentEmails)
		db.Model(&models.Student{}).Where("is_active = true").Pluck("email", &studentEmails)
		out = append(out, staffEmails...)
		out = append(out, parentEmails...)
		out = append(out, studentEmails...)
	}
	return out
}

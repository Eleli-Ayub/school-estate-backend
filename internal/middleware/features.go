package middleware

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/school-estate/school-estate-backend/internal/models"
)

type featureRule struct {
	prefix      string
	moduleKey   string
	moduleLabel string
	writeKey    string
	writeLabel  string
}

var schoolFeatureRules = []featureRule{
	{prefix: "/api/v1/classes", moduleKey: "classes", moduleLabel: "Classes", writeKey: "allow_modify_classes", writeLabel: "modifying classes"},
	{prefix: "/api/v1/units", moduleKey: "subjects", moduleLabel: "Subjects / Units", writeKey: "allow_modify_subjects", writeLabel: "modifying subjects/units"},
	{prefix: "/api/v1/students", moduleKey: "students", moduleLabel: "Students", writeKey: "allow_modify_students", writeLabel: "modifying students"},
	{prefix: "/api/v1/staff", moduleKey: "staff", moduleLabel: "Teachers & Staff", writeKey: "allow_modify_staff", writeLabel: "modifying teachers & staff"},
	{prefix: "/api/v1/parents", moduleKey: "parents", moduleLabel: "Parents", writeKey: "allow_modify_parents", writeLabel: "modifying parents"},
	{prefix: "/api/v1/departments", moduleKey: "departments", moduleLabel: "Departments", writeKey: "allow_modify_departments", writeLabel: "modifying departments"},
	{prefix: "/api/v1/exams", moduleKey: "exams", moduleLabel: "Exams & Grades", writeKey: "allow_modify_exams", writeLabel: "modifying exams & grades"},
	{prefix: "/api/v1/assignments", moduleKey: "assignments", moduleLabel: "Assignments", writeKey: "allow_modify_assignments", writeLabel: "modifying assignments"},
	{prefix: "/api/v1/finance", moduleKey: "finance", moduleLabel: "Finance & Fees", writeKey: "allow_modify_finance", writeLabel: "modifying finance & fees"},
	{prefix: "/api/v1/estate/dormitories", moduleKey: "hostel", moduleLabel: "Hostels & Boarding", writeKey: "allow_modify_hostel", writeLabel: "modifying hostels"},
	{prefix: "/api/v1/estate/bed-allocations", moduleKey: "hostel", moduleLabel: "Hostels & Boarding", writeKey: "allow_modify_hostel", writeLabel: "modifying hostel bed allocations"},
	{prefix: "/api/v1/estate/vehicles", moduleKey: "transport", moduleLabel: "Transport & Fleet", writeKey: "allow_modify_transport", writeLabel: "modifying transport vehicles"},
	{prefix: "/api/v1/estate/routes", moduleKey: "transport", moduleLabel: "Transport & Fleet", writeKey: "allow_modify_transport", writeLabel: "modifying transport routes"},
	{prefix: "/api/v1/estate/library", moduleKey: "library", moduleLabel: "Library", writeKey: "allow_modify_library", writeLabel: "modifying library books & loans"},
	{prefix: "/api/v1/estate/facilities", moduleKey: "facilities", moduleLabel: "Facilities & Assets", writeKey: "allow_modify_facilities", writeLabel: "modifying facilities"},
	{prefix: "/api/v1/estate/assets", moduleKey: "facilities", moduleLabel: "Facilities & Assets", writeKey: "allow_modify_facilities", writeLabel: "modifying assets"},
	{prefix: "/api/v1/estate/maintenance", moduleKey: "facilities", moduleLabel: "Facilities & Assets", writeKey: "allow_modify_facilities", writeLabel: "modifying maintenance tickets"},
	{prefix: "/api/v1/estate/clinic", moduleKey: "clinic_cafeteria", moduleLabel: "Clinic & Cafeteria", writeKey: "allow_modify_facilities", writeLabel: "modifying clinic records"},
	{prefix: "/api/v1/estate/cafeteria", moduleKey: "clinic_cafeteria", moduleLabel: "Clinic & Cafeteria", writeKey: "allow_modify_facilities", writeLabel: "modifying cafeteria meal plans"},
	{prefix: "/api/v1/estate/events", moduleKey: "events", moduleLabel: "Notice Board & Events", writeKey: "allow_modify_events", writeLabel: "modifying events & notices"},
	{prefix: "/api/v1/estate/clubs", moduleKey: "events", moduleLabel: "Notice Board & Events", writeKey: "allow_modify_events", writeLabel: "modifying clubs & sports"},
	{prefix: "/api/v1/estate/department-tasks", moduleKey: "departments", moduleLabel: "Departments", writeKey: "allow_modify_departments", writeLabel: "modifying department tasks"},
	{prefix: "/api/v1/communications", moduleKey: "communications", moduleLabel: "Email Invites & Communications", writeKey: "allow_modify_events", writeLabel: "sending invites or email broadcasts"},
	{prefix: "/api/v1/imports", moduleKey: "imports_exports", moduleLabel: "Imports & Exports", writeKey: "allow_imports", writeLabel: "importing data"},
	{prefix: "/api/v1/exports", moduleKey: "imports_exports", moduleLabel: "Imports & Exports"},
	{prefix: "/api/v1/branding", writeKey: "allow_modify_branding", writeLabel: "modifying school theme & branding"},
}

// EnforceSchoolFeatures enforces Back Office per-school module toggles and write locks on all non-SUPER_ADMIN users.
func EnforceSchoolFeatures() gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := GetClaims(c)
		// Platform Back Office (SUPER_ADMIN) can always manage every school module regardless of locks
		if claims != nil && claims.Role == models.RoleSuperAdmin {
			c.Next()
			return
		}

		org := GetTenantOrg(c)
		if org == nil || org.Branding == nil {
			c.Next()
			return
		}

		flags := models.ParseSchoolFeatures(org.Branding.CustomFlowsJSON)
		path := c.Request.URL.Path
		method := c.Request.Method
		isWrite := method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete

		for _, r := range schoolFeatureRules {
			if strings.HasPrefix(path, r.prefix) {
				if r.moduleKey != "" && !flags[r.moduleKey] {
					c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
						"error":   fmt.Sprintf("The %s module has been disabled for %s by Platform Administration.", r.moduleLabel, org.Name),
						"code":    "FEATURE_DISABLED",
						"feature": r.moduleKey,
					})
					return
				}
				if isWrite && r.writeKey != "" && !flags[r.writeKey] {
					c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
						"error":   fmt.Sprintf("Permission denied: %s has been disabled for %s by Platform Administration.", r.writeLabel, org.Name),
						"code":    "MODIFICATION_DISABLED",
						"feature": r.writeKey,
					})
					return
				}
				break
			}
		}

		c.Next()
	}
}

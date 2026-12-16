package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/school-estate/school-estate-backend/internal/database"
	"github.com/school-estate/school-estate-backend/internal/middleware"
	"github.com/school-estate/school-estate-backend/internal/models"
)

// CRUDHandler provides complete Update (PUT) and Delete (DELETE) operations across every module,
// empowering Platform Owner Back Office (SUPER_ADMIN) and School Admin/Developer to edit/update/delete any record.
type CRUDHandler struct {
	tm *database.TenantManager
}

func NewCRUDHandler(tm *database.TenantManager) *CRUDHandler {
	return &CRUDHandler{tm: tm}
}

// --- Organizations (Back Office) ---
func (h *CRUDHandler) UpdateOrganization(c *gin.Context) {
	id := c.Param("id")
	var org models.Organization
	if err := h.tm.MasterDB().First(&org, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "organization not found"})
		return
	}
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	allowed := pickFields(body, "name", "code", "subdomain", "custom_domain", "contact_email", "contact_phone", "address", "is_active")
	if err := h.tm.MasterDB().Model(&org).Updates(allowed).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "organization updated", "organization": org})
}

func (h *CRUDHandler) DeleteOrganization(c *gin.Context) {
	id := c.Param("id")
	now := time.Now().UTC()
	h.tm.MasterDB().Model(&models.UserSession{}).Where("organization_id = ? AND revoked_at IS NULL", id).Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "organization deleted"})
	h.tm.MasterDB().Where("organization_id = ?", id).Delete(&models.GlobalUserIdentity{})
	h.tm.MasterDB().Where("organization_id = ?", id).Delete(&models.OrganizationBranding{})
	h.tm.MasterDB().Where("organization_id = ?", id).Delete(&models.OrganizationEmailConfig{})
	if err := h.tm.MasterDB().Delete(&models.Organization{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "organization deleted"})
}

// --- Students ---
func (h *CRUDHandler) UpdateStudent(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	id := c.Param("id")
	var stu models.Student
	if err := db.First(&stu, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "student not found"})
		return
	}
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	allowed := pickFields(body, "admission_no", "full_name", "email", "phone", "gender", "date_of_birth", "class_id", "boarding_status", "guardian_name", "guardian_phone", "medical_notes", "is_active")
	if err := db.Model(&stu).Updates(allowed).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	syncGlobalIdentity(h.tm, org.ID.String(), id, allowed)
	db.Preload("ClassRoom").First(&stu, "id = ?", id)
	c.JSON(http.StatusOK, gin.H{"message": "student updated", "student": stu})
}

func (h *CRUDHandler) DeleteStudent(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	id := c.Param("id")
	db.Where("student_id = ?", id).Delete(&models.StudentUnitEnrollment{})
	db.Where("student_id = ?", id).Delete(&models.ParentStudentLink{})
	db.Where("student_id = ?", id).Delete(&models.BedAllocation{})
	if err := db.Delete(&models.Student{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	deleteGlobalIdentity(h.tm, org.ID.String(), id)
	c.JSON(http.StatusOK, gin.H{"message": "student deleted"})
}

// --- Staff / Teachers ---
func (h *CRUDHandler) UpdateStaff(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	id := c.Param("id")
	var st models.Staff
	if err := db.First(&st, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "staff not found"})
		return
	}
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	allowed := pickFields(body, "employee_no", "full_name", "email", "phone", "staff_type", "role", "admin_tier", "designation", "department_id", "salary", "address", "is_active")
	if err := db.Model(&st).Updates(allowed).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	syncGlobalIdentity(h.tm, org.ID.String(), id, allowed)
	db.Preload("Department").First(&st, "id = ?", id)
	c.JSON(http.StatusOK, gin.H{"message": "staff updated", "staff": st})
}

func (h *CRUDHandler) DeleteStaff(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	id := c.Param("id")
	db.Model(&models.ClassRoom{}).Where("class_teacher_id = ?", id).Update("class_teacher_id", nil)
	db.Model(&models.UnitSubject{}).Where("teacher_id = ?", id).Update("teacher_id", nil)
	if err := db.Delete(&models.Staff{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	deleteGlobalIdentity(h.tm, org.ID.String(), id)
	c.JSON(http.StatusOK, gin.H{"message": "staff deleted"})
}

// --- Parents ---
func (h *CRUDHandler) UpdateParent(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	id := c.Param("id")
	var p models.ParentGuardian
	if err := db.First(&p, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "parent not found"})
		return
	}
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	allowed := pickFields(body, "full_name", "email", "phone", "relationship", "occupation", "address", "is_active")
	if err := db.Model(&p).Updates(allowed).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	syncGlobalIdentity(h.tm, org.ID.String(), id, allowed)
	c.JSON(http.StatusOK, gin.H{"message": "parent updated", "parent": p})
}

func (h *CRUDHandler) DeleteParent(c *gin.Context) {
	db := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	id := c.Param("id")
	db.Where("parent_id = ?", id).Delete(&models.ParentStudentLink{})
	if err := db.Delete(&models.ParentGuardian{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	deleteGlobalIdentity(h.tm, org.ID.String(), id)
	c.JSON(http.StatusOK, gin.H{"message": "parent deleted"})
}

// --- Generic Tenant Entity Update & Delete Helpers ---
func (h *CRUDHandler) UpdateRecord(modelFactory func() interface{}, allowedFields ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		db := middleware.GetTenantDB(c)
		id := c.Param("id")
		rec := modelFactory()
		if err := db.First(rec, "id = ?", id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "record not found"})
			return
		}
		var body map[string]interface{}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		allowed := pickFields(body, allowedFields...)
		if err := db.Model(rec).Updates(allowed).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		db.First(rec, "id = ?", id)
		c.JSON(http.StatusOK, gin.H{"message": "updated successfully", "record": rec})
	}
}

func (h *CRUDHandler) DeleteRecord(modelFactory func() interface{}) gin.HandlerFunc {
	return func(c *gin.Context) {
		db := middleware.GetTenantDB(c)
		id := c.Param("id")
		if err := db.Delete(modelFactory(), "id = ?", id).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "deleted successfully"})
	}
}

func pickFields(body map[string]interface{}, fields ...string) map[string]interface{} {
	out := make(map[string]interface{})
	for _, f := range fields {
		if v, ok := body[f]; ok {
			if str, isStr := v.(string); isStr && strings.HasSuffix(f, "_id") && strings.TrimSpace(str) == "" {
				out[f] = nil
				continue
			}
			out[f] = v
		}
	}
	return out
}

func syncGlobalIdentity(tm *database.TenantManager, orgID, tenantUserID string, changes map[string]interface{}) {
	g := map[string]interface{}{}
	for _, k := range []string{"full_name", "email", "phone", "role", "admin_tier", "department_id", "is_active"} {
		if v, ok := changes[k]; ok {
			g[k] = v
		}
	}
	if len(g) > 0 {
		tm.MasterDB().Model(&models.GlobalUserIdentity{}).
			Where("organization_id = ? AND tenant_user_id = ?", orgID, tenantUserID).
			Updates(g)
	}
}

func deleteGlobalIdentity(tm *database.TenantManager, orgID, tenantUserID string) {
	now := time.Now().UTC()
	tm.MasterDB().Model(&models.UserSession{}).
		Where("organization_id = ? AND tenant_user_id = ? AND revoked_at IS NULL", orgID, tenantUserID).
		Updates(map[string]interface{}{"revoked_at": now, "revoke_reason": "user deleted"})
	tm.MasterDB().Where("organization_id = ? AND tenant_user_id = ?", orgID, tenantUserID).
		Delete(&models.GlobalUserIdentity{})
}

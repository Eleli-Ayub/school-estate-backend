package handlers

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/database"
	"github.com/school-estate/school-estate-backend/internal/middleware"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"github.com/school-estate/school-estate-backend/internal/services"
)

type DataIOHandler struct {
	tm  *database.TenantManager
	cfg *config.Config
}

func NewDataIOHandler(tm *database.TenantManager, cfg *config.Config) *DataIOHandler {
	return &DataIOHandler{tm: tm, cfg: cfg}
}

// UploadExcelImport runs the full malicious-file scanner (size, magic bytes, zip-bomb, macro/VBA, ClamAV, formula sanitization)
// before importing Students, Fee Structures, or Fee Payments from an Excel (.xlsx) or CSV file.
func (h *DataIOHandler) UploadExcelImport(c *gin.Context) {
	entity := strings.ToLower(c.Param("entity"))
	fileHdr, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing multipart file field 'file'"})
		return
	}

	f, err := fileHdr.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read uploaded file"})
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, h.cfg.UploadMaxBytes+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read file bytes"})
		return
	}

	// SECURITY SCAN BEFORE PARSING!
	scanRes, err := security.ScanUploadedFile(fileHdr.Filename, data, h.cfg.UploadMaxBytes, h.cfg.ClamAVEnabled, h.cfg.ClamAVAddress)
	c.Header("X-Scan-Status", scanRes.ClamAVStatus)
	if err != nil || !scanRes.Safe {
		claims := middleware.GetClaims(c)
		org := middleware.GetTenantOrg(c)
		middleware.LogAuditEvent(h.tm.MasterDB(), c, org.ID.String(), org.Name, claims.UserID, claims.Email, claims.Role,
			"SECURITY_MALICIOUS_UPLOAD_BLOCKED", "file_import", fileHdr.Filename, http.StatusBadRequest,
			fmt.Sprintf(`{"reason":%q,"mime":%q,"clamav":%q}`, scanRes.Reason, scanRes.DetectedMIME, scanRes.ClamAVStatus))
		c.JSON(http.StatusBadRequest, gin.H{
			"error":       "file rejected by security scanner: " + scanRes.Reason,
			"scan_result": scanRes,
		})
		return
	}

	rows, err := services.ParseSpreadsheetRows(fileHdr.Filename, data)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to parse spreadsheet: " + err.Error()})
		return
	}

	tenantDB := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	claims := middleware.GetClaims(c)
	actorID, _ := uuid.Parse(claims.TenantUserID)

	var summary *services.ImportSummary
	switch entity {
	case "students":
		summary, err = services.ImportStudentsFromRows(h.tm.MasterDB(), tenantDB, org.ID, rows)
	case "fee_structures":
		summary, err = services.ImportFeeStructuresFromRows(tenantDB, actorID, rows)
	case "fee_payments":
		summary, err = services.ImportFeePaymentsFromRows(tenantDB, actorID, rows)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported import entity (use students, fee_structures, or fee_payments)"})
		return
	}

	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "scan_result": scanRes})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     fmt.Sprintf("securely scanned and imported %d %s records", summary.Imported, entity),
		"scan_result": scanRes,
		"summary":     summary,
	})
}

func (h *DataIOHandler) DownloadTemplate(c *gin.Context) {
	entity := strings.ToLower(c.Param("entity"))
	data, err := services.BuildTemplateXLSX(entity)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown template entity"})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_import_template.xlsx"`, entity))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}

// InspectLegacyPostgres inspects a school's previous PostgreSQL database URL to show available tables & columns.
func (h *DataIOHandler) InspectLegacyPostgres(c *gin.Context) {
	var body struct {
		SourceURL string `json:"source_url" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tables, err := services.InspectLegacyPostgres(body.SourceURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"tables": tables})
}

// ExecuteLegacyPostgresImport migrates rows from a school's previous Postgres database into the tenant schema.
func (h *DataIOHandler) ExecuteLegacyPostgresImport(c *gin.Context) {
	var body struct {
		SourceURL    string            `json:"source_url" binding:"required"`
		SourceTable  string            `json:"source_table" binding:"required"`
		TargetEntity string            `json:"target_entity" binding:"required"` // students | fee_payments
		Mapping      map[string]string `json:"mapping" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tenantDB := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)
	claims := middleware.GetClaims(c)
	actorID, _ := uuid.Parse(claims.TenantUserID)

	summary, err := services.ImportFromLegacyPostgres(h.tm.MasterDB(), tenantDB, org.ID, actorID, body.SourceURL, body.SourceTable, body.TargetEntity, body.Mapping)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "legacy PostgreSQL data imported successfully", "summary": summary})
}

// ExportData exports Students, Exam Results, Fee Statements, or Audit Logs in PDF, DOCX, or XLSX formats!
func (h *DataIOHandler) ExportData(c *gin.Context) {
	entity := strings.ToLower(c.Param("entity"))
	format := strings.ToLower(c.DefaultQuery("format", "xlsx"))
	tenantDB := middleware.GetTenantDB(c)
	org := middleware.GetTenantOrg(c)

	tbl := services.ExportTable{
		SchoolName: org.Name,
		Subtitle:   fmt.Sprintf("Subdomain: %s", org.Subdomain),
	}

	switch entity {
	case "students":
		tbl.Title = "Student Directory Report"
		tbl.Headers = []string{"Admission No", "Full Name", "Email", "Class", "Boarding", "Guardian", "Status"}
		var students []models.Student
		tenantDB.Preload("ClassRoom").Order("full_name ASC").Find(&students)
		for _, s := range students {
			cls := "-"
			if s.ClassRoom != nil {
				cls = s.ClassRoom.Name
			}
			st := "Active"
			if !s.IsActive {
				st = "Inactive"
			}
			tbl.Rows = append(tbl.Rows, []string{s.AdmissionNo, s.FullName, s.Email, cls, s.BoardingStatus, s.GuardianName, st})
		}

	case "exam_results":
		tbl.Title = "Examination Results & Performance Report"
		tbl.Headers = []string{"Student", "Adm No", "Exam", "Unit", "Score", "Percent", "Grade", "Remarks"}
		var results []models.ExamResult
		tenantDB.Preload("Student").Preload("ExamSeries").Preload("Unit").Order("created_at DESC").Find(&results)
		for _, r := range results {
			sName, adm, exam, unit := "-", "-", "-", "-"
			if r.Student != nil {
				sName = r.Student.FullName
				adm = r.Student.AdmissionNo
			}
			if r.ExamSeries != nil {
				exam = r.ExamSeries.Title
			}
			if r.Unit != nil {
				unit = r.Unit.Name
			}
			tbl.Rows = append(tbl.Rows, []string{
				sName, adm, exam, unit,
				fmt.Sprintf("%.1f/%.0f", r.Score, r.MaxScore),
				fmt.Sprintf("%.1f%%", r.Percentage),
				r.Grade, r.Remarks,
			})
		}

	case "fees":
		tbl.Title = "School Fees & Invoices Statement"
		tbl.Headers = []string{"Invoice No", "Student", "Term", "Total", "Paid", "Balance", "Status"}
		var invoices []models.FeeInvoice
		tenantDB.Preload("Student").Order("created_at DESC").Find(&invoices)
		for _, inv := range invoices {
			sName := "-"
			if inv.Student != nil {
				sName = inv.Student.FullName
			}
			tbl.Rows = append(tbl.Rows, []string{
				inv.InvoiceNo, sName, inv.TermName,
				fmt.Sprintf("%.2f", inv.TotalAmount),
				fmt.Sprintf("%.2f", inv.PaidAmount),
				fmt.Sprintf("%.2f", inv.Balance),
				inv.Status,
			})
		}

	case "audit_logs":
		tbl.Title = "Organization System Audit Log"
		tbl.Headers = []string{"Timestamp", "User", "Role", "Action", "IP", "Location", "Device", "Status"}
		var logs []models.AuditLog
		h.tm.MasterDB().Where("organization_id = ?", org.ID).Order("created_at DESC").Limit(250).Find(&logs)
		for _, l := range logs {
			tbl.Rows = append(tbl.Rows, []string{
				l.CreatedAt.Format("2006-01-02 15:04"), l.UserEmail, l.UserRole, l.Action,
				l.IPAddress, l.GeoLocation, l.DeviceInfo, fmt.Sprintf("%d", l.StatusCode),
			})
		}

	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported export entity (use students, exam_results, fees, audit_logs)"})
		return
	}

	var out []byte
	var mime, ext string
	var err error
	switch format {
	case "pdf":
		out, err = services.ExportPDF(tbl)
		mime = "application/pdf"
		ext = "pdf"
	case "docx", "doc":
		out, err = services.ExportDOCX(tbl)
		mime = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		ext = "docx"
	case "xlsx", "excel":
		out, err = services.ExportXLSX(tbl)
		mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		ext = "xlsx"
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported format (use pdf, docx, or xlsx)"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "export failed: " + err.Error()})
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_%s.%s"`, org.Subdomain, entity, ext))
	c.Data(http.StatusOK, mime, out)
}

func (h *DataIOHandler) TenantAuditLogs(c *gin.Context) {
	org := middleware.GetTenantOrg(c)
	q := h.tm.MasterDB().Where("organization_id = ?", org.ID)
	if action := c.Query("action"); action != "" {
		q = q.Where("action ILIKE ?", "%"+action+"%")
	}
	if email := c.Query("user_email"); email != "" {
		q = q.Where("user_email ILIKE ?", "%"+email+"%")
	}
	var logs []models.AuditLog
	q.Order("created_at DESC").Limit(200).Find(&logs)
	c.JSON(http.StatusOK, gin.H{"audit_logs": logs})
}

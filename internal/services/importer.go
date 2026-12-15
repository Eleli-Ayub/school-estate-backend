package services

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/school-estate/school-estate-backend/internal/models"
	"github.com/school-estate/school-estate-backend/internal/security"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type ImportSummary struct {
	Entity   string   `json:"entity"`
	Total    int      `json:"total"`
	Imported int      `json:"imported"`
	Skipped  int      `json:"skipped"`
	Errors   []string `json:"errors,omitempty"`
}

func ParseSpreadsheetRows(filename string, data []byte) ([][]string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == ".csv" {
		r := csv.NewReader(bytes.NewReader(data))
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("parse csv: %w", err)
		}
		return sanitizeRows(rows), nil
	}

	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("open xlsx: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, errors.New("workbook has no sheets")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, err
	}
	return sanitizeRows(rows), nil
}

func sanitizeRows(rows [][]string) [][]string {
	out := make([][]string, len(rows))
	for i, row := range rows {
		clean := make([]string, len(row))
		for j, cell := range row {
			clean[j] = security.SanitizeCell(cell)
		}
		out[i] = clean
	}
	return out
}

// ImportStudentsFromRows expects header: admission_no, full_name, email, phone, gender, date_of_birth, class_name, boarding_status, guardian_name, guardian_phone
func ImportStudentsFromRows(masterDB, tenantDB *gorm.DB, orgID uuid.UUID, rows [][]string) (*ImportSummary, error) {
	if len(rows) < 2 {
		return nil, errors.New("spreadsheet must include header row and at least one data row")
	}
	summary := &ImportSummary{Entity: "students", Total: len(rows) - 1}
	defaultHash, _ := security.HashPassword("Student@12345")

	// Map class names to IDs
	var classes []models.ClassRoom
	tenantDB.Find(&classes)
	classMap := map[string]uuid.UUID{}
	for _, cl := range classes {
		classMap[strings.ToLower(strings.TrimSpace(cl.Name))] = cl.ID
	}

	for idx, r := range rows[1:] {
		if len(r) < 3 || strings.TrimSpace(r[0]) == "" {
			summary.Skipped++
			continue
		}
		col := func(i int) string {
			if i < len(r) {
				return strings.TrimSpace(r[i])
			}
			return ""
		}

		admNo := col(0)
		fullName := col(1)
		email := strings.ToLower(col(2))
		phone := col(3)
		gender := col(4)
		dob := col(5)
		className := strings.ToLower(col(6))
		boarding := strings.ToUpper(col(7))
		if boarding != "BOARDER" {
			boarding = "DAY"
		}
		gName := col(8)
		gPhone := col(9)

		var classID *uuid.UUID
		if cid, ok := classMap[className]; ok {
			classID = &cid
		}

		// Check one-email-per-organization rule
		var existing models.Student
		if err := tenantDB.Where("admission_no = ? OR email = ?", admNo, email).First(&existing).Error; err == nil {
			summary.Skipped++
			summary.Errors = append(summary.Errors, fmt.Sprintf("row %d: duplicate student %s / %s", idx+2, admNo, email))
			continue
		}

		stu := models.Student{
			AdmissionNo:    admNo,
			FullName:       fullName,
			Email:          email,
			Phone:          phone,
			Gender:         gender,
			DateOfBirth:    dob,
			ClassID:        classID,
			BoardingStatus: boarding,
			GuardianName:   gName,
			GuardianPhone:  gPhone,
			EnrolledAt:     time.Now().UTC(),
			IsActive:       true,
		}
		if err := tenantDB.Create(&stu).Error; err != nil {
			summary.Skipped++
			summary.Errors = append(summary.Errors, fmt.Sprintf("row %d: %v", idx+2, err))
			continue
		}

		// Enroll student into all units for their class
		if classID != nil {
			var units []models.UnitSubject
			tenantDB.Where("class_id = ?", *classID).Find(&units)
			for _, u := range units {
				tenantDB.Create(&models.StudentUnitEnrollment{StudentID: stu.ID, UnitID: u.ID, IsActive: true})
			}
		}

		masterDB.Create(&models.GlobalUserIdentity{
			OrganizationID: orgID,
			TenantUserID:   stu.ID,
			Email:          stu.Email,
			Phone:          stu.Phone,
			FullName:       stu.FullName,
			PasswordHash:   defaultHash,
			Role:           models.RoleStudent,
			IsActive:       true,
		})
		summary.Imported++
	}
	return summary, nil
}

// ImportFeeStructuresFromRows expects header: title, class_name, academic_year, category, amount, currency
func ImportFeeStructuresFromRows(tenantDB *gorm.DB, createdBy uuid.UUID, rows [][]string) (*ImportSummary, error) {
	if len(rows) < 2 {
		return nil, errors.New("spreadsheet must include header row and at least one data row")
	}
	summary := &ImportSummary{Entity: "fee_structures", Total: len(rows) - 1}
	var classes []models.ClassRoom
	tenantDB.Find(&classes)
	classMap := map[string]uuid.UUID{}
	for _, cl := range classes {
		classMap[strings.ToLower(strings.TrimSpace(cl.Name))] = cl.ID
	}

	for idx, r := range rows[1:] {
		if len(r) < 5 || strings.TrimSpace(r[0]) == "" {
			summary.Skipped++
			continue
		}
		amount, err := strconv.ParseFloat(strings.TrimSpace(r[4]), 64)
		if err != nil {
			summary.Skipped++
			summary.Errors = append(summary.Errors, fmt.Sprintf("row %d: invalid amount %q", idx+2, r[4]))
			continue
		}
		var classID *uuid.UUID
		if cid, ok := classMap[strings.ToLower(strings.TrimSpace(r[1]))]; ok {
			classID = &cid
		}
		curr := "USD"
		if len(r) > 5 && strings.TrimSpace(r[5]) != "" {
			curr = strings.TrimSpace(r[5])
		}
		fs := models.FeeStructure{
			Title:        strings.TrimSpace(r[0]),
			ClassID:      classID,
			AcademicYear: strings.TrimSpace(r[2]),
			Category:     strings.ToUpper(strings.TrimSpace(r[3])),
			Amount:       amount,
			Currency:     curr,
			Status:       "APPROVED",
			CreatedByID:  createdBy,
		}
		if err := tenantDB.Create(&fs).Error; err != nil {
			summary.Skipped++
			summary.Errors = append(summary.Errors, fmt.Sprintf("row %d: %v", idx+2, err))
			continue
		}
		summary.Imported++
	}
	return summary, nil
}

// ImportFeePaymentsFromRows expects header: admission_no, amount, payment_method, reference_code, notes
func ImportFeePaymentsFromRows(tenantDB *gorm.DB, recordedBy uuid.UUID, rows [][]string) (*ImportSummary, error) {
	if len(rows) < 2 {
		return nil, errors.New("spreadsheet must include header row and at least one data row")
	}
	summary := &ImportSummary{Entity: "fee_payments", Total: len(rows) - 1}

	for idx, r := range rows[1:] {
		if len(r) < 2 || strings.TrimSpace(r[0]) == "" {
			summary.Skipped++
			continue
		}
		admNo := strings.TrimSpace(r[0])
		amount, err := strconv.ParseFloat(strings.TrimSpace(r[1]), 64)
		if err != nil || amount <= 0 {
			summary.Skipped++
			summary.Errors = append(summary.Errors, fmt.Sprintf("row %d: invalid payment amount", idx+2))
			continue
		}
		var stu models.Student
		if err := tenantDB.Where("admission_no = ?", admNo).First(&stu).Error; err != nil {
			summary.Skipped++
			summary.Errors = append(summary.Errors, fmt.Sprintf("row %d: student %s not found", idx+2, admNo))
			continue
		}

		method := "EXCEL_IMPORT"
		if len(r) > 2 && strings.TrimSpace(r[2]) != "" {
			method = strings.ToUpper(strings.TrimSpace(r[2]))
		}
		ref := ""
		if len(r) > 3 {
			ref = strings.TrimSpace(r[3])
		}
		notes := ""
		if len(r) > 4 {
			notes = strings.TrimSpace(r[4])
		}

		// Apply to oldest unpaid/partial invoice if present
		var inv models.FeeInvoice
		var invID *uuid.UUID
		if err := tenantDB.Where("student_id = ? AND status IN ?", stu.ID, []string{"UNPAID", "PARTIAL", "OVERDUE"}).
			Order("created_at ASC").First(&inv).Error; err == nil {
			invID = &inv.ID
			inv.PaidAmount += amount
			inv.Balance = inv.TotalAmount - inv.PaidAmount
			if inv.Balance <= 0 {
				inv.Balance = 0
				inv.Status = "PAID"
			} else {
				inv.Status = "PARTIAL"
			}
			tenantDB.Save(&inv)
		}

		payment := models.FeePayment{
			ReceiptNo:     fmt.Sprintf("RCP-%d-%d", time.Now().Unix(), idx+1),
			StudentID:     stu.ID,
			InvoiceID:     invID,
			Amount:        amount,
			PaymentMethod: method,
			ReferenceCode: ref,
			PaidAt:        time.Now().UTC(),
			RecordedByID:  recordedBy,
			Notes:         notes,
		}
		if err := tenantDB.Create(&payment).Error; err != nil {
			summary.Skipped++
			summary.Errors = append(summary.Errors, fmt.Sprintf("row %d: %v", idx+2, err))
			continue
		}
		summary.Imported++
	}
	return summary, nil
}

// LegacyTableInfo describes a table & its columns in an external legacy PostgreSQL database.
type LegacyTableInfo struct {
	TableName string   `json:"table_name"`
	Columns   []string `json:"columns"`
	RowCount  int64    `json:"row_count"`
}

// InspectLegacyPostgres connects to a school's previous PostgreSQL database URL and lists public tables & columns.
func InspectLegacyPostgres(sourceURL string) ([]LegacyTableInfo, error) {
	db, err := sql.Open("postgres", sourceURL)
	if err != nil {
		return nil, fmt.Errorf("open legacy postgres: %w", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping legacy postgres: %w", err)
	}

	rows, err := db.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY table_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []LegacyTableInfo
	for rows.Next() {
		var tname string
		if err := rows.Scan(&tname); err != nil {
			continue
		}
		colRows, err := db.Query(`SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position`, tname)
		var cols []string
		if err == nil {
			for colRows.Next() {
				var col string
				if colRows.Scan(&col) == nil {
					cols = append(cols, col)
				}
			}
			colRows.Close()
		}
		var cnt int64
		_ = db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM "%s"`, strings.ReplaceAll(tname, `"`, ""))).Scan(&cnt)
		tables = append(tables, LegacyTableInfo{TableName: tname, Columns: cols, RowCount: cnt})
	}
	return tables, nil
}

// ImportFromLegacyPostgres imports students or fee payments from a legacy Postgres table using column mappings.
func ImportFromLegacyPostgres(masterDB, tenantDB *gorm.DB, orgID, actorID uuid.UUID, sourceURL, sourceTable, targetEntity string, mapping map[string]string) (*ImportSummary, error) {
	db, err := sql.Open("postgres", sourceURL)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	safeTable := strings.ReplaceAll(sourceTable, `"`, "")
	q := fmt.Sprintf(`SELECT * FROM "%s" LIMIT 5000`, safeTable)
	rows, err := db.Query(q)
	if err != nil {
		return nil, fmt.Errorf("query legacy table %s: %w", safeTable, err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var rawData []map[string]string
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		rowMap := map[string]string{}
		for i, c := range cols {
			if vals[i] == nil {
				rowMap[c] = ""
			} else if b, ok := vals[i].([]byte); ok {
				rowMap[c] = string(b)
			} else {
				rowMap[c] = fmt.Sprintf("%v", vals[i])
			}
		}
		rawData = append(rawData, rowMap)
	}

	if targetEntity == "students" {
		tableRows := [][]string{{"admission_no", "full_name", "email", "phone", "gender", "date_of_birth", "class_name", "boarding_status", "guardian_name", "guardian_phone"}}
		for _, r := range rawData {
			tableRows = append(tableRows, []string{
				r[mapping["admission_no"]],
				r[mapping["full_name"]],
				r[mapping["email"]],
				r[mapping["phone"]],
				r[mapping["gender"]],
				r[mapping["date_of_birth"]],
				r[mapping["class_name"]],
				r[mapping["boarding_status"]],
				r[mapping["guardian_name"]],
				r[mapping["guardian_phone"]],
			})
		}
		return ImportStudentsFromRows(masterDB, tenantDB, orgID, tableRows)
	}

	if targetEntity == "fee_payments" {
		tableRows := [][]string{{"admission_no", "amount", "payment_method", "reference_code", "notes"}}
		for _, r := range rawData {
			tableRows = append(tableRows, []string{
				r[mapping["admission_no"]],
				r[mapping["amount"]],
				r[mapping["payment_method"]],
				r[mapping["reference_code"]],
				r[mapping["notes"]],
			})
		}
		return ImportFeePaymentsFromRows(tenantDB, actorID, tableRows)
	}

	return nil, fmt.Errorf("unsupported target entity: %s (supported: students, fee_payments)", targetEntity)
}

// BuildTemplateXLSX generates a clean downloadable Excel import template for Students, Fees, or Payments.
func BuildTemplateXLSX(entity string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)

	var headers []string
	var sample []string
	switch entity {
	case "students":
		headers = []string{"admission_no", "full_name", "email", "phone", "gender", "date_of_birth", "class_name", "boarding_status", "guardian_name", "guardian_phone"}
		sample = []string{"ADM-2026-101", "Jane Doe", "jane.doe@schoola.com", "+254700111222", "Female", "2011-05-14", "Grade 10 East", "BOARDER", "John Doe", "+254700111200"}
	case "fee_structures":
		headers = []string{"title", "class_name", "academic_year", "category", "amount", "currency"}
		sample = []string{"Term 2 Tuition", "Grade 10 East", "2026", "TUITION", "950", "USD"}
	case "fee_payments":
		headers = []string{"admission_no", "amount", "payment_method", "reference_code", "notes"}
		sample = []string{"ADM-2026-001", "400", "BANK", "TXN-883920", "Balance settlement"}
	default:
		return nil, io.ErrUnexpectedEOF
	}

	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}
	for i, s := range sample {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		_ = f.SetCellValue(sheet, cell, s)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

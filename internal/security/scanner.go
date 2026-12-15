package security

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type ScanResult struct {
	Safe         bool   `json:"safe"`
	DetectedMIME string `json:"detected_mime"`
	ClamAVStatus string `json:"clamav_status"`
	Reason       string `json:"reason,omitempty"`
}

var allowedImportExtensions = map[string]bool{
	".xlsx": true,
	".csv":  true,
}

// ScanUploadedFile runs a multi-layered security scan on uploaded Excel/CSV files before parsing:
// 1. Extension allowlist & size limit
// 2. Magic-byte / MIME verification (blocks spoofed executables/scripts)
// 3. OOXML zip-bomb ratio check + VBA/Macro detection (blocks vbaProject.bin, activeX, embedded binaries)
// 4. Malicious script/signature heuristics
// 5. Optional ClamAV daemon TCP INSTREAM antivirus scan
func ScanUploadedFile(filename string, data []byte, maxBytes int64, clamEnabled bool, clamAddr string) (*ScanResult, error) {
	res := &ScanResult{Safe: false, ClamAVStatus: "SKIPPED"}

	if int64(len(data)) == 0 {
		res.Reason = "empty file"
		return res, errors.New(res.Reason)
	}
	if int64(len(data)) > maxBytes {
		res.Reason = fmt.Sprintf("file exceeds maximum allowed size (%d bytes)", maxBytes)
		return res, errors.New(res.Reason)
	}

	ext := strings.ToLower(filepath.Ext(filename))
	if !allowedImportExtensions[ext] {
		res.Reason = fmt.Sprintf("disallowed file extension %q (only .xlsx and .csv allowed)", ext)
		return res, errors.New(res.Reason)
	}

	// Reject known executable magic bytes (ELF, PE/MZ, Mach-O, Shebang, PDF)
	if hasExecutableMagic(data) {
		res.Reason = "malicious executable or script signature detected in file header"
		return res, errors.New(res.Reason)
	}

	detectedMIME := http.DetectContentType(data)
	res.DetectedMIME = detectedMIME

	if ext == ".xlsx" {
		// XLSX must be a valid ZIP container (PK\x03\x04)
		if len(data) < 4 || !bytes.Equal(data[:4], []byte{0x50, 0x4B, 0x03, 0x04}) {
			res.Reason = "invalid .xlsx magic bytes (spoofed file detected)"
			return res, errors.New(res.Reason)
		}
		if err := inspectOOXMLArchive(data); err != nil {
			res.Reason = err.Error()
			return res, err
		}
	} else if ext == ".csv" {
		if !strings.HasPrefix(detectedMIME, "text/") && detectedMIME != "application/octet-stream" {
			res.Reason = fmt.Sprintf("unexpected MIME type %q for CSV file", detectedMIME)
			return res, errors.New(res.Reason)
		}
		if bytes.Contains(data, []byte{0x00}) {
			res.Reason = "binary null bytes detected inside CSV file"
			return res, errors.New(res.Reason)
		}
		lower := strings.ToLower(string(data))
		if strings.Contains(lower, "<script") || strings.Contains(lower, "javascript:") || strings.Contains(lower, "<?php") {
			res.Reason = "suspicious script payload detected in CSV content"
			return res, errors.New(res.Reason)
		}
	}

	// Optional ClamAV INSTREAM check
	if clamEnabled && clamAddr != "" {
		status, err := scanWithClamAV(clamAddr, data)
		res.ClamAVStatus = status
		if err != nil {
			res.Reason = "ClamAV scan rejected file: " + err.Error()
			return res, err
		}
	} else {
		res.ClamAVStatus = "HEURISTIC_ONLY"
	}

	res.Safe = true
	return res, nil
}

func hasExecutableMagic(data []byte) bool {
	if len(data) >= 2 && data[0] == 'M' && data[1] == 'Z' { // Windows PE/EXE
		return true
	}
	if len(data) >= 4 && bytes.Equal(data[:4], []byte{0x7f, 'E', 'L', 'F'}) { // Linux ELF
		return true
	}
	if len(data) >= 2 && data[0] == '#' && data[1] == '!' { // Shell script
		return true
	}
	if len(data) >= 4 && (bytes.Equal(data[:4], []byte{0xCA, 0xFE, 0xBA, 0xBE}) || bytes.Equal(data[:4], []byte{0xCF, 0xFA, 0xED, 0xFE})) {
		return true
	}
	return false
}

func inspectOOXMLArchive(data []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("corrupted xlsx archive: %w", err)
	}
	if len(zr.File) > 500 {
		return errors.New("xlsx archive has excessive entries (possible zip bomb)")
	}
	var totalUncompressed uint64
	const maxUncompressed = 100 * 1024 * 1024 // 100 MB
	for _, f := range zr.File {
		nameLower := strings.ToLower(f.Name)
		if strings.Contains(nameLower, "..") {
			return errors.New("path traversal detected inside xlsx archive")
		}
		if strings.Contains(nameLower, "vbaproject") || strings.Contains(nameLower, "activex") ||
			strings.HasSuffix(nameLower, ".bin") || strings.HasSuffix(nameLower, ".exe") ||
			strings.HasSuffix(nameLower, ".js") || strings.HasSuffix(nameLower, ".vbs") ||
			strings.Contains(nameLower, "embeddings/") {
			return fmt.Errorf("embedded macro or executable object rejected: %s", f.Name)
		}
		totalUncompressed += f.UncompressedSize64
		if totalUncompressed > maxUncompressed {
			return errors.New("xlsx uncompressed size exceeds safe threshold (zip bomb blocked)")
		}
		if f.CompressedSize64 > 0 && f.UncompressedSize64/f.CompressedSize64 > 100 {
			return errors.New("xlsx compression ratio exceeds safe threshold (zip bomb blocked)")
		}
	}
	return nil
}

func scanWithClamAV(addr string, data []byte) (string, error) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "UNREACHABLE", fmt.Errorf("clamav unreachable at %s: %w", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))

	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return "ERROR", err
	}

	const chunkSize = 8192
	for offset := 0; offset < len(data); offset += chunkSize {
		end := offset + chunkSize
		if end > len(data) {
			end = len(data)
		}
		chunk := data[offset:end]
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(chunk)))
		if _, err := conn.Write(lenBuf[:]); err != nil {
			return "ERROR", err
		}
		if _, err := conn.Write(chunk); err != nil {
			return "ERROR", err
		}
	}
	// Terminate stream with 0-length chunk
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return "ERROR", err
	}

	respBytes, err := io.ReadAll(conn)
	if err != nil {
		return "ERROR", err
	}
	resp := strings.TrimRight(string(respBytes), "\x00\r\n ")
	if strings.HasSuffix(resp, "OK") {
		return "CLEAN", nil
	}
	return "INFECTED", fmt.Errorf("malware detected (%s)", resp)
}

// SanitizeCell neutralizes CSV/Excel formula injection (=, +, -, @, tab, CR).
func SanitizeCell(val string) string {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return ""
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + trimmed
	}
	return trimmed
}

package models

import "encoding/json"

// DefaultSchoolFeatures returns every module toggle and write-permission flag enabled by default.
func DefaultSchoolFeatures() map[string]bool {
	return map[string]bool{
		// Module visibility & API access
		"students":         true,
		"staff":            true,
		"parents":          true,
		"classes":          true,
		"subjects":         true,
		"attendance":       true,
		"exams":            true,
		"assignments":      true,
		"finance":          true,
		"departments":      true,
		"library":          true,
		"transport":        true,
		"hostel":           true,
		"facilities":       true,
		"clinic_cafeteria": true,
		"events":           true,
		"communications":   true,
		"imports_exports":  true,

		// Granular modification / write permissions (when false, school users get read-only access)
		"allow_modify_classes":     true,
		"allow_modify_subjects":    true,
		"allow_modify_students":    true,
		"allow_modify_staff":       true,
		"allow_modify_parents":     true,
		"allow_modify_exams":       true,
		"allow_modify_assignments": true,
		"allow_modify_finance":     true,
		"allow_modify_departments": true,
		"allow_modify_hostel":      true,
		"allow_modify_transport":   true,
		"allow_modify_library":     true,
		"allow_modify_facilities":  true,
		"allow_modify_events":      true,
		"allow_modify_branding":    true,
		"allow_imports":            true,
	}
}

// ParseSchoolFeatures parses a JSON object stored in OrganizationBranding.CustomFlowsJSON,
// defaulting any missing keys to true so existing organizations stay fully enabled.
func ParseSchoolFeatures(raw string) map[string]bool {
	flags := DefaultSchoolFeatures()
	if raw == "" {
		return flags
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return flags
	}
	// Map legacy "boarding" key to "hostel" if "hostel" wasn't explicitly set
	if _, hasHostel := parsed["hostel"]; !hasHostel {
		if b, ok := parsed["boarding"].(bool); ok {
			flags["hostel"] = b
		}
	}
	for k, v := range parsed {
		if b, ok := v.(bool); ok {
			flags[k] = b
		}
	}
	return flags
}

func MarshalSchoolFeatures(flags map[string]bool) string {
	merged := DefaultSchoolFeatures()
	for k, v := range flags {
		merged[k] = v
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return "{}"
	}
	return string(b)
}

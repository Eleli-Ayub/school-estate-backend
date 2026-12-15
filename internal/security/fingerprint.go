package security

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
)

// ComputeDeviceFingerprint binds a session to a specific client device.
// Combines client-sent X-Device-Fingerprint header with User-Agent family so a copied JWT
// cannot be replayed from another device or browser.
func ComputeDeviceFingerprint(r *http.Request) string {
	clientFP := strings.TrimSpace(r.Header.Get("X-Device-Fingerprint"))
	ua := normalizeUA(r.Header.Get("User-Agent"))
	if clientFP == "" {
		// Fallback to UA + Accept-Language when header not supplied (still blocks cross-device replay)
		clientFP = "ua:" + ua + "|lang:" + r.Header.Get("Accept-Language")
	}
	raw := fmt.Sprintf("%s||%s", clientFP, ua)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// HashToken hashes refresh tokens or sensitive secrets before persisting in Postgres.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func normalizeUA(ua string) string {
	ua = strings.TrimSpace(strings.ToLower(ua))
	if len(ua) > 180 {
		ua = ua[:180]
	}
	return ua
}

// ExtractClientIP resolves real IP behind Nginx reverse proxy headers.
func ExtractClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			return strings.TrimSpace(parts[0])
		}
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}
	host := r.RemoteAddr
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		return host[:idx]
	}
	return host
}

// ExtractGeoLocation captures location metadata from client/proxy headers or timezone.
func ExtractGeoLocation(r *http.Request) string {
	if geo := strings.TrimSpace(r.Header.Get("X-Client-Location")); geo != "" {
		return geo
	}
	if city := strings.TrimSpace(r.Header.Get("X-Geo-City")); city != "" {
		country := strings.TrimSpace(r.Header.Get("X-Geo-Country"))
		if country != "" {
			return city + ", " + country
		}
		return city
	}
	if tz := strings.TrimSpace(r.Header.Get("X-Client-Timezone")); tz != "" {
		return "TZ:" + tz
	}
	ip := ExtractClientIP(r)
	if ip == "127.0.0.1" || ip == "::1" || strings.HasPrefix(ip, "172.") || strings.HasPrefix(ip, "192.168.") {
		return "Local Network (" + ip + ")"
	}
	return "IP:" + ip
}

// ExtractDeviceName extracts human-readable device info for session & audit logs.
func ExtractDeviceName(r *http.Request) string {
	if dn := strings.TrimSpace(r.Header.Get("X-Device-Name")); dn != "" {
		return dn
	}
	ua := r.Header.Get("User-Agent")
	switch {
	case strings.Contains(ua, "Android"):
		return "Android Device"
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad") || strings.Contains(ua, "iOS"):
		return "iOS Device"
	case strings.Contains(ua, "KMM") || strings.Contains(ua, "SchoolEstateMobile"):
		return "KMM Mobile App"
	case strings.Contains(ua, "Firefox"):
		return "Firefox Browser"
	case strings.Contains(ua, "Edg"):
		return "Edge Browser"
	case strings.Contains(ua, "Chrome"):
		return "Chrome Browser"
	case strings.Contains(ua, "Safari"):
		return "Safari Browser"
	default:
		if len(ua) > 60 {
			return ua[:60]
		}
		if ua == "" {
			return "Unknown Client"
		}
		return ua
	}
}

package security

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type JWTClaims struct {
	SessionID         string `json:"sid"`
	UserID            string `json:"uid"`
	TenantUserID      string `json:"tuid"`
	OrganizationID    string `json:"oid,omitempty"`
	Subdomain         string `json:"sub_domain,omitempty"`
	Email             string `json:"email"`
	FullName          string `json:"name"`
	Role              string `json:"role"`
	AdminTier         string `json:"admin_tier,omitempty"`
	ClientType        string `json:"client_type"` // "web" | "mobile"
	DeviceFingerprint string `json:"dfp"`
	SingleSessionOnly bool   `json:"sso"`
	jwt.RegisteredClaims
}

type TokenPair struct {
	AccessToken      string
	RefreshToken     string
	JTI              string
	ExpiresAt        time.Time
	RefreshExpiresAt *time.Time
}

// GenerateAccessToken issues a signed JWT bound to session ID, JTI, and device fingerprint.
// Web Parents/Students/Teachers: max 1 hour.
// Mobile Teachers/Students/Parents: 1 hour access token + 24 hour rotating refresh token.
// Privileged Web-only (Admin/Finance/HoD/Developer/SuperAdmin): 1 hour single-session token, no refresh token.
func GenerateAccessToken(
	secret string,
	sessionID uuid.UUID,
	userID uuid.UUID,
	tenantUserID uuid.UUID,
	orgID *uuid.UUID,
	subdomain, email, fullName, role, adminTier, clientType, deviceFP string,
	singleSessionOnly bool,
) (*TokenPair, error) {
	now := time.Now().UTC()
	jti := uuid.New().String()

	// All access tokens live a maximum of 1 hour (mobile revalidates every 1 hour via refresh token up to 24h)
	accessExpiry := now.Add(1 * time.Hour)

	orgStr := ""
	if orgID != nil {
		orgStr = orgID.String()
	}

	claims := JWTClaims{
		SessionID:         sessionID.String(),
		UserID:            userID.String(),
		TenantUserID:      tenantUserID.String(),
		OrganizationID:    orgStr,
		Subdomain:         subdomain,
		Email:             email,
		FullName:          fullName,
		Role:              role,
		AdminTier:         adminTier,
		ClientType:        clientType,
		DeviceFingerprint: deviceFP,
		SingleSessionOnly: singleSessionOnly,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(accessExpiry),
			Issuer:    "school-estate-platform",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(secret))
	if err != nil {
		return nil, err
	}

	pair := &TokenPair{
		AccessToken: signed,
		JTI:         jti,
		ExpiresAt:   accessExpiry,
	}

	// Only mobile non-privileged sessions receive a 24-hour refresh token for 1-hour revalidation
	if clientType == "mobile" && !singleSessionOnly {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		pair.RefreshToken = hex.EncodeToString(raw)
		refExp := now.Add(24 * time.Hour)
		pair.RefreshExpiresAt = &refExp
	}

	return pair, nil
}

func ParseAccessToken(secret, tokenStr string) (*JWTClaims, error) {
	parsed, err := jwt.ParseWithClaims(tokenStr, &JWTClaims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := parsed.Claims.(*JWTClaims)
	if !ok || !parsed.Valid {
		return nil, errors.New("invalid token claims")
	}
	return claims, nil
}

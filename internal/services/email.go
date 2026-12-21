package services

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/school-estate/school-estate-backend/internal/config"
	"github.com/school-estate/school-estate-backend/internal/models"
)

type EmailService struct {
	platformCfg *config.Config
}

func NewEmailService(platformCfg *config.Config) *EmailService {
	return &EmailService{platformCfg: platformCfg}
}

func (s *EmailService) WebURL() string {
	if s.platformCfg != nil && s.platformCfg.WebURL != "" {
		return strings.TrimRight(s.platformCfg.WebURL, "/")
	}
	return "https://school.eleliafrika.com"
}

func (s *EmailService) BackofficeURL() string {
	if s.platformCfg != nil && s.platformCfg.BackofficeURL != "" {
		return strings.TrimRight(s.platformCfg.BackofficeURL, "/")
	}
	return "https://school-admin.eleliafrika.com"
}

// SendAsync dispatches an email in the background so API calls stay fast while logging delivery status.
func (s *EmailService) SendAsync(cfg *models.OrganizationEmailConfig, to, subject, body string) {
	to = strings.TrimSpace(to)
	if to == "" || !strings.Contains(to, "@") {
		return
	}
	var cfgCopy *models.OrganizationEmailConfig
	if cfg != nil {
		c := *cfg
		cfgCopy = &c
	}
	go func() {
		if err := s.SendEmail(cfgCopy, to, subject, body); err != nil {
			log.Printf("[EMAIL][WARN] failed to send %q to %s: %v", subject, to, err)
		} else {
			log.Printf("[EMAIL] sent %q to %s", subject, to)
		}
	}()
}

// SendBulkAsync deduplicates recipients and dispatches emails asynchronously with gentle pacing for Resend limits.
func (s *EmailService) SendBulkAsync(cfg *models.OrganizationEmailConfig, recipients []string, subject, body string) int {
	seen := make(map[string]struct{}, len(recipients))
	clean := make([]string, 0, len(recipients))
	for _, r := range recipients {
		addr := strings.ToLower(strings.TrimSpace(r))
		if addr == "" || !strings.Contains(addr, "@") {
			continue
		}
		if _, ok := seen[addr]; ok {
			continue
		}
		seen[addr] = struct{}{}
		clean = append(clean, addr)
	}
	if len(clean) == 0 {
		return 0
	}
	var cfgCopy *models.OrganizationEmailConfig
	if cfg != nil {
		c := *cfg
		cfgCopy = &c
	}
	go func() {
		for i, addr := range clean {
			if i > 0 {
				time.Sleep(250 * time.Millisecond)
			}
			if err := s.SendEmail(cfgCopy, addr, subject, body); err != nil {
				log.Printf("[EMAIL][WARN] bulk send %q to %s failed: %v", subject, addr, err)
			} else {
				log.Printf("[EMAIL] bulk sent %q to %s", subject, addr)
			}
		}
	}()
	return len(clean)
}

func (s *EmailService) defaultEmailConfig(fromName string) *models.OrganizationEmailConfig {
	if s.platformCfg == nil {
		return nil
	}
	if fromName == "" {
		fromName = s.platformCfg.DefaultFromName()
	}
	port := s.platformCfg.SMTPPort
	if port == 0 {
		port = 587
	}
	return &models.OrganizationEmailConfig{
		Provider:     "smtp",
		SMTPHost:     s.platformCfg.SMTPHost,
		SMTPPort:     port,
		SMTPUsername: s.platformCfg.SMTPUser,
		SMTPPassword: s.platformCfg.SMTPPassword,
		APIKey:       s.platformCfg.ResendAPIKey,
		FromEmail:    s.platformCfg.DefaultFromEmail(),
		FromName:     fromName,
		UseTLS:       true,
	}
}

func (s *EmailService) resolveEffectiveConfig(cfg *models.OrganizationEmailConfig) *models.OrganizationEmailConfig {
	fallback := s.defaultEmailConfig("")
	if cfg == nil {
		return fallback
	}
	eff := *cfg
	// Fall back to platform Resend settings when an org hasn't provided credentials yet
	if eff.Provider == "" {
		eff.Provider = "smtp"
	}
	if eff.Provider == "smtp" {
		if eff.SMTPHost == "" || eff.SMTPHost == "smtp.example.com" || eff.SMTPPassword == "" {
			if fallback != nil && fallback.SMTPPassword != "" {
				eff.SMTPHost = fallback.SMTPHost
				eff.SMTPPort = fallback.SMTPPort
				eff.SMTPUsername = fallback.SMTPUsername
				eff.SMTPPassword = fallback.SMTPPassword
				eff.UseTLS = true
				if eff.FromEmail == "" || strings.HasSuffix(eff.FromEmail, ".local") || strings.HasSuffix(eff.FromEmail, "liliayu.com") {
					eff.FromEmail = fallback.FromEmail
				}
			}
		}
	}
	if eff.Provider == "resend" && eff.APIKey == "" && fallback != nil && fallback.APIKey != "" {
		eff.APIKey = fallback.APIKey
		if eff.FromEmail == "" || strings.HasSuffix(eff.FromEmail, ".local") || strings.HasSuffix(eff.FromEmail, "liliayu.com") {
			eff.FromEmail = fallback.FromEmail
		}
	}
	if eff.FromName == "" && fallback != nil {
		eff.FromName = fallback.FromName
	}
	if eff.FromEmail == "" && fallback != nil {
		eff.FromEmail = fallback.FromEmail
	}
	return &eff
}

// SendEmail sends via the school's configured provider (or platform Resend SMTP/API fallback).
func (s *EmailService) SendEmail(cfg *models.OrganizationEmailConfig, to, subject, body string) error {
	eff := s.resolveEffectiveConfig(cfg)
	if eff == nil {
		return errors.New("email provider is not configured")
	}
	if strings.ContainsAny(to, "\r\n") {
		return errors.New("invalid recipient email address")
	}

	switch strings.ToLower(eff.Provider) {
	case "resend":
		return s.sendViaResend(eff, to, subject, body)
	case "sendgrid":
		return s.sendViaSendGrid(eff, to, subject, body)
	case "smtp", "":
		return s.sendViaSMTP(eff, to, subject, body)
	default:
		return fmt.Errorf("unsupported email provider: %s", eff.Provider)
	}
}

// sendViaSMTP uses STARTTLS + RFC5322 envelope sender parsing (works cleanly with Resend smtp.resend.com:587 where user is "resend").
func (s *EmailService) sendViaSMTP(cfg *models.OrganizationEmailConfig, to, subject, body string) error {
	if cfg.SMTPHost == "" || cfg.SMTPPort == 0 {
		return errors.New("SMTP host and port must be configured")
	}
	fromAddr := strings.TrimSpace(cfg.FromEmail)
	if fromAddr == "" {
		fromAddr = "noreply@eleliafrika.com"
	}
	fromHeader := fromAddr
	if cfg.FromName != "" && !strings.Contains(fromAddr, "<") {
		fromHeader = fmt.Sprintf("%s <%s>", cfg.FromName, fromAddr)
	}
	parsedSender, err := mail.ParseAddress(fromHeader)
	if err != nil || !strings.Contains(parsedSender.Address, "@") {
		return fmt.Errorf("invalid From email address: %s", fromHeader)
	}

	addr := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort))
	conn, err := net.DialTimeout("tcp", addr, 15*time.Second)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	client, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if cfg.SMTPUsername != "" {
		if err := client.Auth(smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPHost)); err != nil {
			return err
		}
	}
	if err := client.Mail(parsedSender.Address); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}

	boundary := fmt.Sprintf("sms-%d", time.Now().UnixNano())
	domainPart := "eleliafrika.com"
	if idx := strings.LastIndex(parsedSender.Address, "@"); idx >= 0 {
		domainPart = parsedSender.Address[idx+1:]
	}
	htmlBody := "<div style=\"font-family:-apple-system,Segoe UI,Roboto,sans-serif;font-size:15px;line-height:1.6;color:#111827;max-width:560px\">" +
		strings.ReplaceAll(html.EscapeString(body), "\n", "<br>") + "</div>"
	msg := strings.Join([]string{
		"From: " + fromHeader,
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"Message-ID: <" + boundary + "@" + domainPart + ">",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=" + boundary,
		"",
		"--" + boundary,
		"Content-Type: text/plain; charset=utf-8",
		"",
		body,
		"--" + boundary,
		"Content-Type: text/html; charset=utf-8",
		"",
		htmlBody,
		"--" + boundary + "--",
		"",
	}, "\r\n")
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func (s *EmailService) sendViaResend(cfg *models.OrganizationEmailConfig, to, subject, body string) error {
	if cfg.APIKey == "" {
		return errors.New("Resend API key is not configured")
	}
	from := cfg.FromEmail
	if cfg.FromName != "" && !strings.Contains(from, "<") {
		from = fmt.Sprintf("%s <%s>", cfg.FromName, cfg.FromEmail)
	}
	payload := map[string]interface{}{
		"from":    from,
		"to":      []string{to},
		"subject": subject,
		"text":    body,
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend API returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return nil
}

func (s *EmailService) sendViaSendGrid(cfg *models.OrganizationEmailConfig, to, subject, body string) error {
	if cfg.APIKey == "" {
		return errors.New("SendGrid API key is not configured")
	}
	payload := map[string]interface{}{
		"personalizations": []map[string]interface{}{
			{"to": []map[string]string{{"email": to}}},
		},
		"from":    map[string]string{"email": cfg.FromEmail, "name": cfg.FromName},
		"subject": subject,
		"content": []map[string]string{{"type": "text/plain", "value": body}},
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, "https://api.sendgrid.com/v3/mail/send", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("sendgrid API returned status %d", resp.StatusCode)
	}
	return nil
}

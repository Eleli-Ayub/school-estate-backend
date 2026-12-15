package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/smtp"
	"time"

	"github.com/school-estate/school-estate-backend/internal/models"
)

type EmailService struct{}

func NewEmailService() *EmailService {
	return &EmailService{}
}

// SendEmail sends via the school's configured provider: SMTP, Resend API, or SendGrid API.
func (s *EmailService) SendEmail(cfg *models.OrganizationEmailConfig, to, subject, body string) error {
	if cfg == nil {
		return errors.New("email provider is not configured for this organization")
	}

	switch cfg.Provider {
	case "resend":
		return s.sendViaResend(cfg, to, subject, body)
	case "sendgrid":
		return s.sendViaSendGrid(cfg, to, subject, body)
	case "smtp", "":
		return s.sendViaSMTP(cfg, to, subject, body)
	default:
		return fmt.Errorf("unsupported email provider: %s", cfg.Provider)
	}
}

func (s *EmailService) sendViaSMTP(cfg *models.OrganizationEmailConfig, to, subject, body string) error {
	if cfg.SMTPHost == "" || cfg.SMTPPort == 0 {
		return errors.New("SMTP host and port must be configured")
	}
	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)
	from := cfg.FromEmail
	if from == "" {
		from = "noreply@school.local"
	}
	msg := []byte(fmt.Sprintf("From: %s <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n",
		cfg.FromName, from, to, subject, body))

	var auth smtp.Auth
	if cfg.SMTPUsername != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPHost)
	}
	return smtp.SendMail(addr, auth, from, []string{to}, msg)
}

func (s *EmailService) sendViaResend(cfg *models.OrganizationEmailConfig, to, subject, body string) error {
	if cfg.APIKey == "" {
		return errors.New("Resend API key is not configured")
	}
	payload := map[string]interface{}{
		"from":    fmt.Sprintf("%s <%s>", cfg.FromName, cfg.FromEmail),
		"to":      []string{to},
		"subject": subject,
		"text":    body,
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("resend API returned status %d", resp.StatusCode)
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
	client := &http.Client{Timeout: 10 * time.Second}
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

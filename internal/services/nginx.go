package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// NginxService writes per-tenant Nginx server block configs into the shared tenants.d directory
// whenever a school is onboarded via the Back Office OR CLI (in addition to wildcard subdomain routing).
type NginxService struct {
	configDir  string
	baseDomain string
}

func NewNginxService(configDir, baseDomain string) *NginxService {
	return &NginxService{configDir: configDir, baseDomain: baseDomain}
}

func (n *NginxService) WriteTenantConfig(subdomain, customDomain string) (string, error) {
	if n.configDir == "" {
		return "", nil
	}
	if err := os.MkdirAll(n.configDir, 0o755); err != nil {
		return "", err
	}

	sub := strings.ToLower(strings.TrimSpace(subdomain))
	serverNames := fmt.Sprintf("%s.%s", sub, n.baseDomain)
	if strings.ToLower(n.baseDomain) != "localhost" {
		serverNames += fmt.Sprintf(" %s.localhost", sub)
	}
	if strings.TrimSpace(customDomain) != "" {
		serverNames += " " + strings.TrimSpace(customDomain)
	}

	conf := fmt.Sprintf(`# Auto-generated tenant Nginx configuration for %s
server {
    listen 80;
    server_name %s;

    client_max_body_size 20M;

    location /api/ {
        proxy_pass http://backend:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Tenant-Subdomain %s;
    }

    location /health {
        proxy_pass http://backend:8080/health;
    }

    location / {
        proxy_pass http://web:3000;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Tenant-Subdomain %s;
    }
}
`, sub, serverNames, sub, sub)

	filePath := filepath.Join(n.configDir, fmt.Sprintf("tenant-%s.conf", sub))
	if err := os.WriteFile(filePath, []byte(conf), 0o644); err != nil {
		return "", err
	}
	return filePath, nil
}

# School Estate Management System — Backend (`school-estate-backend`)

Multi-tenant Go + Gin + GORM + PostgreSQL backend powering the Whole-Estate School Management Platform.

## Highlights
- **Hybrid Database-per-Tenant Multi-Tenancy**: Central Master Postgres DB (Back Office, tenant routing, unified identities, device-bound sessions, global audit logs) + dedicated Postgres DB per school (auto-provisioned hosted DB or external BYO-DB URL).
- **Zero-Trust Device-Bound JWT Sessions**: Every JWT is bound to a backend `UserSession` + device fingerprint + IP/geo metadata. Copied JWTs fail immediately on other devices.
  - Web Parents/Students/Teachers: 1h token in `localStorage`.
  - Mobile (KMM) Teachers/Students/Parents: 1h access token + 24h rotating refresh token.
  - Admin / Finance / HoD / Developer / Back Office: Web-only, single active session, `sessionStorage` close-on-exit, no refresh token.
- **Role-Based Access & Strict Scoping**: Categorically separated Admin tiers (MD, Principal, Finance Manager, Finance Officer), Class Teacher vs Subject Teacher scoping, HoD department operations, School Developer integrations, Non-Teaching Estate staff, Student & Parent portals.
- **2-Step Maker-Checker Finance Approvals**: Enforces `approver_id != requester_id` for Event Budgets, Fee Structures, Fee Returns, Resource Procurement, and Student Savings Withdrawals.
- **Full Estate Domains**: Facilities, Assets/Inventory, Maintenance, Boarding/Hostels, Transport/Fleet, Library, Clinic, Cafeteria, Co-curricular Clubs & Events.
- **Malware-Scanned Excel/CSV Imports & Legacy Postgres Migration**: Magic bytes, OOXML zip-bomb & macro checks, ClamAV TCP scan, formula-injection sanitization, plus PDF/DOCX/XLSX exports.
- **CLI Parity (`sms-cli`)**: Onboard schools and generate Nginx tenant configs from CLI identically to the Back Office dashboard.

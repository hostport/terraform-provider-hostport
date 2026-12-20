---
page_title: "hostport_tenant_security_policy Resource - hostport"
subcategory: ""
description: |-
  Security guardrails for a Hostport tenant (MFA, session timeouts, CIDR allowlist, PAT max TTL, and MCP AI controls).
---

# hostport_tenant_security_policy (Resource)

Security guardrails for a Hostport tenant (MFA, session timeouts, CIDR allowlist, PAT max TTL, and MCP AI controls).

## Schema

### Required

- `tenant_id` (String) Target tenant ID.

### Optional

- `allow_mcp_ai_clients` (Boolean) Whether hosted MCP AI assistant clients are permitted.
- `allowed_cidrs` (List of String) Optional IPv4/IPv6 CIDR allowlist.
- `confirm_exclude_current_ip` (Boolean) Explicitly confirm saving an allowed_cidrs list that excludes the caller's IP.
- `max_ai_monthly_spend_cap` (Number) Optional monthly AI spend cap in tenant billing currency.
- `mfa_grace_period_days` (Number) MFA enrollment grace period in days (0–30).
- `mfa_strength` (String) MFA strength: any, phishing_resistant_preferred, or phishing_resistant_only.
- `pat_max_ttl_days` (Number) Maximum personal access token lifetime in days (1–365).
- `require_mfa` (Boolean) Require MFA for tenant members.
- `session_absolute_lifetime_hours` (Number) Session absolute lifetime in hours (1–720).
- `session_idle_timeout_minutes` (Number) Session idle timeout in minutes (15–10080).

### Read-Only

- `enterprise_id` (String) Parent Enterprise ID if inherited.
- `id` (String) Policy ID (matches tenant_id).
- `locked_fields` (List of String) Policy fields locked read-only by the parent Enterprise.

## Import

```terraform
import {
  to = hostport_tenant_security_policy.example
  id = "<id>"
}
```

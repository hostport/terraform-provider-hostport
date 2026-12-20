---
page_title: "hostport_tenant_security_policy Data Source - hostport"
subcategory: ""
description: |-
  Reads the effective security policy for a Hostport tenant.
---

# hostport_tenant_security_policy (Data Source)

Reads the effective security policy for a Hostport tenant.

## Schema

### Required

- `tenant_id` (String) Target tenant ID.

### Read-Only

- `allow_mcp_ai_clients` (Boolean) Whether MCP AI clients are permitted.
- `allowed_cidrs` (List of String) Allowed CIDR ranges.
- `enterprise_id` (String) Parent Enterprise ID if linked.
- `id` (String) Policy ID (tenant_id).
- `locked_fields` (List of String) Fields locked by parent Enterprise.
- `max_ai_monthly_spend_cap` (Number) Monthly AI spend cap.
- `mfa_grace_period_days` (Number) MFA grace period in days.
- `mfa_strength` (String) Required MFA strength.
- `pat_max_ttl_days` (Number) Maximum PAT TTL in days.
- `require_mfa` (Boolean) Whether MFA is required.
- `session_absolute_lifetime_hours` (Number) Session absolute lifetime in hours.
- `session_idle_timeout_minutes` (Number) Session idle timeout in minutes.

---
page_title: "hostport_service_principal Resource - hostport"
subcategory: ""
description: |-
  A machine Service Principal for CI/CD, Terraform, and automation (supports keyless RFC 8693 OIDC WIF).
---

# hostport_service_principal (Resource)

A machine Service Principal for CI/CD, Terraform, and automation (supports keyless RFC 8693 OIDC WIF).

## Schema

### Required

- `display_name` (String) Human-readable name.
- `tenant_id` (String) Owning tenant ID.

### Optional

- `allow_iam_management` (Boolean) Opt-in gate allowing this service principal to call /v1/iam/* (requires human Owner step-up to enable).
- `credential_kind` (String) Credential kind: attested, client_secret, or federated_oidc.
- `enabled` (Boolean) Whether the service principal may authenticate.

### Read-Only

- `canonical_id` (String) Canonical IAM URI (iam://sp/&lt;id&gt;).
- `created_at` (String) Creation timestamp.
- `id` (String) Service principal client ID.
- `subject` (String) JWT subject (spn_&lt;id&gt;).

## Import

```terraform
import {
  to = hostport_service_principal.example
  id = "<id>"
}
```

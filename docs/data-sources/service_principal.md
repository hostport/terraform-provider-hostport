---
page_title: "hostport_service_principal Data Source - hostport"
subcategory: ""
description: |-
  Reads an existing Hostport Service Principal by ID.
---

# hostport_service_principal (Data Source)

Reads an existing Hostport Service Principal by ID.

## Schema

### Required

- `id` (String) Service principal ID.

### Read-Only

- `allow_iam_management` (Boolean) Whether /v1/iam/* management is enabled.
- `canonical_id` (String) Canonical IAM URI.
- `created_at` (String) Creation timestamp.
- `credential_kind` (String) Credential kind.
- `display_name` (String) Display name.
- `enabled` (Boolean) Whether enabled.
- `subject` (String) JWT subject (spn_&lt;id&gt;).
- `tenant_id` (String) Owning tenant ID.

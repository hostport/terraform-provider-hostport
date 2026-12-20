---
page_title: "hostport_sso_connection Data Source - hostport"
subcategory: ""
description: |-
  Reads an existing tenant SSO/SCIM federation connection.
---

# hostport_sso_connection (Data Source)

Reads an existing tenant SSO/SCIM federation connection.

## Schema

### Required

- `id` (String) SSO connection ID.
- `tenant_id` (String) Owning tenant ID.

### Read-Only

- `allowed_domains` (List of String) Allowed email domains.
- `canonical_id` (String) Canonical IAM URI.
- `display_name` (String) Display name.
- `enabled` (Boolean) Whether enabled.
- `protocol` (String) Protocol (oidc, saml, scim).
- `protocol_config` (Map of String, Sensitive) Protocol configuration.
- `verified_domains` (List of String) Verified email domains.

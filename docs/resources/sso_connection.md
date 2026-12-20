---
page_title: "hostport_sso_connection Resource - hostport"
subcategory: ""
description: |-
  An Enterprise SAML 2.0, OIDC, or SCIM 2.0 federation connection on a tenant.
---

# hostport_sso_connection (Resource)

An Enterprise SAML 2.0, OIDC, or SCIM 2.0 federation connection on a tenant.

## Schema

### Required

- `display_name` (String) Display name shown on login discovery.
- `protocol` (String) Federation protocol: oidc, saml, or scim.
- `tenant_id` (String) Owning tenant ID.

### Optional

- `allowed_domains` (List of String) Email domains permitted to authenticate via this connection.
- `enabled` (Boolean) Whether this connection is enabled.
- `protocol_config` (Map of String, Sensitive) Protocol-specific configuration key/value pairs (issuer, client_id, client_secret, metadata URL, etc.).

### Read-Only

- `canonical_id` (String) Canonical IAM URI (iam://idp/&lt;id&gt;).
- `id` (String) SSO connection ID.
- `verified_domains` (List of String) Subset of allowed_domains with verified DNS TXT ownership proof.

## Import

```terraform
import {
  to = hostport_sso_connection.example
  id = "<tenant_id>/<connection_id>"
}
```

---
page_title: "hostport_service_principal_federated_credential Data Source - hostport"
subcategory: ""
description: |-
  Reads an existing OIDC federated credential rule on a Hostport Service Principal.
---

# hostport_service_principal_federated_credential (Data Source)

Reads an existing OIDC federated credential rule on a Hostport Service Principal.

## Schema

### Required

- `id` (String) Federated credential ID.
- `service_principal_id` (String) Parent service principal ID.

### Read-Only

- `audience` (String) Expected JWT audience.
- `claims` (Map of String) Required OIDC claim matchers.
- `created_at` (String) Creation timestamp.
- `enabled` (Boolean) Whether enabled.
- `issuer` (String) OIDC issuer URL.
- `name` (String) Rule name.
- `provider_type` (String) OIDC provider preset.

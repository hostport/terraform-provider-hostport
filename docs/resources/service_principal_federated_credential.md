---
page_title: "hostport_service_principal_federated_credential Resource - hostport"
subcategory: ""
description: |-
  An external OIDC Workload Identity Federation trust rule on a Service Principal (RFC 8693).
---

# hostport_service_principal_federated_credential (Resource)

An external OIDC Workload Identity Federation trust rule on a Service Principal (RFC 8693).

## Schema

### Required

- `audience` (String) Expected OIDC JWT audience.
- `claims` (Map of String) Required identity-anchoring OIDC claim matchers (e.g. repository, job_workflow_ref, sub).
- `name` (String) Rule name.
- `provider_type` (String) OIDC provider preset: github_actions, gitlab_ci, terraform_cloud, or generic_oidc.
- `service_principal_id` (String) Target service principal ID.

### Optional

- `enabled` (Boolean) Whether this rule is active.
- `issuer` (String) HTTPS OIDC issuer URL (optional for presets).

### Read-Only

- `created_at` (String) Creation timestamp.
- `id` (String) Federated credential ID.

## Import

```terraform
import {
  to = hostport_service_principal_federated_credential.example
  id = "<service_principal_id>/<credential_id>"
}
```

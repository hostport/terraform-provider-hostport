---
page_title: "hostport_iam_role_binding Resource - hostport"
subcategory: ""
description: |-
  Binds a role to a principal (user, service principal, or group) with Allow or Deny effect and optional JIT expiry.
---

# hostport_iam_role_binding (Resource)

Binds a role to a principal (user, service principal, or group) with Allow or Deny effect and optional JIT expiry.

## Schema

### Required

- `role` (String) Built-in or custom role name.
- `scope_id` (String) Target scope node ID.
- `scope_kind` (String) Scope kind: tenant, project, environment, resource, or enterprise.
- `subject` (String) Principal subject (e.g. user_&lt;guid&gt;, spn_&lt;guid&gt;, or group:&lt;guid&gt;).
- `tenant_id` (String) Owning tenant ID.

### Optional

- `condition_id` (String) Optional ABAC condition ID.
- `effect` (String) Binding effect: allow or deny (default: allow).
- `expires_at` (String) Optional UTC RFC3339 expiration timestamp for JIT bindings.
- `subject_kind` (String) Principal kind: human_user, service_principal, or managed_identity.

### Read-Only

- `id` (String) Role binding ID.
- `source` (String) Binding provenance (manual or directory).

## Import

```terraform
import {
  to = hostport_iam_role_binding.example
  id = "<id>"
}
```

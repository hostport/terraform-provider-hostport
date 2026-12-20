---
page_title: "hostport_iam_role_binding Data Source - hostport"
subcategory: ""
description: |-
  Reads an existing Hostport IAM role binding by ID.
---

# hostport_iam_role_binding (Data Source)

Reads an existing Hostport IAM role binding by ID.

## Schema

### Required

- `id` (String) Role binding ID.

### Read-Only

- `condition_id` (String) Optional ABAC condition ID.
- `effect` (String) Binding effect (allow or deny).
- `expires_at` (String) Optional UTC expiration timestamp.
- `role` (String) Bound role name.
- `scope_id` (String) Target scope node ID.
- `scope_kind` (String) Scope kind.
- `source` (String) Binding provenance.
- `subject` (String) Principal subject.
- `subject_kind` (String) Principal kind.
- `tenant_id` (String) Owning tenant ID.

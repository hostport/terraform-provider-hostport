---
page_title: "hostport_iam_role Resource - hostport"
subcategory: ""
description: |-
  A custom Hostport IAM role within the active tenant.
---

# hostport_iam_role (Resource)

A custom Hostport IAM role within the active tenant.

## Schema

### Required

- `name` (String) Custom role name.
- `permissions` (List of String) PDP permission verbs granted by this role.

### Optional

- `description` (String) Role description.

### Read-Only

- `built_in` (Boolean) Whether the role is a platform built-in role.
- `id` (String) The role's unique name.

## Import

```terraform
import {
  to = hostport_iam_role.example
  id = "<id>"
}
```

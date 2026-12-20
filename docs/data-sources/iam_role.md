---
page_title: "hostport_iam_role Data Source - hostport"
subcategory: ""
description: |-
  Reads an existing built-in or custom Hostport IAM role by name.
---

# hostport_iam_role (Data Source)

Reads an existing built-in or custom Hostport IAM role by name.

## Schema

### Required

- `name` (String) Role name to look up.

### Read-Only

- `built_in` (Boolean) Whether this role is platform built-in.
- `description` (String) Role description.
- `id` (String) Role name.
- `permissions` (List of String) Permission verbs granted by this role.

---
page_title: "hostport_project Resource - hostport"
subcategory: ""
description: |-
  A Hostport project. Deleting it is refused while it holds resources.
---

# hostport_project (Resource)

A Hostport project. Deleting it is refused while it holds resources.

## Schema

### Required

- `name` (String) The project's name.

### Optional

- `default_region_code` (String) The region a resource created in the project is placed in when it names none, such as se-sto.
- `description` (String) The project's description.

### Read-Only

- `id` (String) The project's id.

## Import

```terraform
import {
  to = hostport_project.example
  id = "<id>"
}
```

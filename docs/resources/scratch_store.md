---
page_title: "hostport_scratch_store Resource - hostport"
subcategory: ""
description: |-
  A Hostport Scratch, managed through the desired-state API.
---

# hostport_scratch_store (Resource)

A Hostport Scratch, managed through the desired-state API.

## Schema

### Required

- `project_id` (String) The project the resource is in.

### Optional

- `name` (String) A project holds one Scratch, and it is named scratch.
- `plan` (String) The plan it is on, by name. Defaults to the Scratch default plan.
- `region` (String) The region the store is in, set when it is created. Defaults to the blueprint's region.

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

## Import

```terraform
import {
  to = hostport_scratch_store.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

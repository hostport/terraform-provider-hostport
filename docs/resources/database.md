---
page_title: "hostport_database Resource - hostport"
subcategory: ""
description: |-
  A Hostport Database, managed through the desired-state API.
---

# hostport_database (Resource)

A Hostport Database, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `custom_roles` (Attributes List) PostgreSQL roles besides the database's own user: NOLOGIN, with that user as their member, for policies written TO them. An apply adds each one the database does not have and sets bypassRls where it differs; it removes none. Entries are matched by name. An entry left out is no longer managed here and stays as it is. (see [below for nested schema](#nestedatt--custom_roles))
- `data_portal` (String) What the portal's data browser may do: disabled, read or readwrite.
- `deletion_protection` (Boolean) Whether the database is protected from deletion: turned off before it can be deleted. On for a new database the file does not set it for. Changing it takes the right to delete the database.
- `engine` (String) postgres or mongo, set when it is created.
- `extensions` (List of String) PostgreSQL extensions to turn on, by name, such as vector. An apply turns on each one the database does not have and turns none off: turning one off drops what depends on it, so that is done from the database's Extensions view, the CLI or the API. vector, pg_cron and pg_stat_statements come with Hostport's PostgreSQL build; on a database still to move to it, they wait for the move in its maintenance window.
- `maintenance_window` (Attributes) The weekly hour, in UTC, patches are applied in; a patch restarts the database. Left out, a new database gets one the platform picks. (see [below for nested schema](#nestedatt--maintenance_window))
- `plan` (String) The plan it runs on, by name, such as Starter. Defaults to the Database default plan.
- `public` (Boolean) Whether the database accepts connections from the internet as well as from its project.
- `region` (String) The region the database runs in, set when it is created. Defaults to the blueprint's region.
- `size` (Attributes) CPU, memory and disk, within the plan's range on a flexible plan, or the plan's own on a fixed one. Disk only grows. (see [below for nested schema](#nestedatt--size))
- `version` (String) The engine's version, such as 18 for postgres or 8.0 for mongo. Left out, a new database gets the engine's default. A newer postgres major upgrades a live database in place, after a snapshot, with downtime; a version is never downgraded.

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--custom_roles"></a>
### Nested Schema for `custom_roles`

Optional:

- `bypass_rls` (Boolean) Whether the role bypasses row-level security: it then reads and writes every row of every table, whatever the policies say. Left out, a new role does not.
- `name` (String) The role's name: 1 to 63 lowercase letters, digits and _, starting with a letter. Required in each entry.

<a id="nestedatt--maintenance_window"></a>
### Nested Schema for `maintenance_window`

Optional:

- `day` (String) The day of the week, such as sunday.
- `hour_utc` (Number) The hour it starts, 0 to 23.

<a id="nestedatt--size"></a>
### Nested Schema for `size`

Optional:

- `cpu_cores` (Number) CPU cores, such as 0.5.
- `memory_mb` (Number) Memory in MB.
- `storage_gb` (Number) Disk in GB.

## Import

```terraform
import {
  to = hostport_database.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

---
page_title: "hostport_worker Resource - hostport"
subcategory: ""
description: |-
  A Hostport Worker, managed through the desired-state API.
---

# hostport_worker (Resource)

A Hostport Worker, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `args` (List of String) Run in place of the image's command; left out, the image's own run. With command, at most 128 items and 8 KiB.
- `await_push` (Boolean) Created with no image, waiting for one pushed with hostport workers push. Set when it is created, and never with image.
- `command` (List of String) Runs in place of the image's entrypoint; left out, the image's own runs. With args, at most 128 items and 8 KiB.
- `deployed_after_seconds` (Number) Seconds each new instance runs without exiting before a deploy counts it. Defaults to 30.
- `deploys` (String) overlap starts each new instance before an old one stops; one-at-a-time stops the old instance first and runs exactly 1. Defaults to overlap.
- `env` (Map of String) Plain variables by name. A variable left out is no longer managed here and stays as it is.
- `image` (String) The OCI image it runs, such as ghcr.io/acme/consumer:1.4 or ghcr.io/acme/consumer@sha256:&lt;digest&gt;. A new image deploys the worker.
- `instances` (Number) How many instances run: 1 when deploys is one-at-a-time.
- `region` (String) The region the worker runs in, set when it is created. Defaults to the blueprint's region.
- `secret_env_wo` (Map of String, Sensitive, Write-only) Secret variables by name. Write-only: never kept in state or plan. Needs Terraform or OpenTofu 1.11 or later. Raise secret_env_wo_version to send a changed value.
- `secret_env_wo_version` (Number) Raise it to send every value in secret_env_wo again.
- `shutdown_grace_seconds` (Number) Seconds an instance has to exit after SIGTERM before it is killed. Defaults to 30.
- `size` (Attributes) CPU and memory of each instance, within the plan's range on a flexible plan, or the plan's own on a fixed one. (see [below for nested schema](#nestedatt--size))
- `telemetry` (Attributes) What its project's Observability Center keeps of its logs, traces and metrics. (see [below for nested schema](#nestedatt--telemetry))

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--size"></a>
### Nested Schema for `size`

Optional:

- `cpu_cores` (Number) CPU cores, such as 0.5.
- `memory_mb` (Number) Memory in MB.

<a id="nestedatt--telemetry"></a>
### Nested Schema for `telemetry`

Optional:

- `logs` (Attributes) Its logs. (see [below for nested schema](#nestedatt--telemetry--logs))
- `metrics` (Attributes) Its metrics. (see [below for nested schema](#nestedatt--telemetry--metrics))
- `traces` (Attributes) Its traces. (see [below for nested schema](#nestedatt--telemetry--traces))

<a id="nestedatt--telemetry--logs"></a>
### Nested Schema for `telemetry.logs`

Optional:

- `enabled` (Boolean) Whether the signal is kept in the project's Observability Center. The project's first one creates the center.
- `retention_days` (Number) How many days it is kept, from 1 up to the longest the organization's Observability plan keeps it. A change keeps new data that long; what was kept expires on its own date.

<a id="nestedatt--telemetry--metrics"></a>
### Nested Schema for `telemetry.metrics`

Optional:

- `enabled` (Boolean) Whether the signal is kept in the project's Observability Center. The project's first one creates the center.
- `retention_days` (Number) How many days it is kept, from 1 up to the longest the organization's Observability plan keeps it. A change keeps new data that long; what was kept expires on its own date.

<a id="nestedatt--telemetry--traces"></a>
### Nested Schema for `telemetry.traces`

Optional:

- `enabled` (Boolean) Whether the signal is kept in the project's Observability Center. The project's first one creates the center.
- `retention_days` (Number) How many days it is kept, from 1 up to the longest the organization's Observability plan keeps it. A change keeps new data that long; what was kept expires on its own date.

## Import

```terraform
import {
  to = hostport_worker.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

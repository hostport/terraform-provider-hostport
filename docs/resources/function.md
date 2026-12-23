---
page_title: "hostport_function Resource - hostport"
subcategory: ""
description: |-
  A Hostport Function, managed through the desired-state API.
---

# hostport_function (Resource)

A Hostport Function, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `budget` (Attributes) Its monthly caps, at which it is suspended until the next month or a resume. A cap left out keeps what the function has. (see [below for nested schema](#nestedatt--budget))
- `crons` (Attributes List) Its cron triggers, listed by schedule, then time zone. A cron the list leaves out is removed. Written whole: the list stated replaces the one the resource has. (see [below for nested schema](#nestedatt--crons))
- `env` (Map of String) Plain variables by name. A variable left out is no longer managed here and stays as it is.
- `http` (Attributes) Its HTTP trigger, which answers on the function's URL. (see [below for nested schema](#nestedatt--http))
- `invoke_access` (String) Who may call it over the internet: public, without a key; key, with the function key or a named key; private, only the apps attached to it.
- `memory_mb` (Number) Memory each invocation gets, in MB, within the plan's most. Invocations already running keep theirs.
- `plan` (String) The plan it runs on, by name, such as Free or Pro. Defaults to the Function default plan.
- `queue` (String) The job queue whose jobs it runs, as ${queues.&lt;name&gt;.id}. Set when it is created.
- `region` (String) The region the function runs in, set when it is created. Defaults to the blueprint's region.
- `runtime` (String) The runtime its code runs on, such as nodejs22. Set when it is created. Defaults to nodejs22.
- `secret_env_wo` (Map of String, Sensitive, Write-only) Secret variables by name. Write-only: never kept in state or plan. Needs Terraform or OpenTofu 1.11 or later. Raise secret_env_wo_version to send a changed value.
- `secret_env_wo_version` (Number) Raise it to send every value in secret_env_wo again.
- `source` (Attributes) The Git repository its code is built from, set when it is created. (see [below for nested schema](#nestedatt--source))
- `telemetry` (Attributes) What its project's Observability Center keeps of its logs and traces. (see [below for nested schema](#nestedatt--telemetry))
- `timeout_seconds` (Number) How long an invocation may run, in seconds.
- `warm_children` (Number) Instances kept warm between invocations, at most what the plan allows. Each is billed while it is warm.

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--budget"></a>
### Nested Schema for `budget`

Optional:

- `monthly_gb_seconds` (Number) GB-seconds of compute a month, at least 1.
- `monthly_invocations` (Number) Invocations a month, at least 1.
- `monthly_warm_gb_hours` (Number) GB-hours of warm instances a month, 0 or more.

<a id="nestedatt--crons"></a>
### Nested Schema for `crons`

Optional:

- `enabled` (Boolean) Whether it fires. Required in each entry.
- `schedule` (String) Its cron expression, such as 0 3 * * *. Required in each entry.
- `time_zone` (String) The IANA time zone the expression is read in, such as Europe/Stockholm, or UTC. Required in each entry.

<a id="nestedatt--http"></a>
### Nested Schema for `http`

Optional:

- `enabled` (Boolean) Whether the trigger runs the function for each request. Defaults to true.
- `streaming` (Boolean) Streams the response as the function writes it, on Node.js runtimes. A change makes the trigger again on the same URL. Defaults to false.
- `webhook` (Attributes) Verifies each request's webhook signature, and refuses one that does not verify. Left out, the trigger keeps the check it has. A change makes the trigger again on the same URL. (see [below for nested schema](#nestedatt--http--webhook))

<a id="nestedatt--source"></a>
### Nested Schema for `source`

Optional:

- `branch` (String) The branch it is built from. Defaults to main.
- `repository` (String) The repository's URL.

<a id="nestedatt--telemetry"></a>
### Nested Schema for `telemetry`

Optional:

- `logs` (Attributes) Its logs. (see [below for nested schema](#nestedatt--telemetry--logs))
- `traces` (Attributes) Its traces. (see [below for nested schema](#nestedatt--telemetry--traces))

<a id="nestedatt--http--webhook"></a>
### Nested Schema for `http.webhook`

Optional:

- `provider` (String) The provider whose signature it verifies.
- `signing_secret` (String) The provider's signing secret as a reference into the organization's secrets, such as $secret:stripe-endpoint, never the secret itself.

<a id="nestedatt--telemetry--logs"></a>
### Nested Schema for `telemetry.logs`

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
  to = hostport_function.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

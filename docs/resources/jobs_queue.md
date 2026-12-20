---
page_title: "hostport_jobs_queue Resource - hostport"
subcategory: ""
description: |-
  A Hostport Job Queue, managed through the desired-state API.
---

# hostport_jobs_queue (Resource)

A Hostport Job Queue, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `backoff_base_seconds` (Number) The first retry's delay in seconds, doubled on each retry after it, up to 3600.
- `backoff_max_seconds` (Number) The longest retry delay in seconds, at least backoffBaseSeconds and up to 86400.
- `consumer` (Attributes) The function that runs its jobs. Left out, the queue keeps the consumer it has. (see [below for nested schema](#nestedatt--consumer))
- `default_visibility_timeout_seconds` (Number) How long a received job stays hidden from other consumers, in seconds, unless the receive asks for another.
- `dlq_retention_seconds` (Number) How long a dead-lettered job is kept, in seconds, within the plan's most.
- `max_attempts` (Number) Deliveries of a job before it moves to the dead-letter queue, within the plan's most.
- `max_dead_messages` (Number) Dead-lettered jobs it holds at most; the oldest past it are dropped.
- `max_dispatch_per_second` (Number) Jobs dispatched a second at most; 0 is the plan's limit.
- `max_inflight` (Number) Jobs in flight at once at most; 0 is the plan's limit.
- `max_inflight_per_key` (Number) Jobs in flight at once for one concurrency key at most; 0 is no per-key limit.
- `max_messages` (Number) Jobs the queue holds at most; a send past it is refused.
- `max_visibility_timeout_seconds` (Number) The longest visibility timeout a receive or an extension may ask for, in seconds, at least defaultVisibilityTimeoutSeconds.
- `plan` (String) The plan it runs on, by name, such as Starter. Defaults to the Job Queue default plan.
- `region` (String) The region the queue runs in, set when it is created. Defaults to the blueprint's region.
- `retention_seconds` (Number) How long a job waiting in the queue is kept, in seconds, within the plan's most.
- `schedules` (Attributes List) The cron schedules that send it jobs, listed by name. A schedule the list leaves out is removed. Written whole: the list stated replaces the one the resource has. (see [below for nested schema](#nestedatt--schedules))

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--consumer"></a>
### Nested Schema for `consumer`

Optional:

- `enabled` (Boolean) Whether jobs are dispatched to the function. Defaults to true.
- `function` (String) The function's name in this project. A function that names this queue as its queue is bound to it when it is created.
- `max_concurrency` (Number) Invocations of the function the queue runs at once.

<a id="nestedatt--schedules"></a>
### Nested Schema for `schedules`

Optional:

- `concurrency_key` (String) The concurrency key its jobs are sent with, which maxInflightPerKey limits.
- `enabled` (Boolean) Whether it sends jobs. Required in each entry.
- `fifo_key` (String) The FIFO key its jobs are sent with, which delivers them in order with the queue's other jobs of that key.
- `name` (String) Its name, unique among the project's schedules. Required in each entry.
- `payload` (String) The JSON body of each job it sends, at most 64 KiB. Left out, its jobs have none. JSON text, such as jsonencode({...}).
- `schedule` (String) Its cron expression, such as 0 3 * * *. Required in each entry.
- `time_zone` (String) The IANA time zone the expression is read in, such as Europe/Stockholm, or UTC. Required in each entry.

## Import

```terraform
import {
  to = hostport_jobs_queue.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

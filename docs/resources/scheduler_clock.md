---
page_title: "hostport_scheduler_clock Resource - hostport"
subcategory: ""
description: |-
  A Hostport Scheduler, managed through the desired-state API.
---

# hostport_scheduler_clock (Resource)

A Hostport Scheduler, managed through the desired-state API.

## Schema

### Required

- `project_id` (String) The project the resource is in.

### Optional

- `name` (String) A project holds one Scheduler, and it is named scheduler.
- `plan` (String) The organization's Scheduler plan, by name: every project's scheduler is on it, so a file states the plan the organization is on, and a blueprint never changes it. Change it under Schedules.
- `region` (String) The region the scheduler runs in, set when it is created. Defaults to the blueprint's region.
- `schedules` (Attributes List) Its schedules, each by a name unique in the scheduler. One the list leaves out keeps what it is, and a setting a schedule leaves out keeps what the schedule has. Entries are matched by name. An entry left out is no longer managed here and stays as it is. (see [below for nested schema](#nestedatt--schedules))
- `webhooks` (Attributes List) Its URL targets: the HTTPS URLs outside Hostport a schedule may call, each by a name unique in the scheduler. One the list leaves out keeps what it is. Each has a signing secret of its own, which no blueprint holds, and its auth header is set with hostport schedules webhooks set-header. Entries are matched by name. An entry left out is no longer managed here and stays as it is. (see [below for nested schema](#nestedatt--webhooks))

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--schedules"></a>
### Nested Schema for `schedules`

Optional:

- `body` (String) The JSON a run sends, as compact JSON text as the scheduler keeps it, such as {"job":"nightly"}.
- `catch_up_seconds` (Number) A run later than this many seconds is recorded missed instead of delivered, 60 to 86400.
- `cron` (String) When it runs, as a cron expression such as 0 3 * * * (every day at 03:00).
- `event_key` (String) For an Events instance target: the event's key.
- `event_subject` (String) For an Events instance target: the event's subject.
- `event_type` (String) For an Events instance target: the type of the event a run publishes.
- `method` (String) The HTTP method a run is sent with: POST, PUT, PATCH, GET or DELETE. Defaults to POST.
- `name` (String) The schedule's name, unique in the scheduler. Required in each entry.
- `notify_after` (Number) How many runs in a row fail before the scheduler notifies, 1 to 100. Defaults to 1.
- `overlap` (String) What a run due while the last one still runs does: skip, allow or wait. Defaults to skip.
- `path` (String) The path a run is sent to on a service, starting with /.
- `retries` (Number) How many times a failed run is tried again, 0 to 10. Defaults to 3.
- `target` (Attributes) What it calls, by name: exactly one of app, container, function, queue or bus, a service of the project attached to the scheduler, or webhook, one of its URL targets. (see [below for nested schema](#nestedatt--schedules--target))
- `time_zone` (String) The IANA time zone the expression is read in, such as Europe/Stockholm. Defaults to UTC.
- `timeout_seconds` (Number) How long a run may take, in seconds, 15 to 900. Defaults to 180.
- `window_seconds` (Number) The spread a run is delivered within, in seconds, 60 to 86400.

<a id="nestedatt--webhooks"></a>
### Nested Schema for `webhooks`

Optional:

- `name` (String) The URL target's name, unique in the scheduler: 1-63 lowercase letters, digits or hyphens, starting with a letter. Required in each entry.
- `url` (String) The HTTPS URL runs are sent to, path and query included, written as the scheduler keeps it: a lowercase host, no default port, and a path (https://partner.example/ rather than https://partner.example). A changed URL is a new URL target, with a new signing secret and no auth header. Required in each entry.

<a id="nestedatt--schedules--target"></a>
### Nested Schema for `schedules.target`

Optional:

- `app` (String) A web app of the project.
- `bus` (String) An Events instance of the project.
- `container` (String) A container of the project.
- `function` (String) A function of the project.
- `queue` (String) A job queue of the project.
- `webhook` (String) One of the scheduler's URL targets.

## Import

```terraform
import {
  to = hostport_scheduler_clock.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

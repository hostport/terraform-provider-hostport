---
page_title: "hostport_telemetry_center Resource - hostport"
subcategory: ""
description: |-
  A Hostport Observability Center, managed through the desired-state API.
---

# hostport_telemetry_center (Resource)

A Hostport Observability Center, managed through the desired-state API.

## Schema

### Required

- `project_id` (String) The project the resource is in.

### Optional

- `alerts` (Attributes List) Its alert rules, each by a name unique in the Observability Center and aimed at one resource of the project. One the list leaves out keeps what it is, and a setting a rule leaves out keeps what the rule has. A rule's signal has to be one its resource sends, as its telemetry settings state. Entries are matched by name. An entry left out is no longer managed here and stays as it is. (see [below for nested schema](#nestedatt--alerts))
- `name` (String) A project holds one Observability Center, and it is named observability-center.
- `region` (String) The region the Observability Center is in, set when it is created. Defaults to the blueprint's region.

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--alerts"></a>
### Nested Schema for `alerts`

Optional:

- `aggregation` (String) How each period's figure is made: average, p95, p99, sum, count or rate, as the signal allows.
- `comparator` (String) How the figure is compared with the threshold: gt, gte, lt or lte.
- `datapoints` (Number) How many of the periods looked at have to breach for it to fire: the M of M out of N.
- `enabled` (Boolean) Whether it is judged. Defaults to true.
- `evaluation_periods` (Number) How many periods it looks back over: the N of M out of N, at most 30.
- `match_level` (String) For log.count: the lowest level a line has to have to be counted: trace, debug, info, warn, error or fatal.
- `match_text` (String) For log.count: text a line has to hold to be counted.
- `missing_data` (String) What a period with no data counts as: ok, breaching, keep (the rule stays as it is) or no_data.
- `name` (String) The rule's name, unique in the Observability Center. Required in each entry.
- `period_minutes` (Number) How long each period is, in minutes: 1, 5 or 15.
- `resource` (Attributes) The resource it watches, by name: exactly one of app, container, function, database, worker, queue, bus, identityPool, scheduler or scratch. A rule keeps the resource it was made for: to watch another, give it another name. (see [below for nested schema](#nestedatt--alerts--resource))
- `severity` (String) How serious it is when it fires: critical, warning or info.
- `signal` (String) What it watches: one of the measured metrics, such as requests.error_rate, latency.p95 or cpu; log.count; or metric: and one of your own metric names.
- `threshold` (Number) The figure it is compared with, in the signal's unit.

<a id="nestedatt--alerts--resource"></a>
### Nested Schema for `alerts.resource`

Optional:

- `app` (String) A web app of the project.
- `bus` (String) An Events instance of the project.
- `container` (String) A container of the project.
- `database` (String) A database of the project.
- `function` (String) A function of the project.
- `identity_pool` (String) An identity pool of the project.
- `queue` (String) A job queue of the project.
- `scheduler` (String) The project's scheduler, named scheduler.
- `scratch` (String) The project's scratch store, named scratch.
- `worker` (String) A worker of the project.

## Import

```terraform
import {
  to = hostport_telemetry_center.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

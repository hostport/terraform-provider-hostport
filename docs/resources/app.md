---
page_title: "hostport_app Resource - hostport"
subcategory: ""
description: |-
  A Hostport Web App, managed through the desired-state API.
---

# hostport_app (Resource)

A Hostport Web App, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `analytics` (Attributes) Its visitor analytics. (see [below for nested schema](#nestedatt--analytics))
- `build` (Attributes) How the app is built and started. (see [below for nested schema](#nestedatt--build))
- `deletion_protection` (Boolean) Whether the app is protected from deletion: turned off before it can be deleted. Changing it takes the right to delete the app.
- `domains` (List of String) The custom domains it answers on, such as www.example.com, lowercase, at most 10. Each is verified in the project it is added to.
- `env` (Map of String) Plain variables by name. A variable left out is no longer managed here and stays as it is.
- `health_path` (String) The path a health check requests.
- `idle_timeout_seconds` (Number) On demand: seconds it serves nothing before its instances stop, from 300 to 3600. Defaults to 900.
- `instances` (Number) How many instances run; On demand, the most it starts.
- `max_instances` (Number) Autoscaling on CPU load from instances up to this many, within the plan's most; 0 runs a fixed number of instances.
- `plan` (String) The plan it runs on, by name, such as Starter. Defaults to the Web App default plan. Changing it rebuilds the app on the new plan.
- `port` (Number) The port the app listens on.
- `public` (Boolean) Whether the app answers on its public hostname.
- `region` (String) The region the app runs in, set when it is created. Defaults to the blueprint's region.
- `requests_per_instance` (Number) On demand: the requests in flight one instance takes before another is started, from 1 to 250. Defaults to 50.
- `secret_env_wo` (Map of String, Sensitive, Write-only) Secret variables by name. Write-only: never kept in state or plan. Needs Terraform or OpenTofu 1.11 or later. Raise secret_env_wo_version to send a changed value.
- `secret_env_wo_version` (Number) Raise it to send every value in secret_env_wo again.
- `size` (Attributes) CPU and memory of each instance, within the plan's range on a flexible plan, or the plan's own on a fixed one. (see [below for nested schema](#nestedatt--size))
- `source` (Attributes) The Git repository the app is built from, set when it is created. (see [below for nested schema](#nestedatt--source))
- `telemetry` (Attributes) What its project's Observability Center keeps of its logs, traces and metrics. (see [below for nested schema](#nestedatt--telemetry))
- `waf` (Attributes) The web application firewall in front of its public hostname and domains. (see [below for nested schema](#nestedatt--waf))

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--analytics"></a>
### Nested Schema for `analytics`

Optional:

- `bot_exceptions` (List of String) Traffic counted although it looks automated: known_bot, unknown, or both.
- `browser_routing` (String) How a browser-mode page changes its address: history, hash or manual.
- `enabled` (Boolean) Whether visitor analytics are collected.
- `hash_prefix` (String) What starts a route in the address after #, with hash routing: #/ or #!/; none otherwise.
- `mode` (String) server, counted from the requests it serves, or browser, counted by the script on its pages.
- `page_rules` (Attributes List) Pages counted as one, such as every /blog/:slug as Blog posts, at most 100. Written whole: the list stated replaces the one the resource has. (see [below for nested schema](#nestedatt--analytics--page_rules))

<a id="nestedatt--build"></a>
### Nested Schema for `build`

Optional:

- `build_command` (String)
- `build_file_path` (String)
- `content_security_policy` (String) The Content-Security-Policy header a static site is served with.
- `entrypoint` (String)
- `language` (String) The runtime, such as node or python.
- `language_version` (String) The runtime's version.
- `output_directory` (String)
- `start_command` (String)
- `working_directory` (String)

<a id="nestedatt--size"></a>
### Nested Schema for `size`

Optional:

- `cpu_cores` (Number) CPU cores, such as 0.5.
- `memory_mb` (Number) Memory in MB.

<a id="nestedatt--source"></a>
### Nested Schema for `source`

Optional:

- `auto_deploy` (Boolean) Whether a push to the branch deploys it. On unless stated.
- `branch` (String) The branch it is built and deployed from.
- `repository` (String) The repository's URL.

<a id="nestedatt--telemetry"></a>
### Nested Schema for `telemetry`

Optional:

- `logs` (Attributes) Its logs. (see [below for nested schema](#nestedatt--telemetry--logs))
- `metrics` (Attributes) Its metrics. (see [below for nested schema](#nestedatt--telemetry--metrics))
- `traces` (Attributes) Its traces. (see [below for nested schema](#nestedatt--telemetry--traces))

<a id="nestedatt--waf"></a>
### Nested Schema for `waf`

Optional:

- `ip_allow_list` (List of String) The only addresses let through, as CIDR blocks such as 203.0.113.7/32, at most 20. Applies in every mode.
- `ip_deny_list` (List of String) Addresses refused, as CIDR blocks such as 203.0.113.0/24, at most 20. Applies in every mode.
- `mode` (String) off, template (one of the templates) or custom (the settings below).
- `owasp_crs` (Boolean) Whether a custom firewall inspects requests with the OWASP Core Rule Set.
- `rate_limit_burst_multiplier` (Number) How many times the rate a client may burst to, in a custom firewall.
- `rate_limit_enabled` (Boolean) Whether a custom firewall limits each client's request rate.
- `rate_limit_rps` (Number) Requests per second each client may make, in a custom firewall.
- `template` (String) The template a template firewall applies: basic, standard or strict.

<a id="nestedatt--analytics--page_rules"></a>
### Nested Schema for `analytics.page_rules`

Optional:

- `id` (String) The rule's own name, lowercase words joined by hyphens, such as blog-posts. Required in each entry.
- `label` (String) How reports name them, such as Blog posts. Required in each entry.
- `template` (String) The pages it counts as one, such as /blog/:slug. Required in each entry.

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
  to = hostport_app.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

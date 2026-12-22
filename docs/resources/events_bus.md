---
page_title: "hostport_events_bus Resource - hostport"
subcategory: ""
description: |-
  A Hostport Events instance, managed through the desired-state API.
---

# hostport_events_bus (Resource)

A Hostport Events instance, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `deletion_protection` (Boolean) Whether the instance is protected from deletion: turned off before it can be deleted. Changing it takes the right to delete the instance.
- `monthly_limits` (Attributes) A metered plan's monthly limits, which start at the plan's inclusions. Other plans take none. (see [below for nested schema](#nestedatt--monthly_limits))
- `plan` (String) The plan, by name. A paid plan is a size, and a resize restarts the instance; a move back to free is refused.
- `platform_events` (Boolean) Whether Hostport's own events about this project (hostport.*) are published to this instance.
- `public` (Boolean) Whether keys are accepted from the internet, over HTTPS, MQTT and AMQP. Sources and attached services are reached either way.
- `region` (String) The region the Events instance runs in, set when it is created. Defaults to the blueprint's region.
- `retention_hours` (Number) Hours an event is kept after every destination has it, from the default grace up to what the plan allows.
- `sources` (Attributes List) Inbound webhook endpoints, each verified by its provider's signature. A source the file leaves out is kept; its URL is minted. Entries are matched by name. An entry left out is no longer managed here and stays as it is. (see [below for nested schema](#nestedatt--sources))
- `storage_gb` (Number) Storage in GB for the retention window, within the plan's range. Free takes none.
- `types` (Attributes List) Declared event types, each by its name. A type the file leaves out is kept. Entries are matched by name. An entry left out is no longer managed here and stays as it is. (see [below for nested schema](#nestedatt--types))
- `webhooks` (Attributes List) Outbound webhooks, each by a name unique in the instance. A webhook the file leaves out is kept; its signing secret is minted. Entries are matched by name. An entry left out is no longer managed here and stays as it is. (see [below for nested schema](#nestedatt--webhooks))

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--monthly_limits"></a>
### Nested Schema for `monthly_limits`

Optional:

- `deliveries` (Number) Delivery attempts in a calendar month (UTC).
- `published` (Number) Events that may be published in a calendar month (UTC).

<a id="nestedatt--sources"></a>
### Nested Schema for `sources`

Required:

- `name` (String) The source's name, which its URL and its event types start with: a lowercase letter, then up to 39 lowercase letters, digits or hyphens.

Optional:

- `provider` (String) Whose signature it verifies: stripe, github, slack, standard-webhooks or hmac-sha256.
- `signature_header` (String) The header an hmac-sha256 source reads its signature from. Other providers name their own.
- `signing_secret_wo` (String, Sensitive, Write-only) The provider's signing secret, given at apply. A Standard Webhooks secret is whsec_ followed by base64. Write-only: never kept in state or plan. Needs Terraform or OpenTofu 1.11 or later. Raise signing_secret_wo_version to send a changed value.
- `signing_secret_wo_version` (Number) Raise it to send signing_secret_wo's value again.

<a id="nestedatt--types"></a>
### Nested Schema for `types`

Optional:

- `description` (String) What the type means, up to 500 characters.
- `name` (String) The type a publisher sends, such as order.created. Never hostport.*, which is Hostport's own. Required in each entry.
- `sample` (String) An example of the event's data, as JSON text of at most 16 KiB.

<a id="nestedatt--webhooks"></a>
### Nested Schema for `webhooks`

Optional:

- `max_concurrency` (Number) Deliveries in flight at once, 1 to 100.
- `name` (String) The webhook's name, unique in the instance: a lowercase letter, then up to 39 lowercase letters, digits or hyphens. Required in each entry.
- `ordered` (Boolean) Whether events are delivered one at a time, in the order they were published.
- `receive` (List of String) The types it receives, at most 20: each an exact type or a prefix ending in '*'.
- `retry` (Attributes) How a failed delivery is retried before it becomes a dead letter. (see [below for nested schema](#nestedatt--webhooks--retry))
- `url` (String) The HTTPS URL events are delivered to, as the instance keeps it: a lowercase host and a path, https://partner.example/ rather than https://Partner.example. A host that resolves to a private, loopback or link-local address is refused.
- `where` (List of String) Conditions on an event's data, at most 5, each data.&lt;field&gt;=&lt;value&gt; or data.&lt;field&gt; in (&lt;value&gt;,…).

<a id="nestedatt--webhooks--retry"></a>
### Nested Schema for `webhooks.retry`

Optional:

- `max_attempts` (Number) Attempts per event, 1 to 30.
- `window_hours` (Number) Hours a delivery is retried for, capped at the instance's retention.

## Import

```terraform
import {
  to = hostport_events_bus.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

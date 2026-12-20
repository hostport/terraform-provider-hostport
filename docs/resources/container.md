---
page_title: "hostport_container Resource - hostport"
subcategory: ""
description: |-
  A Hostport Container, managed through the desired-state API.
---

# hostport_container (Resource)

A Hostport Container, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `await_push` (Boolean) Created with no image, waiting for one pushed with hostport containers push. Set when it is created, and never with image or registry.
- `deletion_protection` (Boolean) Whether the container is protected from deletion: turned off before it can be deleted. Changing it takes the right to delete the container.
- `domains` (List of String) The custom domains it answers on, such as api.example.com, lowercase, at most 10. Each is verified in the project it is added to.
- `env` (Map of String) Plain variables by name. A variable left out is no longer managed here and stays as it is.
- `health_path` (String) The path a health check requests, such as /healthz.
- `idle_timeout_seconds` (Number) On demand: seconds it serves nothing before its instances stop, from 300 to 3600. Defaults to 900.
- `image` (String) The OCI image it runs, such as ghcr.io/acme/api:1.8 or ghcr.io/acme/api@sha256:&lt;digest&gt;. A new image deploys the container.
- `instances` (Number) How many instances run; On demand, the most it starts.
- `port` (Number) The port the container listens on.
- `public` (Boolean) Whether the container answers on its public hostname and its custom domains.
- `region` (String) The region the container runs in, set when it is created. Defaults to the blueprint's region.
- `registry` (Attributes) The private registry its image is imported from, and the credentials it is read with. (see [below for nested schema](#nestedatt--registry))
- `requests_per_instance` (Number) On demand: the requests in flight one instance takes before another is started, from 1 to 250. Defaults to 50.
- `secret_env_wo` (Map of String, Sensitive, Write-only) Secret variables by name. Write-only: never kept in state or plan. Needs Terraform or OpenTofu 1.11 or later. Raise secret_env_wo_version to send a changed value.
- `secret_env_wo_version` (Number) Raise it to send every value in secret_env_wo again.
- `size` (Attributes) CPU and memory of each instance, within the plan's range on a flexible plan, or the plan's own on a fixed one. (see [below for nested schema](#nestedatt--size))

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--registry"></a>
### Nested Schema for `registry`

Optional:

- `credentials_wo` (String, Sensitive, Write-only) The registry's credentials, given at apply as &lt;username&gt;:&lt;password&gt;, the password being a password or an access token. The next import reads the image with them. Write-only: never kept in state or plan. Needs Terraform or OpenTofu 1.11 or later. Raise credentials_wo_version to send a changed value.
- `credentials_wo_version` (Number) Raise it to send credentials_wo's value again.
- `host` (String) The registry, such as ghcr.io, lowercase; Docker Hub is docker.io. The image is imported with the credentials only when its reference names this registry.

<a id="nestedatt--size"></a>
### Nested Schema for `size`

Optional:

- `cpu_cores` (Number) CPU cores, such as 0.5.
- `memory_mb` (Number) Memory in MB.

## Import

```terraform
import {
  to = hostport_container.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.

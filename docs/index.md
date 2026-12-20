---
page_title: "Provider: Hostport"
description: |-
  Hostport through its desired-state API. Needs Terraform or OpenTofu 1.11 or later.
---

# Hostport Provider

Hostport through its desired-state API. Needs Terraform or OpenTofu 1.11 or later.

## Example Usage

```terraform
terraform {
  required_version = ">= 1.11"
  required_providers {
    hostport = {
      source = "hostport/hostport"
    }
  }
}

# Service principal credentials: HOSTPORT_CLIENT_ID and HOSTPORT_CLIENT_SECRET.
provider "hostport" {
  owner_label = "platform-prod"
}
```

## Ownership and concurrent changes

A resource this provider creates or imports is owned by `terraform/<owner_label>`. A write to a resource with
another owner is refused, and so is a write to one changed since Terraform read it. Give each configuration that
manages the same project its own `owner_label`.

## Secrets

Every secret is a write-only attribute (`*_wo`), never kept in state or plan, which needs Terraform or
OpenTofu 1.11 or later. Its value is sent at create, when the resource holds none, when a
setting written with it changes, and when its `*_wo_version` attribute is raised.

## Keyed lists

`env` and lists of named entries are compared by name: an entry the configuration does not name is no longer
managed here and stays on the resource as it is.

## GitHub repositories

`hostport_app` and `hostport_function` build from `source.repository`. A public repository needs nothing more. A
private one must be granted to a GitHub account connected to the organization; the service principal then creates and
deploys from it with no personal GitHub link and no person attached to the resource.

Connecting an account is portal-only: a person with the `integrations.connection.manage` permission connects it
under Organization → Integrations, through GitHub's installation flow and a GitHub sign-in that proves they control the
account. Neither this provider nor the API can connect one, whatever the credentials. Which repositories an account
grants is set on GitHub, in the installation's repository access. `GET /v1/integrations/github/accounts` and
`GET /v1/integrations/github/accounts/{id}/repositories` list what is connected and granted.

## Schema

### Optional

- `api_url` (String) The API's URL. Must be https; http is accepted only for a loopback address. Defaults to HOSTPORT_API_URL, then https://api.hostport.net.
- `client_id` (String) The service principal's client id. Defaults to HOSTPORT_CLIENT_ID.
- `client_secret` (String, Sensitive) The service principal's client secret (for client_credentials auth). Defaults to HOSTPORT_CLIENT_SECRET; prefer the environment or keyless OIDC (use_oidc = true).
- `oidc_audience` (String) Audience requested from oidc_request_url when use_oidc is true. Defaults to HOSTPORT_OIDC_AUDIENCE or api_url.
- `oidc_request_token` (String, Sensitive) Bearer token for oidc_request_url. Defaults to HOSTPORT_OIDC_REQUEST_TOKEN or ACTIONS_ID_TOKEN_REQUEST_TOKEN.
- `oidc_request_url` (String) OIDC token request URL (such as GitHub Actions ACTIONS_ID_TOKEN_REQUEST_URL) when use_oidc is true. Defaults to HOSTPORT_OIDC_REQUEST_URL or ACTIONS_ID_TOKEN_REQUEST_URL.
- `oidc_token` (String, Sensitive) External OIDC JWT (subject_token) for RFC 8693 token exchange when use_oidc is true. Defaults to HOSTPORT_OIDC_TOKEN, TFC_WORKLOAD_IDENTITY_TOKEN, or CI_JOB_JWT_V2.
- `oidc_token_file` (String) Path to a file holding the external OIDC JWT when use_oidc is true. Defaults to HOSTPORT_OIDC_TOKEN_FILE or TFC_WORKLOAD_IDENTITY_TOKEN_FILE.
- `owner_label` (String) Resources this configuration creates or imports are owned by terraform/&lt;owner_label&gt;, and a write to one owned by anything else is refused. Defaults to HOSTPORT_OWNER_LABEL, then default. Give each configuration that manages the same project its own label.
- `use_oidc` (Boolean) Authenticate via keyless RFC 8693 OIDC Workload Identity Federation instead of a client secret. Defaults to HOSTPORT_USE_OIDC.

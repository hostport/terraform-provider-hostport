# Hostport provider for Terraform and OpenTofu

`hostport/hostport` manages Hostport resources through the desired-state API. It is distributed through the Terraform
Registry and the OpenTofu Registry.

Needs **Terraform 1.11 or OpenTofu 1.11 or later**: every secret is a write-only attribute, which older versions do not
carry. The provider refuses to configure under an older one.

## Resources

`hostport_project`, and one `hostport_<type>` per type the desired-state API carries, generated from its published
OpenAPI document (`schema/openapi.v1.json`) into `internal/provider/types_gen.go`:
`hostport_app`, `hostport_container`, `hostport_database`, `hostport_events_bus`, `hostport_function`,
`hostport_iam_pool`, `hostport_jobs_queue`, `hostport_scheduler_clock`, `hostport_scratch_store`,
`hostport_telemetry_center`, `hostport_worker`. Attributes are the canonical settings in snake_case, as
`hostport blueprint export --form terraform` writes them.

- A create-only setting, such as `region`, forces a replace when the configuration changes it.
- A setting the configuration leaves out keeps the value the resource has.
- A project holds one scheduler, one Scratch store and one Observability Center, each under its one name
  (`scheduler`, `scratch`, `observability-center`). `name` defaults to it; another is refused at validate.
- `env` holds plain variables and `secret_env_wo` secret ones. A keyed list (`env`, and lists of named entries such
  as an events bus's `webhooks` or an Observability Center's `alerts`) is compared by name: an entry the
  configuration does not name is left as it is.
- A secret is a write-only attribute (`*_wo`), never in state or plan. Its value is sent at create, when the resource
  holds none, when a setting written with it changes, and when its `*_wo_version` attribute is raised.
- A JSON value, such as a schedule's `payload`, is JSON text: `jsonencode({...})`.

## Configuration

```hcl
provider "hostport" {
  owner_label = "platform-prod"
}
```

| Setting | Environment | Default |
| --- | --- | --- |
| `api_url` | `HOSTPORT_API_URL` | `https://api.hostport.net` |
| `owner_label` | `HOSTPORT_OWNER_LABEL` | `default` |
| `client_id` | `HOSTPORT_CLIENT_ID` | none |
| `client_secret` | `HOSTPORT_CLIENT_SECRET` | none |

The provider signs in as a service principal. A resource it creates or imports is owned by
`terraform/<owner_label>`; a write to a resource with another owner is refused, and so is a write to one changed since
Terraform read it. Give each configuration that manages the same project its own label.

## Import

By id, or by project and name:

```hcl
import {
  to = hostport_app.web
  id = "7f0e7a8e-0000-4000-8000-000000000001"   # or "<project_id>/web"
}
```

The import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.
`hostport blueprint export --form terraform --out <folder>` writes the resource and import blocks of a whole project.

## GitHub repositories

`hostport_app` and `hostport_function` build from a private GitHub repository granted to a GitHub account connected to
the organization, with no personal GitHub link and no person attached. Connecting an account is portal-only
(Organization → Integrations): it needs a person signed in to GitHub, so neither the provider nor the API can connect
one. `GET /v1/integrations/github/accounts` lists the connected accounts, and
`GET /v1/integrations/github/accounts/{id}/repositories` the repositories one grants.

## Releases

A `v` tag (SemVer, such as `v1.2.0`) runs `.github/workflows/release.yml`, which publishes a GitHub release that both
registries take:

- `terraform-provider-hostport_<version>_<os>_<arch>.zip` for `darwin`, `linux` and `windows` on `amd64` and `arm64`,
  each holding the binary `terraform-provider-hostport_v<version>`;
- `terraform-provider-hostport_<version>_manifest.json`, protocol 6.0;
- `terraform-provider-hostport_<version>_SHA256SUMS`, over the zips and the manifest, and its binary GPG signature
  `..._SHA256SUMS.sig` by the RSA key in `signing-key.asc`, whose public half both registries hold.

Terraform and OpenTofu check the signature at `init`. To check a download by hand:

```sh
gpg --import signing-key.asc
gpg --verify terraform-provider-hostport_<version>_SHA256SUMS.sig terraform-provider-hostport_<version>_SHA256SUMS
sha256sum --check --ignore-missing terraform-provider-hostport_<version>_SHA256SUMS
```

The build is reproducible: `scripts/build.sh <version> <dir>` in a checkout of the tag makes the same zips and
`SHA256SUMS`, in the golang image `Dockerfile` pins by digest, with every archive entry stamped with the commit's time.
`scripts/sign.sh` signs, on its own runner, in the `release` environment that alone holds the key, and
`scripts/verify.sh` checks the result as the registries will before anything is uploaded.

## Development

The Go toolchain is pinned by digest in `Dockerfile`; unit tests drive the provider over protocol 6 against an in-memory
API without requiring a Terraform or OpenTofu binary.

- Regenerate resource types (`internal/provider/types_gen.go`) and registry documentation (`docs/`) from
  `schema/openapi.v1.json`:
  ```sh
  go generate ./...
  ```
- Verify modules, formatting, docs, vet, and unit tests:
  ```sh
  go mod verify
  go mod tidy -diff
  gofmt -l .
  go run ./internal/cmd/docs -check -out docs
  go vet ./...
  go test -count=1 ./...
  ```
- Build a reproducible unsigned release in the pinned Go container:
  ```sh
  bash scripts/build.sh <version> dist
  ```
- Verify a signed release archive directory against `signing-key.asc`:
  ```sh
  bash scripts/verify.sh dist <version> signing-key.asc
  ```

Dependencies are pinned by checksum in `go.sum` and verified with `go mod verify` on every build. Raise a dependency
only by a reviewed change to `go.mod` and `go.sum`. Every action in `.github/workflows/release.yml` is pinned to a full
commit SHA, enforced by `internal/release/workflow_test.go`.

# Pinned Go toolchain used to build, test, and package provider releases.
# The provider is not deployed as a container: Terraform and OpenTofu run the
# platform-specific binary built from this image.
FROM golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/terraform-provider-hostport .

FROM scratch
COPY --from=build /out/terraform-provider-hostport /terraform-provider-hostport
ENTRYPOINT ["/terraform-provider-hostport"]

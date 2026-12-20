// Command terraform-provider-hostport is the Hostport provider for Terraform and OpenTofu.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/hostport/terraform-provider-hostport/internal/provider"
)

//go:generate go run ./internal/cmd/generate -schema schema/openapi.v1.json -out internal/provider/types_gen.go
//go:generate go run ./internal/cmd/docs -out docs

// version is set by the release build (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	debug := flag.Bool("debug", false, "run with support for debuggers such as delve")
	flag.Parse()
	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address:         "registry.terraform.io/hostport/hostport",
		Debug:           *debug,
		ProtocolVersion: 6,
	})
	if err != nil {
		log.Fatal(err)
	}
}

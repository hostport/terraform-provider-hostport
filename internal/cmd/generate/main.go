// Command generate writes the provider's resource types from the desired-state API's OpenAPI document, or with
// -check says whether the types already written are what the document generates, naming what they lack.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	"github.com/hostport/terraform-provider-hostport/internal/provider"
	"github.com/hostport/terraform-provider-hostport/internal/schema"
)

func main() {
	document := flag.String("schema", "", "the desired-state API's OpenAPI document")
	out := flag.String("out", "", "the Go file the types are written to")
	check := flag.Bool("check", false, "change nothing: exit 1 when the file is not what the document generates")
	flag.Parse()
	if *document == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: generate -schema <openapi.json> -out <types_gen.go> [-check]")
		os.Exit(2)
	}
	if err := run(*document, *out, *check); err != nil {
		fmt.Fprintln(os.Stderr, "generate:", err)
		os.Exit(1)
	}
}

func run(document, out string, check bool) error {
	text, err := os.ReadFile(document)
	if err != nil {
		return err
	}
	types, err := schema.Load(text)
	if err != nil {
		return err
	}
	source, err := schema.Render("provider", "Types", "the desired-state API's OpenAPI document", types)
	if err != nil {
		return err
	}
	if !check {
		return os.WriteFile(out, source, 0o644)
	}
	// The types this command was built with are the ones in out, so each difference can be named, not just found.
	for _, missing := range schema.Missing(types, provider.Types) {
		fmt.Fprintln(os.Stderr, missing)
	}
	current, err := os.ReadFile(out)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, source) {
		return fmt.Errorf("%s is not what %s generates: run go generate ./... and commit the result", out, document)
	}
	return nil
}

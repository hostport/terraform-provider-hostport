// Command release builds the provider for every platform a release carries and packages it as the registries take
// it (release build), or names how a release directory differs from that (release verify). scripts/build.sh runs it in
// the golang image the Dockerfile pins by digest; signing is scripts/sign.sh's, which alone sees the key.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/hostport/terraform-provider-hostport/internal/release"
)

const usage = `usage:
  release build -version <x.y.z> -out <dir>     SOURCE_DATE_EPOCH: the commit's time, stamped on every archive entry
  release verify -version <x.y.z> -dir <dir> [-signed]`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	flags := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	version := flags.String("version", "", "the release's version, without the tag's v")
	out := flags.String("out", "", "build: the directory the release is written to; it must not exist yet")
	dir := flags.String("dir", "", "verify: the release directory")
	signed := flags.Bool("signed", false, "verify: the release also carries its SHA256SUMS signature")
	_ = flags.Parse(os.Args[2:])
	switch os.Args[1] {
	case "build":
		if err := build(*version, *out); err != nil {
			fmt.Fprintln(os.Stderr, "release build:", err)
			os.Exit(1)
		}
	case "verify":
		problems := release.Verify(*dir, *version, *signed)
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, p)
		}
		if len(problems) > 0 {
			os.Exit(1)
		}
		fmt.Printf("%s: the release of %s is complete and well-formed\n", *dir, *version)
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
}

func build(version, out string) error {
	if err := release.CheckVersion(version); err != nil {
		return err
	}
	if out == "" {
		return errors.New("-out is required")
	}
	epoch, err := strconv.ParseInt(os.Getenv("SOURCE_DATE_EPOCH"), 10, 64)
	if err != nil || epoch <= 0 {
		return errors.New("SOURCE_DATE_EPOCH must be the released commit's time in Unix seconds: without it the " +
			"archives carry the build's time, and no rebuild makes the same bytes")
	}
	manifest, err := os.ReadFile(release.ManifestFile)
	if err != nil {
		return fmt.Errorf("run it from the module's root: %w", err)
	}
	scratch, err := os.MkdirTemp("", "provider-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)

	binaries := map[release.Target][]byte{}
	for _, t := range release.Targets {
		binary := filepath.Join(scratch, t.OS+"_"+t.Arch, release.Binary(version, t))
		cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", release.LDFlags(version),
			"-o", binary, ".")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.OS, "GOARCH="+t.Arch, "GOFLAGS=-mod=readonly")
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("go build for %s/%s: %w", t.OS, t.Arch, err)
		}
		if binaries[t], err = os.ReadFile(binary); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "built %s/%s\n", t.OS, t.Arch)
	}
	if err := release.Package(out, version, binaries, manifest, time.Unix(epoch, 0)); err != nil {
		return err
	}
	if problems := release.Verify(out, version, false); len(problems) > 0 {
		return fmt.Errorf("what was built is not a release: %v", problems)
	}
	return nil
}

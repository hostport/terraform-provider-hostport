// Package release builds, packages and checks a provider release in the layout the Terraform Registry and the
// OpenTofu Registry read from a GitHub release: one zip per platform holding the binary, the
// registry manifest, a SHA256SUMS over both and a binary detached GPG signature of the SHA256SUMS.
package release

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	Name       = "terraform-provider-hostport"
	ModulePath = "github.com/hostport/terraform-provider-hostport"
	// ManifestFile is the registry manifest at the repository's root; a release carries it renamed by Manifest.
	ManifestFile = "terraform-registry-manifest.json"
)

type Target struct{ OS, Arch string }

// Targets are the platforms each release carries.
var Targets = []Target{
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"linux", "amd64"}, {"linux", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

// SemVer 2.0 without the tag's "v": the registries read the version from a v-tag and name every asset without it.
var semver = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
	`(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?` +
	`(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

func CheckVersion(version string) error {
	if !semver.MatchString(version) {
		return fmt.Errorf("%q is not a semantic version without a leading v, such as 1.2.3", version)
	}
	return nil
}

func Binary(version string, t Target) string {
	name := Name + "_v" + version
	if t.OS == "windows" {
		name += ".exe"
	}
	return name
}

func Archive(version string, t Target) string {
	return fmt.Sprintf("%s_%s_%s_%s.zip", Name, version, t.OS, t.Arch)
}

func Manifest(version string) string  { return Name + "_" + version + "_manifest.json" }
func Sums(version string) string      { return Name + "_" + version + "_SHA256SUMS" }
func Signature(version string) string { return Sums(version) + ".sig" }

// LDFlags strips the symbol table and DWARF, which carry nothing a user needs, and stamps the version.
func LDFlags(version string) string { return "-s -w -X main.version=" + version }

// Zip writes an archive holding one executable. Its entry's time is the one given and its mode fixed, so the same
// binary always makes the same bytes.
func Zip(w io.Writer, name string, binary []byte, modified time.Time) error {
	z := zip.NewWriter(w)
	header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified.UTC()}
	header.SetMode(0o755)
	entry, err := z.CreateHeader(header)
	if err != nil {
		return err
	}
	if _, err := entry.Write(binary); err != nil {
		return err
	}
	return z.Close()
}

// Package writes the release of version into out, which must not exist yet, so nothing earlier is uploaded with it:
// a zip per target from binaries, the manifest under its release name, and the SHA256SUMS over them.
func Package(out, version string, binaries map[Target][]byte, manifest []byte, modified time.Time) error {
	if err := CheckVersion(version); err != nil {
		return err
	}
	if err := CheckManifest(manifest); err != nil {
		return err
	}
	if err := os.Mkdir(out, 0o755); err != nil {
		return err
	}
	names := []string{Manifest(version)}
	for _, t := range Targets {
		binary, ok := binaries[t]
		if !ok {
			return fmt.Errorf("no binary for %s/%s", t.OS, t.Arch)
		}
		var archive bytes.Buffer
		if err := Zip(&archive, Binary(version, t), binary, modified); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, Archive(version, t)), archive.Bytes(), 0o644); err != nil {
			return err
		}
		names = append(names, Archive(version, t))
	}
	if err := os.WriteFile(filepath.Join(out, Manifest(version)), manifest, 0o644); err != nil {
		return err
	}
	sums, err := SumsOf(out, names)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, Sums(version)), sums, 0o644)
}

// SumsOf is the SHA256SUMS of the named files in dir, in the format of `shasum -a 256`, sorted by name.
func SumsOf(dir string, names []string) ([]byte, error) {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	var out bytes.Buffer
	for _, name := range sorted {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&out, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	return out.Bytes(), nil
}

// The provider serves protocol 6 only (main.go), so a manifest claiming anything else would let a tool that speaks
// only protocol 5 install a provider it cannot run.
type manifest struct {
	Version  int `json:"version"`
	Metadata struct {
		ProtocolVersions []string `json:"protocol_versions"`
	} `json:"metadata"`
}

func CheckManifest(data []byte) error {
	var m manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return fmt.Errorf("the manifest is not the registry's JSON: %v", err)
	}
	if m.Version != 1 || len(m.Metadata.ProtocolVersions) != 1 || m.Metadata.ProtocolVersions[0] != "6.0" {
		return fmt.Errorf(`the manifest must be version 1 with protocol_versions ["6.0"], and is %s`, bytes.TrimSpace(data))
	}
	return nil
}

var sumLine = regexp.MustCompile(`^([0-9a-f]{64})  (\S+)$`)

// Verify names each way the release in dir differs from what the registries take for version: the files, their
// checksums, the manifest, each archive's one binary and what that binary was built for and with. A signed release
// also carries a binary, not ASCII-armoured, signature; whether it verifies against the registered key is gpg's
// (scripts/verify.sh).
func Verify(dir, version string, signed bool) []string {
	if err := CheckVersion(version); err != nil {
		return []string{err.Error()}
	}
	var problems []string
	expected := map[string]bool{Manifest(version): true, Sums(version): true}
	for _, t := range Targets {
		expected[Archive(version, t)] = true
	}
	if signed {
		expected[Signature(version)] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{err.Error()}
	}
	present := map[string]bool{}
	for _, e := range entries {
		present[e.Name()] = true
		if !expected[e.Name()] {
			problems = append(problems, e.Name()+": not part of a release, and every file here is uploaded as one of its assets")
		}
	}
	for _, name := range sortedKeys(expected) {
		if !present[name] {
			problems = append(problems, name+": missing")
		}
	}
	if len(problems) > 0 {
		return problems
	}

	problems = append(problems, verifySums(dir, version)...)
	if data, err := os.ReadFile(filepath.Join(dir, Manifest(version))); err != nil {
		problems = append(problems, err.Error())
	} else if err := CheckManifest(data); err != nil {
		problems = append(problems, Manifest(version)+": "+err.Error())
	}
	for _, t := range Targets {
		for _, p := range verifyArchive(filepath.Join(dir, Archive(version, t)), version, t) {
			problems = append(problems, Archive(version, t)+": "+p)
		}
	}
	if signed {
		sig, err := os.ReadFile(filepath.Join(dir, Signature(version)))
		switch {
		case err != nil:
			problems = append(problems, err.Error())
		case len(sig) == 0 || sig[0]&0x80 == 0:
			problems = append(problems, Signature(version)+": not a binary OpenPGP signature; the Terraform Registry "+
				"refuses an ASCII-armoured one")
		}
	}
	return problems
}

func verifySums(dir, version string) []string {
	data, err := os.ReadFile(filepath.Join(dir, Sums(version)))
	if err != nil {
		return []string{err.Error()}
	}
	var problems []string
	listed := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		m := sumLine.FindStringSubmatch(line)
		if m == nil {
			problems = append(problems, fmt.Sprintf("%s: %q is not a line of `shasum -a 256`", Sums(version), line))
			continue
		}
		if _, twice := listed[m[2]]; twice {
			problems = append(problems, Sums(version)+": lists "+m[2]+" twice")
		}
		listed[m[2]] = m[1]
	}
	covered := []string{Manifest(version)}
	for _, t := range Targets {
		covered = append(covered, Archive(version, t))
	}
	want := map[string]bool{}
	for _, name := range covered {
		want[name] = true
		sum, ok := listed[name]
		if !ok {
			problems = append(problems, Sums(version)+": does not list "+name)
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		actual := sha256.Sum256(content)
		if hex.EncodeToString(actual[:]) != sum {
			problems = append(problems, name+": its SHA-256 is not the one "+Sums(version)+" lists")
		}
	}
	for _, name := range sortedKeys(listed) {
		if !want[name] {
			problems = append(problems, Sums(version)+": lists "+name+", which a release does not carry")
		}
	}
	return problems
}

func verifyArchive(path, version string, t Target) []string {
	z, err := zip.OpenReader(path)
	if err != nil {
		return []string{err.Error()}
	}
	defer z.Close()
	if len(z.File) != 1 || z.File[0].Name != Binary(version, t) {
		var names []string
		for _, f := range z.File {
			names = append(names, f.Name)
		}
		return []string{fmt.Sprintf("holds %q, and must hold only %s", names, Binary(version, t))}
	}
	f := z.File[0]
	var problems []string
	if f.Mode()&0o111 == 0 {
		problems = append(problems, f.Name+" is not executable")
	}
	r, err := f.Open()
	if err != nil {
		return append(problems, err.Error())
	}
	defer r.Close()
	binary, err := io.ReadAll(r)
	if err != nil {
		return append(problems, err.Error())
	}
	return append(problems, verifyBinary(binary, t)...)
}

// What the release build's own settings put in a binary's build information, which survives -s -w: a binary built
// for another platform, with cgo or without -trimpath (it would carry the builder's paths) differs here. The version
// -ldflags stamps is not among them: with -trimpath, go build leaves -ldflags out (go.dev/issue/52372).
func verifyBinary(binary []byte, t Target) []string {
	info, err := buildinfo.Read(bytes.NewReader(binary))
	if err != nil {
		return []string{"its binary carries no Go build information: " + err.Error()}
	}
	var problems []string
	if info.Path != ModulePath {
		problems = append(problems, fmt.Sprintf("its binary is %s, not %s", info.Path, ModulePath))
	}
	want := map[string]string{
		"GOOS": t.OS, "GOARCH": t.Arch, "CGO_ENABLED": "0", "-trimpath": "true",
	}
	got := map[string]string{}
	for _, s := range info.Settings {
		got[s.Key] = s.Value
	}
	for _, key := range sortedKeys(want) {
		if got[key] != want[key] {
			problems = append(problems, fmt.Sprintf("its binary was built with %s=%q, not %q", key, got[key], want[key]))
		}
	}
	if _, ok := got["vcs.revision"]; ok {
		problems = append(problems, "its binary carries the checkout's VCS state, so a build from the same source "+
			"outside a git checkout makes other bytes: build with -buildvcs=false")
	}
	return problems
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

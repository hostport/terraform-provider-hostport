package release

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var stamp = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func TestTheNamesAreTheRegistryLayout(t *testing.T) {
	linux, windows := Target{"linux", "amd64"}, Target{"windows", "arm64"}
	for got, want := range map[string]string{
		Archive("1.2.3", linux):        "terraform-provider-hostport_1.2.3_linux_amd64.zip",
		Binary("1.2.3", linux):         "terraform-provider-hostport_v1.2.3",
		Binary("1.2.3", windows):       "terraform-provider-hostport_v1.2.3.exe",
		Manifest("1.2.3"):              "terraform-provider-hostport_1.2.3_manifest.json",
		Sums("1.2.3"):                  "terraform-provider-hostport_1.2.3_SHA256SUMS",
		Signature("1.2.3"):             "terraform-provider-hostport_1.2.3_SHA256SUMS.sig",
		Archive("0.1.0-rc.1", windows): "terraform-provider-hostport_0.1.0-rc.1_windows_arm64.zip",
	} {
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestAVersionIsSemVerWithoutTheTagsV(t *testing.T) {
	for _, v := range []string{"1.2.3", "0.1.0", "1.0.0-rc.1", "0.0.0-dryrun.20261210", "1.2.3+build.5"} {
		if err := CheckVersion(v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"", "v1.2.3", "1.2", "01.2.3", "1.2.3-", "1.2.3 ", "1.2.3/../x"} {
		if CheckVersion(v) == nil {
			t.Errorf("%q was taken as a version", v)
		}
	}
}

func TestTheSameBinaryMakesTheSameZip(t *testing.T) {
	var a, b, later bytes.Buffer
	for _, z := range []struct {
		w *bytes.Buffer
		t time.Time
	}{{&a, stamp}, {&b, stamp.In(time.FixedZone("CET", 3600))}, {&later, stamp.Add(time.Second * 2)}} {
		if err := Zip(z.w, "terraform-provider-hostport_v1.2.3", []byte("binary"), z.t); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("the same binary and time zipped twice made different bytes")
	}
	if bytes.Equal(a.Bytes(), later.Bytes()) {
		t.Error("the entry's time is not in the zip, so the stamp the build is given decides nothing")
	}
	z, err := zip.NewReader(bytes.NewReader(a.Bytes()), int64(a.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 1 || z.File[0].Mode() != 0o755 || !z.File[0].Modified.Equal(stamp) {
		t.Errorf("want one 0755 entry stamped %v, got %d entries, %v, %v", stamp, len(z.File), z.File[0].Mode(), z.File[0].Modified)
	}
}

func TestTheSumsAreShasumsFormatSortedByName(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "b.zip", "bee")
	write(t, dir, "a.json", "ay")
	sums, err := SumsOf(dir, []string{"b.zip", "a.json"})
	if err != nil {
		t.Fatal(err)
	}
	want := hash("ay") + "  a.json\n" + hash("bee") + "  b.zip\n"
	if string(sums) != want {
		t.Errorf("got\n%s\nwant\n%s", sums, want)
	}
}

func TestTheRepositorysManifestIsProtocolSix(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckManifest(data); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{
		`{"version":1,"metadata":{"protocol_versions":["5.0"]}}`,
		`{"version":1,"metadata":{"protocol_versions":["5.0","6.0"]}}`,
		`{"version":2,"metadata":{"protocol_versions":["6.0"]}}`,
		`{"version":1,"metadata":{"protocol_versions":["6.0"],"extra":true}}`,
		`{"version":1,"metadata":{"protocol_versions":["6.0"]},}`,
	} {
		if CheckManifest([]byte(bad)) == nil {
			t.Errorf("%s was taken as the manifest", bad)
		}
	}
}

// A release of one target, the host's, so the test builds one real binary: what each target's binary was built for is
// checked by name in TestABinaryBuiltForAnotherTargetOrOtherwiseIsRefused, and the six of a release by the dry run.
func hostRelease(t *testing.T, version string) string {
	t.Helper()
	host := Target{runtime.GOOS, runtime.GOARCH}
	saved := Targets
	Targets = []Target{host}
	t.Cleanup(func() { Targets = saved })
	manifest, err := os.ReadFile(filepath.Join("..", "..", ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "dist")
	binary := buildBinary(t, "-trimpath", "-buildvcs=false", "-ldflags", LDFlags(version))
	if err := Package(out, version, map[Target][]byte{host: binary}, manifest, stamp); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAWellFormedReleaseVerifies(t *testing.T) {
	dir := hostRelease(t, "1.2.3")
	if problems := Verify(dir, "1.2.3", false); len(problems) > 0 {
		t.Fatalf("unsigned: %v", problems)
	}
	write(t, dir, Signature("1.2.3"), "\x89\x02\x33binary signature packet")
	if problems := Verify(dir, "1.2.3", true); len(problems) > 0 {
		t.Fatalf("signed: %v", problems)
	}
	if problems := Verify(dir, "1.2.4", true); len(problems) == 0 {
		t.Error("a release of 1.2.3 verified as 1.2.4")
	}
}

func TestEachWayAReleaseCanDifferIsNamed(t *testing.T) {
	host := Target{runtime.GOOS, runtime.GOARCH}
	for _, c := range []struct {
		name, want string
		signed     bool
		change     func(t *testing.T, dir string)
	}{
		{"an extra file", "notes.txt: not part of a release", false, func(t *testing.T, dir string) {
			write(t, dir, "notes.txt", "x")
		}},
		{"the manifest missing", Manifest("1.2.3") + ": missing", false, func(t *testing.T, dir string) {
			remove(t, dir, Manifest("1.2.3"))
		}},
		{"the signature missing", Signature("1.2.3") + ": missing", true, func(*testing.T, string) {}},
		{"an ASCII-armoured signature", "not a binary OpenPGP signature", true, func(t *testing.T, dir string) {
			write(t, dir, Signature("1.2.3"), "-----BEGIN PGP SIGNATURE-----\n")
		}},
		{"an archive changed after its sum", "its SHA-256 is not the one", false, func(t *testing.T, dir string) {
			write(t, dir, Archive("1.2.3", host), "changed")
		}},
		{"the manifest not summed", "does not list " + Manifest("1.2.3"), false, func(t *testing.T, dir string) {
			sums := read(t, dir, Sums("1.2.3"))
			var kept []string
			for _, line := range strings.SplitAfter(sums, "\n") {
				if !strings.Contains(line, "manifest") {
					kept = append(kept, line)
				}
			}
			write(t, dir, Sums("1.2.3"), strings.Join(kept, ""))
		}},
		{"a sum for something else", "lists other.zip, which a release does not carry", false, func(t *testing.T, dir string) {
			write(t, dir, Sums("1.2.3"), read(t, dir, Sums("1.2.3"))+hash("x")+"  other.zip\n")
		}},
		{"a manifest of protocol 5", "protocol_versions", false, func(t *testing.T, dir string) {
			write(t, dir, Manifest("1.2.3"), `{"version":1,"metadata":{"protocol_versions":["5.0"]}}`)
			resum(t, dir)
		}},
		{"an archive with a second file", "must hold only", false, func(t *testing.T, dir string) {
			var archive bytes.Buffer
			z := zip.NewWriter(&archive)
			for _, name := range []string{Binary("1.2.3", host), "README"} {
				w, _ := z.Create(name)
				_, _ = w.Write([]byte("x"))
			}
			_ = z.Close()
			write(t, dir, Archive("1.2.3", host), archive.String())
			resum(t, dir)
		}},
		{"an archive whose binary is not executable", "is not executable", false, func(t *testing.T, dir string) {
			var archive bytes.Buffer
			z := zip.NewWriter(&archive)
			h := &zip.FileHeader{Name: Binary("1.2.3", host), Method: zip.Deflate}
			h.SetMode(0o644)
			w, _ := z.CreateHeader(h)
			_, _ = w.Write(buildBinary(t, "-trimpath", "-buildvcs=false", "-ldflags", LDFlags("1.2.3")))
			_ = z.Close()
			write(t, dir, Archive("1.2.3", host), archive.String())
			resum(t, dir)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := hostRelease(t, "1.2.3")
			c.change(t, dir)
			problems := strings.Join(Verify(dir, "1.2.3", c.signed), "\n")
			if !strings.Contains(problems, c.want) {
				t.Errorf("want a problem naming %q, got:\n%s", c.want, problems)
			}
		})
	}
}

func TestABinaryBuiltForAnotherTargetOrOtherwiseIsRefused(t *testing.T) {
	host := Target{runtime.GOOS, runtime.GOARCH}
	good := buildBinary(t, "-trimpath", "-buildvcs=false", "-ldflags", LDFlags("1.2.3"))
	if problems := verifyBinary(good, host); len(problems) > 0 {
		t.Fatalf("the release build's own settings: %v", problems)
	}
	other := Target{"windows", "arm64"}
	if host == other {
		other = Target{"linux", "amd64"}
	}
	for _, c := range []struct {
		name, want string
		binary     []byte
		target     Target
	}{
		{"another platform", "GOOS", good, other},
		{"without -trimpath", "-trimpath", buildBinary(t, "-buildvcs=false", "-ldflags", LDFlags("1.2.3")), host},
		{"not a Go binary", "no Go build information", []byte("#!/bin/sh\n"), host},
	} {
		problems := strings.Join(verifyBinary(c.binary, c.target), "\n")
		if !strings.Contains(problems, c.want) {
			t.Errorf("%s: want a problem naming %q, got %q", c.name, c.want, problems)
		}
	}
}

// buildBinary builds a stand-in main package under the provider's module path, for the host, with the flags given.
func buildBinary(t *testing.T, flags ...string) []byte {
	t.Helper()
	src := t.TempDir()
	write(t, src, "go.mod", "module "+ModulePath+"\n\ngo 1.26\n")
	write(t, src, "main.go", "package main\n\nvar version = \"dev\"\n\nfunc main() { println(version) }\n")
	out := filepath.Join(t.TempDir(), "provider")
	cmd := exec.Command("go", append(append([]string{"build"}, flags...), "-o", out, ".")...)
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=")
	if text, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, text)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func resum(t *testing.T, dir string) {
	t.Helper()
	names := []string{Manifest("1.2.3")}
	for _, target := range Targets {
		names = append(names, Archive("1.2.3", target))
	}
	sums, err := SumsOf(dir, names)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, Sums("1.2.3"), string(sums))
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func remove(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

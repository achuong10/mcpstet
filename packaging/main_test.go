package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var systems = []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64", "windows_arm64"}

// sum is another made-up checksum for each system.
func sum(i int) string { return strings.Repeat(fmt.Sprint(i), 64) }

// release writes what GoReleaser leaves behind, without the archives.
func newRelease(t *testing.T, version string, systems []string) string {
	t.Helper()
	dist := t.TempDir()
	var sums strings.Builder
	for i, system := range systems {
		format := "tar.gz"
		if strings.HasPrefix(system, "windows") {
			format = "zip"
		}
		fmt.Fprintf(&sums, "%s  mcpstet_%s_%s.%s\n", sum(i), version, system, format)
	}
	for name, text := range map[string]string{
		"checksums.txt": sums.String(),
		"metadata.json": `{"project_name":"mcpstet","tag":"v0.0.0","version":"` + version + `","date":"2026-12-22T00:00:00Z"}`,
	} {
		if err := os.WriteFile(filepath.Join(dist, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dist
}

func TestWrite(t *testing.T) {
	const version = "0.2.0-rc.1"
	dist := newRelease(t, version, systems)
	if err := write(dist, ""); err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, path := range outputs {
		text, err := os.ReadFile(filepath.Join(dist, "packages", path))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(text), version) || strings.Contains(string(text), "{{") || strings.Contains(string(text), "\r") {
			t.Errorf("%s:\n%s", path, text)
		}
		all += string(text)
	}
	// Every archive stands next to its own checksum, and there is no other.
	pairs := regexp.MustCompile(`(?m)^\s*(?:- )?(?:url|InstallerUrl:) "?(\S+?)"?\n\s*(?:sha256|InstallerSha256:) "?([0-9a-f]{64})"?$`).FindAllStringSubmatch(all, -1)
	got := map[string]string{}
	for _, p := range pairs {
		got[p[1]] = p[2]
	}
	if len(pairs) != len(systems) || strings.Count(all, "/releases/download/") != len(systems) {
		t.Errorf("%d archives in\n%s", len(pairs), all)
	}
	for i, system := range systems {
		url := "https://github.com/alx-chuong/mcpstet/releases/download/v0.2.0-rc.1/mcpstet_0.2.0-rc.1_" + system + ".tar.gz"
		if strings.HasPrefix(system, "windows") {
			url = strings.TrimSuffix(url, ".tar.gz") + ".zip"
		}
		if got[url] != sum(i) {
			t.Errorf("%s has checksum %q, want %q", url, got[url], sum(i))
		}
	}
}

func TestIncompleteRelease(t *testing.T) {
	for name, dist := range map[string]string{
		"no archive for one system": newRelease(t, "0.2.0", systems[1:]),
		"no version":                newRelease(t, "", systems),
		"odd version":               newRelease(t, `0.2.0\"\nevil`, systems),
		"nothing":                   t.TempDir(),
	} {
		if err := write(dist, ""); err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, err := os.Stat(filepath.Join(dist, "packages")); err == nil {
			t.Errorf("%s: files were written", name)
		}
	}
}

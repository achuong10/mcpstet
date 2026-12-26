// Command packaging writes the files for Homebrew and winget from the archives
// of a release. It publishes nothing.
//
//	go run ./packaging dist
package main

import (
	"bytes"
	"embed"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

const releases = "https://github.com/alx-chuong/mcpstet/releases/download"

//go:embed templates
var templates embed.FS

// outputs maps each template to its place under <dist>/packages.
var outputs = map[string]string{
	"mcpstet.rb":                           "homebrew/mcpstet.rb",
	"alx-chuong.mcpstet.yaml":              "winget/alx-chuong.mcpstet.yaml",
	"alx-chuong.mcpstet.installer.yaml":    "winget/alx-chuong.mcpstet.installer.yaml",
	"alx-chuong.mcpstet.locale.en-US.yaml": "winget/alx-chuong.mcpstet.locale.en-US.yaml",
}

func main() {
	url := flag.String("url", "", "take the archives from here instead of the release, for tests")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: go run ./packaging [-url <folder>] <dist>")
		os.Exit(2)
	}
	if err := write(flag.Arg(0), *url); err != nil {
		fmt.Fprintln(os.Stderr, "packaging:", err)
		os.Exit(3)
	}
}

// release is what the templates use.
type release struct {
	Version string
	url     string
	sums    map[string]string // by file name
}

// write reads metadata.json and checksums.txt, which GoReleaser leaves in dist.
func write(dist, url string) error {
	data, err := os.ReadFile(filepath.Join(dist, "metadata.json"))
	if err != nil {
		return err
	}
	var r release
	if err := json.Unmarshal(data, &r, json.MatchCaseInsensitiveNames(true)); err != nil {
		return err
	}
	if !regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`).MatchString(r.Version) {
		return fmt.Errorf("%q is not a version", r.Version)
	}
	if r.url = url; url == "" {
		r.url = releases + "/v" + r.Version
	}
	if data, err = os.ReadFile(filepath.Join(dist, "checksums.txt")); err != nil {
		return err
	}
	r.sums = map[string]string{}
	for line := range strings.Lines(string(data)) {
		sum, name, ok := strings.Cut(strings.TrimSpace(line), "  ")
		if !ok || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(sum) {
			return fmt.Errorf("checksums.txt has an odd line: %q", line)
		}
		r.sums[name] = sum
	}

	// Nothing is written unless every file can be.
	texts, err := template.New("").Option("missingkey=error").ParseFS(templates, "templates/*")
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for name, path := range outputs {
		var out bytes.Buffer
		if err := texts.ExecuteTemplate(&out, name, r); err != nil {
			return err
		}
		files[path] = out.Bytes()
	}
	for path, text := range files {
		path = filepath.Join(dist, "packages", filepath.FromSlash(path))
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, text, 0o644)); err != nil {
			return err
		}
	}
	return nil
}

func (r release) archive(system string) string {
	format := ".tar.gz"
	if strings.HasPrefix(system, "windows") {
		format = ".zip"
	}
	return "mcpstet_" + r.Version + "_" + system + format
}

// URL is where the archive for a system, such as darwin_arm64, will be.
func (r release) URL(system string) string { return r.url + "/" + r.archive(system) }

// Sum is the SHA-256 of that archive.
func (r release) Sum(system string) (string, error) {
	sum, ok := r.sums[r.archive(system)]
	if !ok {
		return "", fmt.Errorf("checksums.txt has no %s", r.archive(system))
	}
	return sum, nil
}

// Package baseline reads and writes reviewed tool lists in .mcpstet.
package baseline

import (
	"bytes"
	"crypto/rand"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
)

const (
	// Dir is the baseline folder inside the project folder.
	Dir = ".mcpstet"
	// MaxBytes limits one baseline file.
	MaxBytes = 64 << 20

	// A baseline is format 1 unless it records instructions, which need
	// format 2. Every file v0.1 wrote stays the same.
	formatVersion             = 1
	formatVersionInstructions = 2
	// A definition sits at most this much deeper here than in an export.
	extraDepth = 1
)

var (
	// ErrCorrupt means the baseline file exists but cannot be trusted.
	ErrCorrupt = errors.New("baseline is corrupted")
	// ErrChanged means the baseline changed while it was being reviewed.
	ErrChanged = errors.New("the baseline changed during the review; nothing was written")

	validName    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	reservedName = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
)

type document struct {
	FormatVersion int    `json:"formatVersion"`
	Server        string `json:"server"`
	// ServerVersion is only in the approvals of the guard.
	ServerVersion string         `json:"serverVersion,omitzero"`
	Instructions  jsontext.Value `json:"instructions,omitzero"`
	Tools         []record       `json:"tools"`
}

type record struct {
	Name        string         `json:"name"`
	Fingerprint string         `json:"fingerprint"`
	Definition  jsontext.Value `json:"definition"`
}

// CheckName rejects server names that are not safe as file names. The error
// suggests a name that is.
func CheckName(name string) error {
	if !validName.MatchString(name) {
		err := fmt.Sprintf("server name %q is not allowed: it must start with a-z and use only a-z, 0-9, _ and - (63 characters at most)", clip(name))
		if s := SafeName(name); s != "" {
			err += "; try --name " + s
		}
		return errors.New(err)
	}
	if reservedName.MatchString(name) {
		return fmt.Errorf("server name %q is reserved by Windows; try --name %s-server", name, name)
	}
	return nil
}

// SafeName turns a rejected name into an allowed one, or returns "".
func SafeName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	s := strings.TrimLeft(b.String(), "0123456789_-")
	s = strings.TrimRight(s[:min(len(s), 63)], "-")
	if !validName.MatchString(s) || reservedName.MatchString(s) {
		return ""
	}
	return s
}

// clip shortens a name that an error quotes.
func clip(s string) string {
	if r := []rune(s); len(r) > 80 {
		return string(r[:80]) + "..."
	}
	return s
}

// Encode returns the file contents for a catalog. The same list always gives
// the same bytes, so a baseline only changes when the tools do.
func Encode(server string, c *catalog.Catalog) ([]byte, error) {
	doc := document{FormatVersion: formatVersion, Server: server, ServerVersion: c.Version, Tools: make([]record, 0, len(c.Tools))}
	if c.Instructions != nil {
		doc.FormatVersion, doc.Instructions = formatVersionInstructions, c.Instructions
	}
	for _, tool := range c.Tools {
		doc.Tools = append(doc.Tools, record{tool.Name, tool.Fingerprint, tool.Definition})
	}
	data, err := display.MarshalIndent(doc, MaxBytes)
	if errors.Is(err, display.ErrTooLarge) {
		return nil, fmt.Errorf("baseline would be larger than %d MiB", MaxBytes>>20)
	}
	return data, err
}

// Decode checks file contents and rebuilds the catalog from the definitions.
func Decode(server string, data []byte) (*catalog.Catalog, error) {
	c, err := decode(server, data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCorrupt, err)
	}
	return c, nil
}

func decode(server string, data []byte) (*catalog.Catalog, error) {
	if err := catalog.CheckDepth(data, catalog.MaxDepth+extraDepth); err != nil {
		return nil, err
	}
	// Check the version first: a later format may have other fields.
	var version struct {
		FormatVersion jsontext.Value `json:"formatVersion"`
	}
	if err := jsonv2.Unmarshal(data, &version); err != nil {
		return nil, err
	}
	if v := string(version.FormatVersion); v != "1" && v != "2" {
		return nil, errors.New("unsupported formatVersion")
	}
	var doc document
	if err := jsonv2.Unmarshal(data, &doc, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	instructions, err := catalog.ReadInstructions(doc.Instructions)
	switch {
	case err != nil:
		return nil, err
	case doc.FormatVersion == formatVersion && doc.Instructions != nil:
		return nil, errors.New("formatVersion 1 cannot hold instructions")
	case doc.FormatVersion == formatVersionInstructions && instructions == nil:
		return nil, errors.New("formatVersion 2 needs instructions")
	}
	if doc.Server != server {
		return nil, fmt.Errorf("it belongs to server %q", doc.Server)
	}
	if doc.Tools == nil {
		return nil, errors.New("tools is missing")
	}
	definitions := make([]jsontext.Value, len(doc.Tools))
	recorded := make(map[string]string, len(doc.Tools))
	for i, r := range doc.Tools {
		definitions[i] = r.Definition
		recorded[r.Name] = r.Fingerprint
	}
	c, err := catalog.New(definitions)
	if err != nil {
		return nil, err
	}
	c.Instructions, c.Version = instructions, catalog.AllowedVersion(doc.ServerVersion)
	for _, tool := range c.Tools {
		fingerprint, ok := recorded[tool.Name]
		if !ok {
			return nil, fmt.Errorf("tool %q is recorded under another name", tool.Name)
		}
		if fingerprint != tool.Fingerprint {
			return nil, fmt.Errorf("fingerprint of tool %q does not match its definition", tool.Name)
		}
	}
	return c, nil
}

// Store gives access to the baselines of one project folder. It cannot reach
// outside that folder, even through links.
type Store struct {
	root *os.Root

	// Test hooks.
	write        func(*os.File, []byte) error
	beforeCommit func()
}

// Open opens the project folder that holds, or will hold, .mcpstet.
func Open(project string) (*Store, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	return &Store{root: root, write: writeAndSync, beforeCommit: func() {}}, nil
}

// Close releases the project folder.
func (s *Store) Close() error { return s.root.Close() }

// Path returns where a baseline lives, relative to the project folder.
func Path(server string) string { return Dir + "/" + server + ".json" }

// Read returns the raw contents of a baseline. A missing one is fs.ErrNotExist.
func (s *Store) Read(server string) ([]byte, error) {
	if err := s.checkDir(); err != nil {
		return nil, err
	}
	path := Path(server)
	info, err := s.root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is a link or not a regular file", path)
	}
	f, err := s.root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("%w: larger than %d MiB", ErrCorrupt, MaxBytes>>20)
	}
	return data, nil
}

// Create writes a first baseline. It never replaces one: an existing file is
// fs.ErrExist.
func (s *Store) Create(server string, data []byte) error {
	if err := s.root.Mkdir(Dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := s.checkDir(); err != nil {
		return err
	}
	return s.writeNew(Path(server), data)
}

// Replace swaps a reviewed baseline for a new one. It returns ErrChanged if the
// file no longer holds the reviewed bytes. Any failure leaves the old baseline.
func (s *Store) Replace(server string, reviewed, data []byte) error {
	if err := s.checkDir(); err != nil {
		return err
	}
	path := Path(server)
	temporary := path + "." + rand.Text() + ".tmp"
	if err := s.writeNew(temporary, data); err != nil {
		return err
	}
	err := s.commit(server, temporary, path, reviewed)
	if err != nil {
		err = errors.Join(err, s.root.Remove(temporary))
	}
	return err
}

func (s *Store) commit(server, temporary, path string, reviewed []byte) error {
	s.beforeCommit()
	current, err := s.Read(server)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !bytes.Equal(current, reviewed) {
		return ErrChanged
	}
	if err != nil {
		return err
	}
	return s.root.Rename(temporary, path)
}

func (s *Store) writeNew(path string, data []byte) error {
	f, err := s.root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	err = errors.Join(s.write(f, data), f.Close())
	if err != nil {
		err = errors.Join(err, s.root.Remove(path))
	}
	return err
}

// checkDir requires a plain folder. Lstat does not report a Windows junction as
// a symlink, but it does not report it as a folder either.
func (s *Store) checkDir() error {
	info, err := s.root.Lstat(Dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is a link or not a folder", Dir)
	}
	return nil
}

func writeAndSync(f *os.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}

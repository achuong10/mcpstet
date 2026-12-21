// Package guard runs an MCP server behind the gate: it starts the server,
// passes messages between it and the client, and keeps the approvals of each
// server on this machine. It is the only package that starts programs.
package guard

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
	"path/filepath"
	"slices"
	"time"

	"github.com/achuong10/mcpstet/internal/baseline"
	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/display"
	"github.com/achuong10/mcpstet/internal/files"
	"github.com/achuong10/mcpstet/internal/gate"
)

const (
	approvedFile = "approved.json"
	heldFile     = "held.json"
	heldFormat   = 1
	foundFile    = "found.json"
	foundFormat  = 1
	// lockFile is an empty file. Programs that change found.json or held.json
	// lock it, so that none of them loses what another one saves.
	lockFile = "changes.lock"

	// maxFileDepth leaves room for what the files put around a definition.
	maxFileDepth = catalog.MaxDepth + 3
)

// ErrChanged means the approvals changed while they were being reviewed.
var ErrChanged = errors.New("the approvals changed during the review; nothing was written")

// Folder is where the approvals of every server are kept. It is in the home
// folder because packaged Windows apps get a private copy of %APPDATA%, so a
// review in a terminal would not see what the app's session wrote there.
func Folder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find your home folder: %w", err)
	}
	return filepath.Join(home, baseline.Dir, "guard"), nil
}

// IDs lists every server that has approvals or held changes.
func IDs() ([]string, error) {
	folder, err := Folder()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && baseline.CheckName(e.Name()) == nil {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

// Store holds the approvals and held changes of one server.
type Store struct {
	id   string
	root *os.Root
}

// Create opens the folder of a server and makes it if needed.
func Create(id string) (*Store, error) {
	folder, err := folderOf(id)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	return Open(id)
}

// Open opens the folder of a server. A missing one is fs.ErrNotExist.
func Open(id string) (*Store, error) {
	folder, err := folderOf(id)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	return &Store{id, root}, nil
}

func folderOf(id string) (string, error) {
	if err := baseline.CheckName(id); err != nil {
		return "", err
	}
	folder, err := Folder()
	return filepath.Join(folder, id), err
}

// Close releases the folder.
func (s *Store) Close() error { return s.root.Close() }

// Approved returns the approved list and its raw file. A missing one is
// fs.ErrNotExist.
func (s *Store) Approved() (*catalog.Catalog, []byte, error) {
	raw, err := s.read(approvedFile)
	if err != nil {
		return nil, nil, err
	}
	c, err := baseline.Decode(s.id, raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", approvedFile, err)
	}
	c.HasServerResult = true
	return c, raw, nil
}

// Unchanged returns ErrChanged if the approvals are not the reviewed ones.
func (s *Store) Unchanged(reviewed []byte) error {
	current, err := s.read(approvedFile)
	if err == nil && !bytes.Equal(current, reviewed) {
		return ErrChanged
	}
	return err
}

// Approve writes the approved list. reviewed is the file the review was based
// on, or nil if there was none. It returns ErrChanged if that is no longer so.
// A damaged file may be replaced by passing it as reviewed.
func (s *Store) Approve(reviewed []byte, c *catalog.Catalog) error {
	data, err := baseline.Encode(s.id, c)
	if err != nil {
		return err
	}
	return s.write(approvedFile, data, func() error {
		current, err := s.read(approvedFile)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			current = nil
		case err != nil:
			return err
		}
		if !bytes.Equal(current, reviewed) {
			return ErrChanged
		}
		return nil
	})
}

// RawApproved returns the approvals file without checking it, or nil if there
// is none.
func (s *Store) RawApproved() ([]byte, error) { return s.raw(approvedFile) }

type heldDocument struct {
	FormatVersion int            `json:"formatVersion"`
	Server        string         `json:"server"`
	Tools         []heldTool     `json:"tools"`
	Instructions  jsontext.Value `json:"instructions,omitzero"`
	// Definitions were found in results. Reviewed is always false.
	Definitions []foundDefinition `json:"definitions,omitzero"`
	// Notified means that the user got a notification about these changes.
	Notified bool `json:"notified,omitzero"`
}

type heldTool struct {
	Name        string         `json:"name"`
	Fingerprint string         `json:"fingerprint"`
	Definition  jsontext.Value `json:"definition"`
}

// Held returns what waits for a review and its raw file. A missing file means
// that nothing does.
func (s *Store) Held() (gate.Held, []byte, error) {
	raw, err := s.read(heldFile)
	if errors.Is(err, fs.ErrNotExist) {
		return gate.Held{}, nil, nil
	}
	if err != nil {
		return gate.Held{}, nil, err
	}
	h, _, err := decodeHeld(s.id, raw)
	if err != nil {
		return gate.Held{}, nil, fmt.Errorf("%s is damaged: %w", heldFile, err)
	}
	return h, raw, nil
}

// Notified reports whether the user got a notification about what is held.
func (s *Store) Notified() bool {
	raw, err := s.read(heldFile)
	if err != nil {
		return false
	}
	_, notified, err := decodeHeld(s.id, raw)
	return err == nil && notified
}

// MarkNotified records that the user got a notification about h. It does
// nothing if other changes are held by now.
func (s *Store) MarkNotified(h gate.Held) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	current, raw, err := s.Held()
	if err != nil || raw == nil || !current.Equal(h) {
		return err
	}
	return s.setHeld(h, true)
}

// MergeHeld saves what a session holds. before is what it held until now, and
// now is its state. What other sessions saved stays, see [gate.State.Merge].
// blocked means that the session holds something that blocks the server, and
// isNew that the user has not been notified about all of it yet. An error
// does not mean that nothing was saved.
func (s *Store) MergeHeld(before gate.Held, now gate.State, blocked, isNew bool) error {
	unlock, err := s.lock()
	if err == nil {
		defer unlock()
	} else if !blocked {
		return err
	}
	// Without the lock, a block is still worth more than what another session
	// could save at the same moment.

	// A review may have approved some of it since.
	if approved, _, err := s.Approved(); err == nil {
		now.Approved = approved
	}
	after := now.Held
	var damaged error
	if now.Held, _, damaged = s.Held(); damaged != nil && !blocked {
		return damaged
	}
	now.Held = now.Merge(before, after)
	notified := !isNew && s.Notified()
	if err = s.setHeld(now.Held, notified); err == nil {
		return nil
	}
	if len(now.Held.Definitions) > 0 {
		// A flood of definitions must not cost the held tools.
		now.Held.Definitions = nil
		again := s.setHeld(now.Held, notified)
		if err = errors.Join(err, again); again == nil {
			return err
		}
	}
	if worst := now.Dangerous(); blocked && worst.Count() > 0 {
		// The server must not start again, even if the rest is lost.
		err = errors.Join(err, s.setHeld(worst, notified))
	}
	return err
}

// setHeld replaces the held changes. The caller has the lock.
func (s *Store) setHeld(h gate.Held, notified bool) error {
	if h.Count() == 0 {
		return s.remove(heldFile)
	}
	data, err := encodeHeld(s.id, h, notified)
	if err != nil {
		return err
	}
	return s.write(heldFile, data, nil)
}

// RawHeld returns the held changes without checking them, or nil if there are
// none.
func (s *Store) RawHeld() ([]byte, error) { return s.raw(heldFile) }

// DropHeld deletes the held changes if the file still holds what was
// reviewed. It reports whether it did.
func (s *Store) DropHeld(reviewed []byte) (bool, error) {
	unlock, err := s.lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	current, err := s.read(heldFile)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.Equal(current, reviewed) {
		// A notification recorded meanwhile is no change.
		now, _, err1 := decodeHeld(s.id, current)
		then, _, err2 := decodeHeld(s.id, reviewed)
		if err1 != nil || err2 != nil || !now.Equal(then) {
			return false, nil
		}
	}
	return true, s.remove(heldFile)
}

func encodeHeld(id string, h gate.Held, notified bool) ([]byte, error) {
	doc := heldDocument{FormatVersion: heldFormat, Server: id, Tools: []heldTool{}, Notified: notified}
	for _, t := range h.Tools {
		doc.Tools = append(doc.Tools, heldTool{t.Name, t.Fingerprint, t.Definition})
	}
	if h.Instructions != nil {
		if doc.Instructions = h.Instructions.Text; doc.Instructions == nil {
			doc.Instructions = jsontext.Value("null")
		}
	}
	doc.Definitions = encodeDefinitions(h.Definitions)
	// Not indented: that could make a change too large to save, and then a
	// blocked server would start again.
	return display.Marshal(doc, baseline.MaxBytes)
}

func decodeHeld(id string, data []byte) (h gate.Held, notified bool, err error) {
	none := gate.Held{}
	if err := catalog.CheckDepth(data, maxFileDepth); err != nil {
		return none, false, err
	}
	var doc heldDocument
	if err := jsonv2.Unmarshal(data, &doc, jsonv2.RejectUnknownMembers(true)); err != nil {
		return none, false, err
	}
	if doc.FormatVersion != heldFormat || doc.Server != id {
		return none, false, errors.New("it has another format or belongs to another server")
	}
	definitions := make([]jsontext.Value, len(doc.Tools))
	for i, t := range doc.Tools {
		definitions[i] = t.Definition
	}
	c, err := catalog.New(definitions)
	if err != nil {
		return none, false, err
	}
	for _, t := range c.Tools {
		if !slices.ContainsFunc(doc.Tools, func(r heldTool) bool { return r.Name == t.Name && r.Fingerprint == t.Fingerprint }) {
			return none, false, fmt.Errorf("the record of tool %q does not match its definition", t.Name)
		}
	}
	h = gate.Held{Tools: c.Tools}
	if h.Definitions, err = decodeDefinitions(doc.Definitions); err != nil {
		return none, false, err
	}
	if doc.Instructions != nil {
		text, err := catalog.ReadInstructions(doc.Instructions)
		if err != nil {
			return none, false, err
		}
		h.Instructions = &gate.Instructions{Text: text}
	}
	return h, doc.Notified, nil
}

type foundDocument struct {
	FormatVersion int               `json:"formatVersion"`
	Server        string            `json:"server"`
	Definitions   []foundDefinition `json:"definitions"`
}

type foundDefinition struct {
	Via        string         `json:"via"`
	Server     string         `json:"server,omitzero"`
	Name       string         `json:"name"`
	Definition jsontext.Value `json:"definition"`
	Reviewed   bool           `json:"reviewed"`
}

// Found returns the definitions that were recorded from results. A missing
// file means that there are none.
func (s *Store) Found() ([]gate.Definition, error) {
	raw, err := s.rawFound()
	if err != nil {
		return nil, err
	}
	found, err := decodeFound(s.id, raw)
	if err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", foundFile, err)
	}
	return found, nil
}

// rawFound returns the file as it is, or nil if there is none.
func (s *Store) rawFound() ([]byte, error) { return s.raw(foundFile) }

// Record adds the definitions that are not recorded yet, and returns all that
// are. It never changes one, so another version stays out.
func (s *Store) Record(seen []gate.Definition) ([]gate.Definition, error) {
	return s.changeFound(func(found []gate.Definition) ([]gate.Definition, error) {
		return gate.Record(found, seen), nil
	})
}

// ApproveFound records definitions as reviewed. base is what was recorded when
// the review was shown. It returns ErrChanged if that is no longer so for one
// of them.
func (s *Store) ApproveFound(base, approved []gate.Definition) error {
	_, err := s.changeFound(func(found []gate.Definition) ([]gate.Definition, error) {
		reviewed := slices.Clone(approved)
		for i, d := range reviewed {
			was, is := gate.Lookup(base, d), gate.Lookup(found, d)
			if (was == nil) != (is == nil) || was != nil && !was.Equal(*is) {
				return nil, ErrChanged
			}
			reviewed[i].Reviewed = true
		}
		return gate.Put(found, reviewed...), nil
	})
	return err
}

// ClearFound forgets what was recorded from results.
func (s *Store) ClearFound() error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return s.remove(foundFile)
}

func (s *Store) changeFound(change func([]gate.Definition) ([]gate.Definition, error)) ([]gate.Definition, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	found, err := s.Found()
	if err != nil {
		return nil, err
	}
	if found, err = change(found); err != nil {
		return nil, err
	}
	data, err := display.Marshal(foundDocument{foundFormat, s.id, encodeDefinitions(found)}, baseline.MaxBytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w; mcpstet guard on %s starts it over", foundFile, err, s.id)
	}
	return found, s.write(foundFile, data, nil)
}

// lock lets one program at a time change found.json and held.json. It also
// removes what a killed program left of found.json, but not of held.json,
// which can be written without the lock.
func (s *Store) lock() (unlock func() error, err error) {
	var f *os.File
	for range 10 {
		// When several programs create the file at once, macOS can answer that
		// it does not exist.
		if f, err = s.root.OpenFile(lockFile, os.O_CREATE|os.O_RDWR, 0o600); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	if err := files.Lock(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("%w; try again", err)
	}
	left, _ := fs.Glob(s.root.FS(), foundFile+".*.tmp")
	for _, name := range left {
		s.root.Remove(name)
	}
	return f.Close, nil
}

func encodeDefinitions(list []gate.Definition) []foundDefinition {
	if len(list) == 0 {
		return nil
	}
	out := make([]foundDefinition, len(list))
	for i, d := range list {
		out[i] = foundDefinition{d.Via, d.Server, d.Name, d.Content, d.Reviewed}
	}
	return out
}

func decodeFound(id string, data []byte) ([]gate.Definition, error) {
	if data == nil {
		return nil, nil
	}
	if err := catalog.CheckDepth(data, maxFileDepth); err != nil {
		return nil, err
	}
	var doc foundDocument
	if err := jsonv2.Unmarshal(data, &doc, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if doc.FormatVersion != foundFormat || doc.Server != id {
		return nil, errors.New("it has another format or belongs to another server")
	}
	return decodeDefinitions(doc.Definitions)
}

func decodeDefinitions(records []foundDefinition) ([]gate.Definition, error) {
	var list []gate.Definition
	for _, r := range records {
		d, err := gate.NewDefinition(r.Via, r.Server, r.Definition)
		if err != nil {
			return nil, err
		}
		if d.Name != r.Name {
			return nil, fmt.Errorf("the record of definition %q does not match it", r.Name)
		}
		d.Reviewed = r.Reviewed
		list = append(list, d)
	}
	slices.SortFunc(list, gate.Definition.Compare)
	for i := 1; i < len(list); i++ {
		if list[i].Compare(list[i-1]) == 0 {
			return nil, fmt.Errorf("definition %q is there twice", list[i].Name)
		}
	}
	return list, nil
}

// raw returns a file as it is, or nil if there is none.
func (s *Store) raw(name string) ([]byte, error) {
	raw, err := s.read(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

func (s *Store) remove(name string) error {
	err := files.Retry(func() error { return s.root.Remove(name) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) read(name string) ([]byte, error) {
	f, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, baseline.MaxBytes+1))
	if err == nil && len(data) > baseline.MaxBytes {
		err = fmt.Errorf("%s is larger than %d MiB", name, baseline.MaxBytes>>20)
	}
	return data, err
}

// write replaces a file in one step, so a reader never sees half of it.
// check, if any, runs right before.
func (s *Store) write(name string, data []byte, check func() error) error {
	temporary := name + "." + rand.Text() + ".tmp"
	f, err := s.root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = files.Retry(func() error {
			if check != nil {
				if err := check(); err != nil {
					return err
				}
			}
			return s.root.Rename(temporary, name)
		})
	}
	if err != nil {
		s.root.Remove(temporary)
	}
	return err
}

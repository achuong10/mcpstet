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
	"strings"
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

// errUnlocked means that another program can still replace what was saved.
var errUnlocked = errors.New("saved without a lock")

// errReplaced means that another program saved held changes at the same moment.
var errReplaced = errors.New("another session saved at the same time")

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
	FormatVersion int    `json:"formatVersion"`
	Server        string `json:"server"`
	// ServerVersion is what the server said its version is when it last sent
	// something that is held.
	ServerVersion string         `json:"serverVersion,omitzero"`
	Tools         []heldTool     `json:"tools"`
	Instructions  jsontext.Value `json:"instructions,omitzero"`
	// InstructionsSince is the time that the other items have in since.
	InstructionsSince time.Time `json:"instructionsSince,omitzero"`
	// Definitions were found in results. Reviewed is always false.
	Definitions []heldDefinition `json:"definitions,omitzero"`
	// Notified is when the user last got a notification about this server.
	Notified time.Time `json:"notified,omitzero"`
}

type heldTool struct {
	Name        string         `json:"name"`
	Fingerprint string         `json:"fingerprint"`
	Definition  jsontext.Value `json:"definition"`
	Since       time.Time      `json:"since,omitzero"`
}

type heldDefinition struct {
	foundDefinition `json:",inline"`
	Since           time.Time `json:"since,omitzero"`
}

// times says when things happened to what is held, and in which version.
type times struct {
	// version is what the server said its version is, or "".
	version string
	// since is when each item was first seen with exactly this content.
	since map[string]time.Time
	// notified is when the user last got a notification, or zero.
	notified time.Time
}

// first is when an item was first seen. One without a time, or with one in the
// future, counts as first seen now.
func (t times) first(key string, now time.Time) time.Time {
	if at, ok := t.since[key]; ok && !at.IsZero() && !at.After(now) {
		return at
	}
	return now
}

// Keys for times.since.
func toolKey(t catalog.Tool) string { return "tool " + t.Name + "\x00" + t.Fingerprint }

func instructionsKey(i *gate.Instructions) string { return "instructions " + string(i.Text) }

func definitionKey(d gate.Definition) string {
	return "definition " + strings.Join([]string{d.Via, d.Server, d.Name, string(d.Content)}, "\x00")
}

// Held returns what waits for a review and its raw file. A missing file means
// that nothing does.
func (s *Store) Held() (gate.Held, []byte, error) {
	h, _, raw, err := s.saved()
	return h, raw, err
}

// saved is Held with the times. After an error there are none.
func (s *Store) saved() (gate.Held, times, []byte, error) {
	raw, err := s.read(heldFile)
	if errors.Is(err, fs.ErrNotExist) {
		return gate.Held{}, times{}, nil, nil
	}
	if err != nil {
		return gate.Held{}, times{}, nil, err
	}
	h, t, err := decodeHeld(s.id, raw)
	if err != nil {
		return gate.Held{}, times{}, nil, fmt.Errorf("%s is damaged: %w", heldFile, err)
	}
	if t.notified.After(time.Now()) {
		t.notified = time.Time{}
	}
	return h, t, raw, nil
}

// Unannounced counts the frozen items that the user has not been notified about,
// and says how long to wait before one may be sent.
func (s *Store) Unannounced(frozen gate.Held, now time.Time) (count int, wait time.Duration) {
	// If the file cannot be read, nobody knows, so the user hears about it.
	_, t, _, _ := s.saved()
	unknown := func(key string) {
		if t.first(key, now).After(t.notified) {
			count++
		}
	}
	for _, tool := range frozen.Tools {
		unknown(toolKey(tool))
	}
	if frozen.Instructions != nil {
		unknown(instructionsKey(frozen.Instructions))
	}
	return count, max(0, t.notified.Add(notifyEvery).Sub(now))
}

// MarkNotified records that the user got a notification about all that was
// frozen at a time.
func (s *Store) MarkNotified(at time.Time) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	h, t, _, err := s.saved()
	if err != nil {
		return err
	}
	t.notified = at
	return s.setHeld(h, t, at)
}

// MergeHeld saves what a session holds. before is what it held until now, and
// now is its state. What other sessions saved stays, see [gate.State.Merge].
// version is what its server says its version is, or nil if that server sent
// nothing that is held, and then the version that is saved stays. After an error
// it has to be called again, although some of it may be saved. It returns what
// was saved, or nil if nothing was.
func (s *Store) MergeHeld(before gate.Held, now gate.State, version *string) (*gate.Held, error) {
	unlock, unlocked := s.lock()
	if unlocked == nil {
		defer unlock()
	} else {
		unlocked = fmt.Errorf("%w: %w", errUnlocked, unlocked)
	}
	// A review may have approved some of it since.
	if approved, _, err := s.Approved(); err == nil {
		now.Approved = approved
	}
	// Without the lock, a tool that is frozen now is still worth more than what
	// another session could save at the same moment. That one may still replace
	// it, so this is an error too.
	froze := now.Froze(before)
	if unlocked != nil && !froze {
		return nil, unlocked
	}
	after := now.Held
	read, _ := s.root.Stat(heldFile)
	var unchanged func() error
	if unlocked != nil {
		unchanged = s.onlyIf(read)
	}
	saved, t, _, damaged := s.saved()
	if damaged != nil && !froze {
		return nil, damaged
	}
	if version != nil {
		t.version = *version
	}
	now.Held = saved
	now.Held = now.Merge(before, after)
	at := time.Now()
	err := s.replaceHeld(now.Held, t, at, unchanged)
	if err == nil {
		return &now.Held, unlocked
	}
	if errors.Is(err, errReplaced) {
		return nil, errors.Join(unlocked, err)
	}
	if len(now.Held.Definitions) > 0 {
		// A flood of definitions must not cost the held tools.
		now.Held.Definitions = nil
		again := s.replaceHeld(now.Held, t, at, unchanged)
		if err = errors.Join(err, unlocked, again); again == nil {
			return &now.Held, err
		}
	}
	frozen, again := s.saveFrozen(now, t, at, unchanged)
	return frozen, errors.Join(err, unlocked, again)
}

// onlyIf returns a check that held.json is still the file that was read.
func (s *Store) onlyIf(read fs.FileInfo) func() error {
	return func() error {
		if now, _ := s.root.Stat(heldFile); !sameVersion(now, read) {
			return errReplaced
		}
		return nil
	}
}

// saveFrozen saves as much as fits of what is frozen, when all that is held is
// too large. Tools that are approved come first, because calls to them would
// work again.
func (s *Store) saveFrozen(now gate.State, t times, at time.Time, check func() error) (*gate.Held, error) {
	h := now.Dangerous()
	if h.Count() == 0 {
		return nil, nil
	}
	err := s.replaceHeld(h, t, at, check)
	if err == nil {
		return &h, nil
	}
	h.Instructions = nil
	h.Tools = slices.DeleteFunc(h.Tools, func(t catalog.Tool) bool {
		_, changed := now.Waits(t.Name)
		return !changed
	})
	slices.SortStableFunc(h.Tools, func(a, b catalog.Tool) int { return len(a.Definition) - len(b.Definition) })
	for ; len(h.Tools) > 0; h.Tools = h.Tools[:len(h.Tools)/2] {
		if err = s.replaceHeld(h, t, at, check); err == nil {
			return &h, nil
		}
	}
	return nil, err
}

// setHeld replaces the held changes. t is what is known about their times, and
// now is the time of the others. The caller has the lock.
func (s *Store) setHeld(h gate.Held, t times, now time.Time) error {
	return s.replaceHeld(h, t, now, nil)
}

// replaceHeld is setHeld with a last check before the file is replaced.
func (s *Store) replaceHeld(h gate.Held, t times, now time.Time, check func() error) error {
	// With nothing held, the file only keeps the next notification from coming
	// too soon.
	if h.Count() == 0 && now.Sub(t.notified) >= notifyEvery {
		return s.remove(heldFile)
	}
	data, err := encodeHeld(s.id, h, t, now)
	if err != nil {
		return err
	}
	return s.write(heldFile, data, check)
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
	left, t, err := decodeHeld(s.id, current)
	if !bytes.Equal(current, reviewed) {
		// A notification recorded meanwhile is no change.
		then, _, err2 := decodeHeld(s.id, reviewed)
		if err != nil || left.Count() > 0 && (err2 != nil || !left.Equal(then)) {
			return false, nil
		}
	}
	return true, s.setHeld(gate.Held{}, times{notified: t.notified}, time.Now())
}

// Settle writes what a person approved when they decided about a part of the
// held changes, and takes that part out of them. The rest stays, with its
// times. reviewed is as for [Store.Approve], and c is all that is approved now.
// version is the one that the person was shown. It counts as approved once
// nothing else is held: until then, the rest has to be compared with the older
// one. All of it is one step under the lock, so that two reviews of one server
// cannot undo each other. err means that the approvals were not written. tidy
// means that they were, but that the held changes could not be brought up to
// date. left is what is still held.
func (s *Store) Settle(reviewed []byte, c *catalog.Catalog, version string) (left gate.Held, tidy, err error) {
	unlock, err := s.lock()
	if err != nil {
		return gate.Held{}, nil, err
	}
	defer unlock()
	left, t, tidy := s.undecided(c)
	approved := *c
	if tidy == nil && left.Count() == 0 {
		approved.Version = version
	}
	// A part that only has definitions from results can leave the approvals as
	// they are.
	if data, err := baseline.Encode(s.id, &approved); err != nil || !bytes.Equal(data, reviewed) {
		if err := s.Approve(reviewed, &approved); err != nil {
			return gate.Held{}, nil, err
		}
	}
	if tidy == nil {
		tidy = s.setHeld(left, t, time.Now())
	}
	return left, tidy, nil
}

// undecided returns what of the held changes still waits once a list is
// approved. The caller has the lock.
func (s *Store) undecided(approved *catalog.Catalog) (gate.Held, times, error) {
	held, t, _, err := s.saved()
	if err != nil {
		return gate.Held{}, t, err
	}
	found, err := s.Found()
	if err != nil {
		return gate.Held{}, t, err
	}
	var left gate.Held
	for _, part := range (gate.State{Approved: approved, Held: held, Found: found}).Parts() {
		left.Tools = append(left.Tools, part.Tools...)
		left.Definitions = append(left.Definitions, part.Definitions...)
		if part.Instructions != nil {
			left.Instructions = part.Instructions
		}
	}
	slices.SortFunc(left.Tools, func(a, b catalog.Tool) int { return strings.Compare(a.Name, b.Name) })
	return left, t, nil
}

// HeldVersion is what the server said its version is when it last sent
// something that is held, or "" if that is not known or nothing is held.
func (s *Store) HeldVersion() string {
	_, t, _, _ := s.saved()
	return t.version
}

// Since is when the oldest of the held changes was first seen, or zero if
// nothing is held.
func (s *Store) Since() time.Time {
	held, t, _, err := s.saved()
	if err != nil {
		return time.Time{}
	}
	now := time.Now()
	var keys []string
	for _, tool := range held.Tools {
		keys = append(keys, toolKey(tool))
	}
	if held.Instructions != nil {
		keys = append(keys, instructionsKey(held.Instructions))
	}
	for _, d := range held.Definitions {
		keys = append(keys, definitionKey(d))
	}
	var oldest time.Time
	for _, key := range keys {
		if at := t.first(key, now); oldest.IsZero() || at.Before(oldest) {
			oldest = at
		}
	}
	return oldest
}

func encodeHeld(id string, h gate.Held, at times, now time.Time) ([]byte, error) {
	doc := heldDocument{FormatVersion: heldFormat, Server: id, Tools: []heldTool{}, Notified: at.notified}
	if h.Count() > 0 {
		doc.ServerVersion = at.version
	}
	since := func(key string) time.Time { return at.first(key, now).UTC() }
	for _, t := range h.Tools {
		doc.Tools = append(doc.Tools, heldTool{t.Name, t.Fingerprint, t.Definition, since(toolKey(t))})
	}
	if h.Instructions != nil {
		if doc.Instructions = h.Instructions.Text; doc.Instructions == nil {
			doc.Instructions = jsontext.Value("null")
		}
		doc.InstructionsSince = since(instructionsKey(h.Instructions))
	}
	for i, d := range encodeDefinitions(h.Definitions) {
		doc.Definitions = append(doc.Definitions, heldDefinition{d, since(definitionKey(h.Definitions[i]))})
	}
	// Not indented: that could make a change too large to save, and then a
	// frozen tool could be called again.
	return display.Marshal(doc, baseline.MaxBytes)
}

func decodeHeld(id string, data []byte) (gate.Held, times, error) {
	h, t := gate.Held{}, times{}
	if err := catalog.CheckDepth(data, maxFileDepth); err != nil {
		return h, t, err
	}
	var doc heldDocument
	if err := jsonv2.Unmarshal(data, &doc, jsonv2.RejectUnknownMembers(true)); err != nil {
		return h, t, err
	}
	if doc.FormatVersion != heldFormat || doc.Server != id {
		return h, t, errors.New("it has another format or belongs to another server")
	}
	t = times{version: catalog.AllowedVersion(doc.ServerVersion), since: map[string]time.Time{}, notified: doc.Notified}
	definitions := make([]jsontext.Value, len(doc.Tools))
	for i, r := range doc.Tools {
		definitions[i] = r.Definition
	}
	c, err := catalog.New(definitions)
	if err != nil {
		return h, t, err
	}
	for _, tool := range c.Tools {
		i := slices.IndexFunc(doc.Tools, func(r heldTool) bool { return r.Name == tool.Name && r.Fingerprint == tool.Fingerprint })
		if i < 0 {
			return h, t, fmt.Errorf("the record of tool %q does not match its definition", tool.Name)
		}
		t.since[toolKey(tool)] = doc.Tools[i].Since
	}
	records := make([]foundDefinition, len(doc.Definitions))
	for i, d := range doc.Definitions {
		records[i] = d.foundDefinition
	}
	found, err := decodeDefinitions(records)
	if err != nil {
		return h, t, err
	}
	for _, d := range doc.Definitions {
		t.since[definitionKey(*gate.Lookup(found, gate.Definition{Via: d.Via, Server: d.Server, Name: d.Name}))] = d.Since
	}
	if doc.Instructions != nil {
		text, err := catalog.ReadInstructions(doc.Instructions)
		if err != nil {
			return h, t, err
		}
		h.Instructions = &gate.Instructions{Text: text}
		t.since[instructionsKey(h.Instructions)] = doc.InstructionsSince
	}
	h.Tools, h.Definitions = c.Tools, found
	return h, t, nil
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

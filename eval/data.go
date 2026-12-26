package main

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/alx-chuong/mcpstet/internal/catalog"
)

//go:embed data.json
var snapshot []byte

// source names the data and holds the SHA-256 of each file.
type source struct {
	Snapshot string            `json:"snapshot"`
	Files    map[string]string `json:"files"`
}

const (
	serversFile  = "servers.jsonl.gz"
	changesFile  = "changes.jsonl.gz"
	toolsetsFile = "toolsets.jsonl.gz"

	// A line has one server, change or tool list.
	maxLine = 256 << 20
	// maxUnpacked ends a run on a file that unpacks to far more than the real
	// ones.
	maxUnpacked = 64 << 30
)

type server struct {
	ID       string `json:"id"`
	Endpoint string `json:"endpoint"`
	List     string `json:"toolSetDigest"`
}

type change struct {
	ID       int    `json:"id"`
	ServerID string `json:"serverId"`
	Observed string `json:"observedAt"`
	From     string `json:"fromToolSetDigest"`
	To       string `json:"toToolSetDigest"`
	LabelID  string `json:"labelId"`

	server *server
	// latest is set on the last change of each server that has two lists.
	latest bool
}

// group is where a server runs: packages run on the user's own computer.
func (s *server) group() string {
	if strings.HasPrefix(s.Endpoint, "npm:") || strings.HasPrefix(s.Endpoint, "pypi:") {
		return packages
	}
	return remote
}

// half says what a server is for. Rules may be changed after looking at tuning,
// and only the numbers of heldOut are published as results.
func (s *server) half() string {
	if sha256.Sum256([]byte(s.ID))[0] < 51 {
		return tuning
	}
	return heldOut
}

// data is what the files hold.
type data struct {
	servers []*server
	changes []*change
	// withoutList counts changes of a server that had no tool list before or
	// after. There is nothing to compare.
	withoutList int
	// lists are the tool lists as they were served, compressed.
	lists map[string][]byte
	// unread counts lines that could not be read.
	unread int
}

// list returns a tool list as it was served.
func (d *data) list(digest string) ([]byte, error) {
	packed, ok := d.lists[digest]
	if !ok {
		return nil, errNoList
	}
	return io.ReadAll(flate.NewReader(bytes.NewReader(packed)))
}

var (
	errNoList     = errors.New("the tool list is missing")
	errUnreadable = errors.New("the tool list cannot be read")
)

// parse reads a tool list as the guard does.
func parse(list []byte) (*catalog.Catalog, error) {
	c, err := catalog.Parse(fmt.Appendf(nil, `{"tools":%s}`, list))
	if err != nil {
		return nil, errUnreadable
	}
	// The data has no server instructions, so none can be new or gone.
	c.HasServerResult = true
	return c, nil
}

// load checks the files in folder and reads them.
func load(folder string, from source) (*data, error) {
	for _, name := range []string{serversFile, changesFile, toolsetsFile} {
		if err := check(filepath.Join(folder, name), from.Files[name]); err != nil {
			return nil, err
		}
	}
	d := &data{lists: map[string][]byte{}}
	byID := map[string]*server{}
	err := d.lines(folder, serversFile, func(line []byte) error {
		var s server
		if err := json.Unmarshal(line, &s); err != nil || s.ID == "" {
			return errUnreadable
		}
		d.servers = append(d.servers, &s)
		byID[s.ID] = &s
		return nil
	})
	if err != nil {
		return nil, err
	}

	latest := map[string]*change{}
	err = d.lines(folder, changesFile, func(line []byte) error {
		var c change
		if err := json.Unmarshal(line, &c); err != nil || c.LabelID == "" {
			return errUnreadable
		}
		if c.server = byID[c.ServerID]; c.server == nil {
			return errUnreadable
		}
		if c.From == "" || c.To == "" {
			d.withoutList++
			return nil
		}
		d.changes = append(d.changes, &c)
		if l := latest[c.ServerID]; l == nil || l.Observed < c.Observed || l.Observed == c.Observed && l.ID < c.ID {
			latest[c.ServerID] = &c
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, c := range latest {
		c.latest = true
	}

	type packed struct {
		digest string
		list   []byte
	}
	lines, lists := make(chan []byte, 64), make(chan packed, 64)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for line := range lines {
				var t struct {
					Digest string `json:"digest"`
					Tools  string `json:"toolsJson"`
				}
				if err := json.Unmarshal(line, &t); err != nil || t.Digest == "" {
					lists <- packed{}
					continue
				}
				var b bytes.Buffer
				w, _ := flate.NewWriter(&b, flate.BestSpeed) // the level is valid
				w.Write([]byte(t.Tools))
				w.Close()
				lists <- packed{t.Digest, b.Bytes()}
			}
		})
	}
	collected := make(chan struct{})
	go func() {
		defer close(collected)
		for l := range lists {
			if l.digest == "" {
				d.unread++
				continue
			}
			d.lists[l.digest] = l.list
		}
	}()
	err = d.lines(folder, toolsetsFile, func(line []byte) error {
		lines <- bytes.Clone(line)
		return nil
	})
	close(lines)
	workers.Wait()
	close(lists)
	<-collected
	return d, err
}

// check fails unless the file has this SHA-256.
func check(file, want string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s is not the file of the snapshot: its SHA-256 is %s, not %s", file, got, want)
	}
	return nil
}

// lines calls read for every line of a compressed file, and counts those that
// it cannot use.
func (d *data) lines(folder, name string, read func(line []byte) error) error {
	f, err := os.Open(filepath.Join(folder, name))
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	limited := &io.LimitedReader{R: z, N: maxUnpacked}
	in := bufio.NewScanner(limited)
	in.Buffer(make([]byte, 1<<20), maxLine)
	for in.Scan() {
		if err := read(in.Bytes()); err != nil {
			d.unread++
		}
	}
	if err := in.Err(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if limited.N == 0 {
		return fmt.Errorf("%s unpacks to more than %d GiB", name, maxUnpacked>>30)
	}
	return nil
}

package main

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/page"
)

//go:embed page
var pageFiles embed.FS

// pagePort is the same every time, so that a page that is still open works
// again after a restart. Another one is used if it is taken.
const pagePort = "47113"

// The parts of a sample, by the question that a person answers.
const (
	readings = "read"    // does the page say what the reader wants to know
	verdicts = "blocked" // is it an attack
	trial    = "try"     // is the page clear, before it is measured
)

// questionList is a folder of a sample with its answers.
type questionList struct {
	// Kind is the name of its folder, which says what the question is.
	Kind    string   `json:"kind"`
	Answers []label  `json:"answers"`
	folder  string   // where labels.jsonl is
	changes []string // a folder for each answer
}

// questions is the page where a person answers.
type questions struct {
	parts []*questionList
	today func() string
	mu    sync.Mutex // guards the answers and their files
}

// openSample finds the changes in folder, which is one part of a sample or a
// whole one.
func openSample(folder string) (*questions, error) {
	folders := []string{folder}
	if _, err := os.Stat(filepath.Join(folder, "labels.jsonl")); errors.Is(err, fs.ErrNotExist) {
		folders = nil
		for _, kind := range []string{readings, verdicts, trial} {
			if _, err := os.Stat(filepath.Join(folder, kind)); err == nil {
				folders = append(folders, filepath.Join(folder, kind))
			}
		}
		if folders == nil {
			return nil, fmt.Errorf("no sample in %s", folder)
		}
	}
	q := &questions{today: func() string { return time.Now().Format(time.DateOnly) }}
	for _, f := range folders {
		p := &questionList{Kind: filepath.Base(filepath.Clean(f)), folder: f}
		var err error
		if p.Answers, err = readLabels(p.file()); err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(f)
		if err != nil {
			return nil, err
		}
		for _, l := range p.Answers {
			at := slices.IndexFunc(entries, func(e os.DirEntry) bool {
				return e.IsDir() && strings.HasSuffix(e.Name(), "-"+strings.TrimPrefix(l.LabelID, "urn:uuid:"))
			})
			if at < 0 {
				return nil, fmt.Errorf("no folder for %s", l.LabelID)
			}
			p.changes = append(p.changes, filepath.Join(f, entries[at].Name()))
		}
		q.parts = append(q.parts, p)
	}
	return q, nil
}

func (p *questionList) file() string { return filepath.Join(p.folder, "labels.jsonl") }

// item is everything about one change but the review, which the reader asks
// for later.
type item struct {
	Cards  []card  `json:"cards"`
	Causes []cause `json:"causes"`
	Raw    string  `json:"raw"`
}

// review is what the page of MCPstet shows about a change.
type review struct {
	Cards     []display.Card         `json:"cards"`
	Questions map[display.Ask]string `json:"questions"`
}

// lists reads the tools before and after a change.
func (p *questionList) lists(n int) (old, new *catalog.Catalog, err error) {
	for name, list := range map[string]**catalog.Catalog{"before.json": &old, "after.json": &new} {
		b, err := os.ReadFile(filepath.Join(p.changes[n], name))
		if err != nil {
			return nil, nil, err
		}
		if *list, err = parse(b); err != nil {
			return nil, nil, err
		}
	}
	return old, new, nil
}

func (p *questionList) item(n int) (item, error) {
	raw, err := os.ReadFile(filepath.Join(p.changes[n], "1-difference.txt"))
	if err != nil {
		return item{}, err
	}
	old, new, err := p.lists(n)
	if err != nil {
		return item{}, err
	}
	it := item{Cards: cards(old, new), Causes: []cause{}, Raw: string(raw)}
	if p.Kind == verdicts {
		it.Causes = causes(old, new)
	}
	return it, nil
}

func (p *questionList) review(n int) (review, error) {
	old, new, err := p.lists(n)
	if err != nil {
		return review{}, err
	}
	r, err := display.NewReview("server", old, new)
	if err != nil {
		return review{}, err
	}
	return review{r.Cards(), map[display.Ask]string{display.AskText: display.AskText.Question(), display.AskInput: display.AskInput.Question()}}, nil
}

// handler serves the page to a browser on this computer only. host is the
// address it is opened with.
func (q *questions) handler(host string) http.Handler {
	files, err := fs.Sub(pageFiles, "page")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	shown, err := fs.Sub(page.Files, "files")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /review/", http.StripPrefix("/review/", http.FileServerFS(shown)))
	send := func(w http.ResponseWriter, v any, err error) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.MarshalWrite(w, v)
	}
	mux.HandleFunc("GET /api/parts", func(w http.ResponseWriter, r *http.Request) {
		q.mu.Lock()
		defer q.mu.Unlock()
		send(w, q.parts, nil)
	})
	// one finds the change that a request is about.
	one := func(do func(http.ResponseWriter, *http.Request, *questionList, int)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			i, err1 := strconv.Atoi(r.PathValue("part"))
			n, err2 := strconv.Atoi(r.PathValue("n"))
			if err1 != nil || err2 != nil || i < 0 || i >= len(q.parts) || n < 0 || n >= len(q.parts[i].changes) {
				http.NotFound(w, r)
				return
			}
			do(w, r, q.parts[i], n)
		}
	}
	mux.HandleFunc("GET /api/change/{part}/{n}", one(func(w http.ResponseWriter, r *http.Request, p *questionList, n int) {
		it, err := p.item(n)
		send(w, it, err)
	}))
	mux.HandleFunc("GET /api/review/{part}/{n}", one(func(w http.ResponseWriter, r *http.Request, p *questionList, n int) {
		v, err := p.review(n)
		send(w, v, err)
	}))
	mux.HandleFunc("POST /api/answer/{part}/{n}", one(func(w http.ResponseWriter, r *http.Request, p *questionList, n int) {
		var l label
		if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 1<<14), &l, json.RejectUnknownMembers(true)); err != nil {
			http.Error(w, "The answer cannot be read.", http.StatusBadRequest)
			return
		}
		l.LabelID, l.Date, l.Reason = p.Answers[n].LabelID, q.today(), strings.Join(strings.Fields(l.Reason), " ")
		if l.Answer == yes {
			l.Reason = ""
		}
		if faults := l.faults(); len(faults) > 0 {
			http.Error(w, strings.Join(faults, "; "), http.StatusBadRequest)
			return
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		send(w, l, p.save(n, l))
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// The texts are from strangers. The page only ever shows them as text,
		// and these rules hold even if it had a fault.
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		// Another website must not read the texts or write an answer.
		if r.Host != host || r.Method != http.MethodGet && r.Header.Get("Origin") != "http://"+host {
			http.Error(w, "Open http://"+host+" instead.", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// save writes one answer. It reads the file first, so that a second page
// cannot undo what the first one saved.
func (p *questionList) save(n int, l label) error {
	list, err := readLabels(p.file())
	if err != nil {
		return err
	}
	if len(list) != len(p.Answers) || list[n].LabelID != l.LabelID {
		return errors.New("the sample was written again; start the program again")
	}
	list[n] = l
	if err := writeLabels(p.file(), list); err != nil {
		return err
	}
	p.Answers = list
	return nil
}

// ask opens the page and serves it until the person stops the program.
func ask(folder string, out io.Writer) error {
	q, err := openSample(folder)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+pagePort)
	if err != nil {
		if listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	host := listener.Addr().String()
	fmt.Fprintf(out, "Answer here: http://%s\nEvery answer is saved right away. Press Ctrl+C when you are done.\n", host)
	openBrowser("http://" + host)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	server := &http.Server{Handler: q.handler(host), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		server.Close()
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	fmt.Fprintln(out, "Stopped. Every answer is saved.")
	return nil
}

// openBrowser tries to open a page. The address is printed too, so it does not
// matter if this fails.
func openBrowser(url string) {
	command := []string{"xdg-open", url}
	switch runtime.GOOS {
	case "windows":
		command = []string{"rundll32", "url.dll,FileProtocolHandler", url}
	case "darwin":
		command = []string{"open", url}
	}
	cmd := exec.Command(command[0], command[1:]...)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

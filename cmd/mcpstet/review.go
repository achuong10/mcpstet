package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/guard"
	"github.com/alx-chuong/mcpstet/internal/page"
	"github.com/alx-chuong/mcpstet/internal/risk"
)

// decision is what a person decides at once: one frozen item of a server, or
// the rest of what waits for it.
type decision struct {
	id, label string
	// part is what an approval approves. shown is the state it was taken from,
	// and rawApproved the approvals file of that state.
	part        gate.Held
	shown       gate.State
	rawApproved []byte
	// frozen means that the part is one frozen item.
	frozen bool
	// others means that the server has more parts than this one.
	others bool
	// says is what the server said its version is when it sent this.
	says    string
	review  display.Review
	about   page.About
	level   display.Level
	text    display.Sentence
	loaders []risk.Finding
	// since is when the oldest change of the server was first seen.
	since time.Time
	// passed means that the part is what only the AI check let through, and old
	// that it changed what was approved.
	passed, old bool
}

// key says which part of which server this is, whatever its content.
func (d decision) key() string {
	switch {
	case d.passed && d.old:
		return d.id + "\x00passed changed"
	case d.passed:
		return d.id + "\x00passed new"
	case !d.frozen:
		return d.id + "\x00rest"
	case d.part.Instructions != nil:
		return d.id + "\x00instructions"
	}
	return d.id + "\x00tool\x00" + d.part.Tools[0].Name
}

// row is the key in a form for the page.
func (d decision) row() string {
	sum := sha256.Sum256([]byte(d.key()))
	return hex.EncodeToString(sum[:16])
}

// version stands for exactly the content that the decision is about: the new
// versions, and the approved ones that they would replace.
func (d decision) version() string {
	h := sha256.New()
	put := func(parts ...[]byte) {
		for _, p := range parts {
			fmt.Fprintf(h, "%d:", len(p))
			h.Write(p)
		}
	}
	put([]byte(d.key()))
	for _, t := range d.part.Tools {
		was := ""
		if i := slices.IndexFunc(d.shown.Approved.Tools, func(a catalog.Tool) bool { return a.Name == t.Name }); i >= 0 {
			was = d.shown.Approved.Tools[i].Fingerprint
		}
		put([]byte("tool"), []byte(t.Name), []byte(t.Fingerprint), []byte(was))
	}
	if i := d.part.Instructions; i != nil {
		put([]byte("instructions"), i.Text, d.shown.Approved.Instructions)
	}
	for _, def := range d.part.Definitions {
		var was []byte
		if old := gate.Lookup(d.shown.Found, def); old != nil {
			was = old.Content
		}
		put([]byte("definition"), []byte(def.Via), []byte(def.Server), []byte(def.Name), def.Content, was)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fromStart says how to get out of files that cannot be read.
func fromStart(err error, label string) error {
	return failed(fmt.Errorf("%w; run mcpstet guard on %s to review it from the start", err, label))
}

// waiting returns what waits for one server, the frozen parts first.
func waiting(id, label string) ([]decision, error) {
	store, err := guard.Open(id)
	if err != nil {
		return nil, failed(err)
	}
	defer store.Close()
	held, err := store.Held()
	if err != nil {
		return nil, fromStart(err, label)
	}
	if held.Count() == 0 {
		return nil, nil
	}
	approved, rawApproved, err := store.Approved()
	if err != nil {
		return nil, fromStart(err, label)
	}
	recorded, err := store.Found()
	if err != nil {
		return nil, fromStart(err, label)
	}
	state := store.Passed(gate.State{Approved: approved, Held: held.Held, Found: recorded, Verdicts: gate.Verdicts{}})
	parts := state.Parts()
	if len(parts) == 0 {
		// A review that was interrupted approved all of it already.
		if _, err := store.DropHeld(held.Raw); err != nil {
			return nil, failed(err)
		}
		return nil, nil
	}
	since, says := held.Since(), held.Version()
	said := opinionsOf(id, state)
	about := page.About{Command: page.GuardReview, App: appName(appOf(id))}
	var out []decision
	for _, part := range parts {
		d := decision{id: id, label: label, part: part, shown: state, rawApproved: rawApproved, others: len(parts) > 1, says: says, about: about, since: since}
		sub := state
		sub.Held = part
		candidate, err := sub.Candidate()
		if err != nil {
			return nil, invalid(err)
		}
		candidate.Version = says
		d.frozen = sub.Dangerous().Count() > 0
		// Frozen only beside what passed the check, which the summary does not
		// compare with.
		plain := sub
		plain.Let, plain.LetInstructions = nil, nil
		promised := d.frozen && plain.Dangerous().Count() == 0
		d.loaders = newLoaders(sub)
		notes := partlyNote(d.loaders)
		switch {
		case d.frozen:
			notes = append(notes, display.FrozenNote(label))
		case d.others:
			notes = append(notes, display.Note{Text: "What is frozen in this server is not part of this. You decide about it on its own."})
		}
		if promised {
			notes = append(notes, display.Note{Text: "It is frozen because of a version that passed the AI check, which your AI had: beside that one, this one can be dangerous. You did not approve that version."})
		}
		stopped := said.StoppedAny(part)
		if stopped {
			notes = append(notes, display.Note{Text: "The AI check stopped this before. It waits until you decide, also if the check finds nothing now."})
		}
		d.review, err = display.Subject{
			Server: label, Approved: approved, List: candidate,
			Results: definitions(recorded, part.Definitions), Notes: notes, Held: true,
			Opinions: said.Answers, NoOpinion: said.Problem, Decides: decidesFor(id),
		}.Review()
		if err != nil {
			return nil, invalid(err)
		}
		s := about.Summary(d.review)
		d.level, d.text = s.Level, rowText(s)
		if says, ok := stoppedText(d.review); ok && decidesFor(id) && d.level == display.LevelLook {
			d.text = says
		}
		if stopped && d.level == display.LevelNone {
			d.level = display.LevelLook
			d.text.Text += ". The AI check stopped it before"
		}
		if promised && d.level != display.LevelHigh {
			d.level = display.LevelHigh
			d.text.Text += ". It is frozen beside the version that passed the AI check"
		}
		out = append(out, d)
	}
	return out, nil
}

// rowText is the one line that stands for a decision in the list. Its words are
// fixed, as in the summary.
func rowText(s display.Summary) display.Sentence {
	for _, risk := range s.Risks {
		if risk.Level == display.LevelHigh {
			return risk
		}
	}
	if len(s.Can) == 1 && s.More == 0 && !s.Nothing {
		return s.Can[0]
	}
	return display.Sentence{Text: strings.ToUpper(s.Title[:1]) + s.Title[1:]}
}

// reviewing is one run of guard review.
type reviewing struct {
	app
	// ids are all protected servers, and chosen the ones to review.
	ids, chosen []string
	code        int
	// failed has the servers whose problem was reported.
	failed map[string]bool
	// done says what happened in this run, by key and version of a decision.
	done  map[string]happened
	order []string
	// took says what happened to versions that were taken in this run.
	took map[string]page.Version
	// usesDone and offDone are rows about the AI check that were decided in
	// this run, and turnedOff the rows of what was turned off in it.
	usesDone, offDone []page.Checked
	turnedOff         map[string]bool
}

// happened is a decision that was made in this run, for the list.
type happened struct {
	decision
	text string
}

func (r *reviewing) labelOf(id string) string { return labelAmong(r.ids, id) }

// labelAmong is how a person names one of the servers: by its short name, unless
// another one has the same.
func labelAmong(ids []string, id string) string {
	if name := shortName(id); len(matching(ids, name)) == 1 {
		return name
	}
	return id
}

// load returns everything that waits, the most urgent first. A server that
// cannot be read is reported once.
func (r *reviewing) load() []decision {
	var all []decision
	for _, id := range r.chosen {
		label := r.labelOf(id)
		ds, err := waiting(id, label)
		if err != nil {
			if !r.failed[id] {
				r.failed[id] = true
				r.code = r.oneFailed(label, err, r.code)
			}
			continue
		}
		all = append(all, ds...)
	}
	slices.SortStableFunc(all, func(a, b decision) int { return urgency(a.level) - urgency(b.level) })
	return all
}

func urgency(l display.Level) int {
	return slices.Index([]display.Level{display.LevelHigh, display.LevelLook, display.LevelNone}, l)
}

// again returns the decision as it is now, or false if it is gone or cannot
// be read, which it reports.
func (r *reviewing) again(d decision) (decision, bool) {
	read := waiting
	if d.passed {
		read = passedOf
	}
	ds, err := read(d.id, d.label)
	if err != nil {
		if !r.failed[d.id] {
			r.failed[d.id] = true
			r.code = r.oneFailed(d.label, err, r.code)
		}
		return d, false
	}
	i := slices.IndexFunc(ds, func(now decision) bool { return now.key() == d.key() })
	if i < 0 {
		return d, false
	}
	return ds[i], true
}

func (a app) guardReview(in guardInput) (int, error) {
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}
	ids, err := guard.IDs()
	if err != nil {
		return 0, failed(err)
	}
	chosen := ids
	if len(in.servers) == 1 {
		name := in.servers[0]
		if chosen = matching(ids, name); len(chosen) == 0 {
			return 0, invalid(fmt.Errorf("no server %q is protected; run mcpstet guard status", name))
		}
		if len(chosen) > 1 {
			return 0, invalid(fmt.Errorf("%d servers are named %s; use one of these instead: %s", len(chosen), name, strings.Join(chosen, ", ")))
		}
	}
	r := &reviewing{app: a, ids: ids, chosen: chosen, failed: map[string]bool{}, done: map[string]happened{}, took: map[string]page.Version{}, turnedOff: map[string]bool{}}
	if in.seen {
		id := chosen[0]
		found, err := a.reviewSeen(id, r.labelOf(id), page.About{Command: page.GuardSeen, App: appName(appOf(id)), Number: 1, Of: 1})
		if err != nil {
			r.code = a.oneFailed(r.labelOf(id), err, r.code)
		}
		if over(err) {
			a.tab.stopped()
		}
		if !found && r.code == exitOK {
			a.say("Every tool seen in its results is reviewed.\n")
		}
		return r.code, nil
	}

	ds := r.load()
	checked := r.checkedNow()
	if len(ds) == 0 && r.code == exitOK && (len(checked.uses)+len(checked.off) > 0 || len(in.servers) == 0 && len(r.versions()) > 0) {
		if a.tab == nil || a.tab.start == nil || r.onList(ds) {
			a.sayList(r.list(ds))
		}
		return r.code, nil
	}
	if len(ds) == 0 {
		if r.code == exitOK {
			a.say("Nothing is waiting for a review.\n")
		}
		return r.code, nil
	}
	// One server, or one decision, needs no list. A version that waits needs
	// nobody, so it adds none.
	if len(in.servers) == 0 && len(ds) > 1 {
		if a.tab != nil && a.tab.start != nil {
			if here := r.onList(ds); !here {
				return r.code, nil
			}
			ds = slices.DeleteFunc(r.load(), func(d decision) bool { return r.done[d.key()+d.version()].text != "" })
		} else {
			a.sayList(r.list(ds))
		}
	}
	r.inTurn(ds)
	return r.code, nil
}

// inTurn asks about the decisions one after the other.
func (r *reviewing) inTurn(ds []decision) {
	for i, d := range ds {
		// What was decided before can have changed its approvals.
		d, ok := r.again(d)
		if !ok {
			continue
		}
		d.about.Number, d.about.Of = i+1, len(ds)
		err := r.decide(d)
		if err != nil {
			r.code = r.oneFailed(d.label, err, r.code)
		}
		if over(err) {
			r.tab.stopped()
			return
		}
	}
}

// list puts what waits into the groups of the list. What was decided in this
// run stays there, with what happened.
func (r *reviewing) list(ds []decision) page.List {
	var l page.List
	frozen, instructions, since := 0, false, time.Time{}
	rows := map[display.Level][]page.Row{}
	now := map[string]bool{}
	for _, d := range ds {
		if d.frozen {
			frozen++
			instructions = instructions || d.part.Instructions != nil
		}
		if !d.since.IsZero() && (since.IsZero() || d.since.Before(since)) {
			since = d.since
		}
		at := d.key() + d.version()
		now[at] = true
		rows[d.level] = append(rows[d.level], page.NewRow(d.row(), d.label, d.text, d.version(), r.done[at].text))
	}
	for _, at := range r.order {
		if o := r.done[at]; !now[at] {
			rows[o.level] = append(rows[o.level], page.NewRow(o.row(), o.label, o.text0(), o.version(), o.text))
		}
	}
	l.Versions = r.versions()
	checked := r.checkedNow()
	l.Uses, l.Off = checked.uses, checked.off
	switch {
	case len(rows) == 0:
		l.Title = "Nothing needs you."
	case frozen == 0:
		l.Title = "Nothing is frozen. These changes can wait."
	case instructions:
		l.Title = plural(frozen, "change") + are(frozen) + "frozen."
	default:
		l.Title = plural(frozen, "tool") + are(frozen) + "frozen."
	}
	if frozen > 0 && frozen < len(ds) {
		l.Title += " The rest can wait."
	}
	l.Lead = "Your AI keeps the tools that you approved."
	if !since.IsZero() {
		day := "2 January"
		if since.Year() != time.Now().Year() {
			day += " 2006"
		}
		l.Lead = "Since " + since.Local().Format(day) + ". " + l.Lead
	}
	for _, level := range []display.Level{display.LevelHigh, display.LevelLook, display.LevelNone} {
		if len(rows[level]) > 0 {
			// What was decided keeps its place.
			slices.SortStableFunc(rows[level], func(a, b page.Row) int { return strings.Compare(a.Server, b.Server) })
			l.Groups = append(l.Groups, page.Group{Level: level, Rows: rows[level]})
		}
	}
	return l
}

func (o happened) text0() display.Sentence { return o.decision.text }

// versions are the new versions of the servers that wait, or that did not have
// to. What was taken in this run stays, with what happened.
func (r *reviewing) versions() []page.Version {
	var out []page.Version
	for _, s := range protectedHere() {
		v := newVersionsOf(s)
		if !v.waits || !slices.Contains(r.chosen, s.ID) {
			continue
		}
		row := page.Version{ID: versionRow(s.ID, "waits"), Server: r.labelOf(s.ID)}
		if w, ok := v.tooYoung(); ok {
			row.Name, row.Text = waits(w)
			row.Waits, row.Version = true, releaseRow(s.ID, w)
			out = append(out, row)
		} else if took, ok := r.took[row.ID]; ok {
			out = append(out, took)
		}
		if f, ok := v.releases.Skipped(time.Now()); ok {
			row.ID, row.Waits, row.Version = versionRow(s.ID, "fix"), false, ""
			row.Name, row.Text = f.Version, skipped
			out = append(out, row)
		}
	}
	return out
}

func releaseRow(id string, w guard.Waiting) string {
	return versionRow(id, w.Package, w.Version, w.Released.String())
}

// versionRow stands for a row, or for one release in it.
func versionRow(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// take lets a version run that the person was shown.
func (r *reviewing) take(row page.Version) {
	servers := protectedHere()
	i := slices.IndexFunc(servers, func(s configured) bool { return versionRow(s.ID, "waits") == row.ID })
	err := error(guard.ErrVersion)
	if i >= 0 {
		id := servers[i].ID
		if w, ok := newVersionsOf(servers[i]).tooYoung(); ok && releaseRow(id, w) == row.Version {
			err = takeVersion(id, w)
		}
	}
	if err != nil {
		r.code = r.oneFailed(row.Server, failed(err), r.code)
		row.Decided = "Not taken: " + display.Line(err.Error())
	} else {
		row.Decided = "The next start uses " + row.Name + ". New texts still wait for your review"
		r.say("%s uses %s from its next start on. What its tools say anew still waits for your\nreview. To use it, %s\n", display.Line(row.Server), display.Line(row.Name), restart(servers[i].from.App))
		r.tab.say(row.Server+" uses "+row.Name+" from its next start on", "What its tools say anew still waits for your review.", "To use it, "+restart(servers[i].from.App))
	}
	row.Waits = false
	r.took[row.ID] = row
}

func are(n int) string {
	if n == 1 {
		return " is "
	}
	return " are "
}

// sayList prints the groups of the list, as the page shows them.
func (a app) sayList(l page.List) {
	a.say("%s\n%s\n", l.Title, l.Lead)
	say := func(row page.Row) {
		names := make([]any, len(row.Text.Names))
		for i, name := range row.Text.Names {
			names[i] = `"` + name + `"`
		}
		text := fmt.Sprintf(strings.ReplaceAll(row.Text.Text, "%q", "%s"), names...)
		if row.Decided != "" {
			text += ": " + row.Decided
		}
		a.say("  %-12s  %s\n", display.Line(row.Server), text)
	}
	for _, g := range l.Groups {
		a.say("\n%s\n", g.Level.Title())
		for _, row := range g.Rows {
			row.Decided = ""
			say(row)
		}
	}
	for _, group := range []struct {
		title string
		rows  []page.Checked
	}{{"Your AI already uses these. An AI checked them, you did not", l.Uses}, {"Turned off by you", l.Off}} {
		if len(group.rows) > 0 {
			a.say("\n%s\n", group.title)
		}
		for _, row := range group.rows {
			say(row.Row)
		}
	}
	if len(l.Versions) > 0 {
		a.say("\nNew versions\n")
		for _, v := range l.Versions {
			text := v.Decided
			if text == "" {
				text = display.Line(v.Name) + " " + v.Text
			}
			a.say("  %-12s  %s\n", display.Line(v.Server), text)
			if v.Waits {
				a.say("  %-12s  To take it now: mcpstet guard update %s\n", "", display.Line(v.Server))
			}
		}
	}
	a.say("\n")
}

// onList shows the list on the page until everything is decided or the person
// is done. It reports whether the rest is to be asked in the terminal.
func (r *reviewing) onList(ds []decision) (here bool) {
	only := len(ds) == 0
	for {
		open := 0
		rows := map[string]decision{}
		for _, d := range ds {
			rows[d.row()] = d
			if r.done[d.key()+d.version()].text == "" {
				open++
			}
		}
		versions := r.versions()
		checked := r.checkedNow()
		maps.Copy(rows, checked.passed)
		if open == 0 && (!only || !slices.ContainsFunc(versions, func(v page.Version) bool { return v.Waits }) && len(r.took) > 0) {
			return false
		}
		if r.tab.start == nil {
			// The review of a row moved to the terminal, and the page is gone.
			return true
		}
		choice, here, err := r.chooseOnPage(r.list(ds), open)
		switch {
		case here:
			return true
		case err != nil:
			r.code = r.oneFailed("the list", err, r.code)
			r.tab.stopped()
			return false
		case choice.Row != "":
			d, ok := rows[choice.Row]
			if !ok {
				break
			}
			if d, ok = r.again(d); ok {
				err := r.decide(d)
				if errors.Is(err, page.ErrOff) {
					err = r.turnOff(d)
				} else {
					r.note(d, err)
				}
				if d.passed && errors.Is(err, errDeclined) {
					// It stays on, as it was.
					err = nil
				}
				if err != nil {
					r.code = r.oneFailed(d.label, err, r.code)
				}
				if over(err) {
					r.tab.stopped()
					return false
				}
			}
		case choice.Turn != "":
			if err := r.turn(checked, choice.Turn); err != nil {
				r.code = r.oneFailed("the list", err, r.code)
			}
		case choice.Update != "":
			if i := slices.IndexFunc(versions, func(v page.Version) bool { return v.ID == choice.Update }); i >= 0 {
				r.take(versions[i])
			}
		case len(choice.All) > 0:
			for _, row := range choice.All {
				// As the list showed it. What came later is not part of it.
				d, ok := rows[row]
				if !ok || d.frozen || d.passed || d.level != display.LevelNone {
					// Only what the list offers together.
					continue
				}
				err := r.approve(d)
				r.note(d, err)
				if err != nil {
					r.code = r.oneFailed(d.label, err, r.code)
				}
			}
		case open == 0:
			r.say("Nothing needs you.\n")
			r.tab.say("Nothing needs you", "Your AI keeps the tools that you approved.")
			return false
		default:
			what := plural(open, "change") + " still wait"
			if open == 1 {
				what += "s"
			}
			r.say("%s. To decide later, run mcpstet guard review.\n", what)
			r.tab.say(what, "Your AI keeps the tools that you approved.", "To decide later, run mcpstet guard review.")
			if r.code == exitOK {
				r.code = exitDeclined
			}
			return false
		}
		ds = r.load()
	}
}

// note remembers for the list what happened to a decision.
func (r *reviewing) note(d decision, err error) {
	if d.passed {
		if err == nil {
			r.doneWith(d, "Approved")
		}
		return
	}
	o := happened{decision: d, text: "Approved"}
	switch {
	case err == nil:
	case errors.Is(err, errDeclined) && d.frozen:
		o.text = "Stays frozen"
	case errors.Is(err, errDeclined):
		o.text = "Keeps waiting"
	default:
		o.text = "Not approved: " + display.Line(err.Error())
	}
	at := d.key() + d.version()
	if _, ok := r.done[at]; !ok {
		r.order = append(r.order, at)
	}
	r.done[at] = o
}

// chooseOnPage shows the list in the browser. It reports whether the reader
// wants to go on in the terminal.
func (r *reviewing) chooseOnPage(l page.List, open int) (choice page.Choice, here bool, err error) {
	what := plural(open, "change") + " wait for your review."
	switch open {
	case 0:
		what = "Nothing needs you."
	case 1:
		what = "1 change waits for your review."
	}
	here, err = r.onPage(what+"\nThe list is open in your browser.", func(ctx context.Context, p *page.Page) error {
		var err error
		choice, err = p.Choose(ctx, l)
		return err
	})
	return choice, here, err
}

// decide shows one decision and approves it if the person says so.
func (r *reviewing) decide(d decision) error {
	if err := r.ask(d.review, d.about); err != nil {
		switch {
		case !errors.Is(err, errDeclined), d.passed:
		case d.frozen:
			r.tab.say("A part of "+d.label+" stays frozen", "Your AI cannot use what may be dangerous. The rest keeps working as you approved it.", "Use an earlier version of the server, remove it, or report the text to its maker. If the server is fixed, run mcpstet guard on "+d.label+" to read it again.")
		default:
			r.tab.say(d.label+" keeps waiting", "Your AI does not get these changes. Its tools work as you approved them.", "To decide later, run mcpstet guard review "+d.label+".")
		}
		return err
	}
	return r.approve(d)
}

// approve writes one decision, if all of it is still what was shown. The
// approvals come last. If this is interrupted, everything is still held and can
// be reviewed again.
func (r *reviewing) approve(d decision) error {
	store, err := guard.Open(d.id)
	if err != nil {
		return failed(err)
	}
	defer store.Close()
	if err := store.Unchanged(d.rawApproved); err != nil {
		return failed(err)
	}
	held, err := store.Held()
	if err != nil {
		return fromStart(err, d.label)
	}
	recorded, err := store.Found()
	if err != nil {
		return fromStart(err, d.label)
	}
	// Read again, so that every check of With is about what is there now.
	approved, raw, err := store.Approved()
	if err != nil {
		return fromStart(err, d.label)
	}
	if !bytes.Equal(raw, d.rawApproved) {
		return failed(guard.ErrChanged)
	}
	now := store.Passed(gate.State{Approved: approved, Held: held.Held, Found: recorded, Verdicts: gate.Verdicts{}})
	var candidate *catalog.Catalog
	if d.passed {
		candidate, err = now.WithLetThrough(d.part, d.shown)
	} else {
		candidate, err = now.With(d.part, d.shown, d.frozen)
	}
	if err != nil {
		return failed(err)
	}
	if len(d.part.Definitions) > 0 {
		if err := store.ApproveFound(d.shown.Found, d.part.Definitions); err != nil {
			return failed(err)
		}
	}
	left, tidy, err := store.Settle(d.rawApproved, candidate, d.says)
	if err != nil {
		if len(d.part.Definitions) > 0 {
			err = fmt.Errorf("%w for its own tools; the ones from its results are approved, so run mcpstet guard review %s again for the rest", err, d.label)
		}
		return failed(err)
	}
	lines := []string{useReviewed(d.id, d.label)}
	r.say("Approved. %s\n", lines[0])
	if len(d.loaders) > 0 {
		r.say("%s is now partly protected.\n%s", d.label, partlyProtected)
		lines = append(lines, "It is now partly protected. "+oneLine(partlyProtected))
	}
	also := func(line string) {
		r.say("%s\n", line)
		lines = append(lines, line)
	}
	if tidy != nil {
		// It is approved all the same. The next review or session tidies up.
		also("The list of what waits could not be brought up to date: " + display.Line(tidy.Error()) + ". Run mcpstet guard status to see it.")
	} else if newer(left, d.shown.Held) {
		also("It changed again while you were reading. Run mcpstet guard review " + d.label + " for the rest.")
	} else if (gate.State{Approved: candidate, Held: left, Verdicts: gate.Verdicts{}}).Dangerous().Count() > 0 {
		also("What is frozen in " + d.label + " stays frozen until you decide about it.")
	}
	title := d.label + " is approved"
	switch {
	case d.frozen:
		title = "What was frozen in " + d.label + " is approved"
	case d.others:
		title = "The rest of " + d.label + " is approved"
	}
	r.tab.say(title, lines...)
	return nil
}

// newer reports whether something is held that was not there, with this
// content, when the review was shown.
func newer(left, shown gate.Held) bool {
	if i := left.Instructions; i != nil && (shown.Instructions == nil || !bytes.Equal(i.Text, shown.Instructions.Text)) {
		return true
	}
	for _, t := range left.Tools {
		if !slices.ContainsFunc(shown.Tools, func(s catalog.Tool) bool { return s.Name == t.Name && s.Fingerprint == t.Fingerprint }) {
			return true
		}
	}
	for _, d := range left.Definitions {
		if was := gate.Lookup(shown.Definitions, d); was == nil || !was.Equal(d) {
			return true
		}
	}
	return false
}

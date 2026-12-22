package display

import (
	"fmt"
	"io"
	"strconv"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/words"
)

// Section compares the tool definitions that one tool returned in its results.
type Section struct {
	Via string
	// Server is the server behind that has them, or "".
	Server string
	Result diff.Result
	After  *catalog.Catalog
}

// Definitions shows new and changed definitions found in results, in the way
// the tools of a server are shown. The title names the server.
func Definitions(title string, sections []Section) (Printout, error) {
	return renderReview(func(w io.Writer) {
		budget := new(words.Budget)
		fmt.Fprintf(w, "\n%s\n", Line(title))
		for _, s := range sections {
			where := ""
			if s.Server != "" {
				where = " for server " + Quote(s.Server)
			}
			fmt.Fprintf(w, "\nIn results of %s%s:\n", Quote(s.Via), where)
			Comparison{Result: s.Result}.printTools(wrapped(w), budget)
		}
	}, func(w io.Writer) {
		var hidden, refs places
		added, modified, text := 0, 0, 0
		for _, s := range sections {
			added += s.Result.Counts.Added
			modified += s.Result.Counts.Modified
			text += hidden.addChanges(s.Result.Changes)
			refs.addRefs(s.After)
		}
		fmt.Fprintf(w, "\nTools found in results\n")
		row(w, labelTools, fmt.Sprintf("%d new, %d changed", added, modified))
		row(w, labelText, strconv.Itoa(text))
		hidden.print(w, labelHidden, true)
		refs.print(w, labelRefs, false)
	})
}

//go:build js && wasm

// Command demo-wasm is the demo's checker for a web page. It sets one object,
// mcpstetDemo, and keeps nothing between calls.
package main

import (
	"syscall/js"

	"github.com/alx-chuong/mcpstet/internal/demo"
	"github.com/alx-chuong/mcpstet/internal/display"
)

const (
	minWidth, maxWidth = 40, 100
	// height is more than any overview here has, so it is never cut into pages.
	height = 200
)

func main() {
	js.Global().Set("mcpstetDemo", map[string]any{
		"changes": js.FuncOf(func(js.Value, []js.Value) any { return changes() }),
		"check": js.FuncOf(func(_ js.Value, args []js.Value) any {
			// A missing argument is undefined.
			for len(args) < 3 {
				args = append(args, js.Undefined())
			}
			answer, err := check(args[0], args[1], args[2])
			if err != nil {
				return map[string]any{"error": err.Error()}
			}
			return answer
		}),
	})
	select {}
}

func changes() any {
	var list []any
	for _, c := range demo.Changes() {
		list = append(list, map[string]any{
			"id": c.ID, "title": c.Title,
			"before": demo.Description(c.Before), "after": demo.Description(c.After),
		})
	}
	return list
}

// check never panics on what a page passes, since that would end the program.
func check(id, description, width js.Value) (any, error) {
	// Something other than a string becomes a text like "<null>".
	c, err := demo.Find(id.String())
	if err != nil {
		return nil, err
	}
	if description.Type() == js.TypeString {
		if c, err = c.Edit(description.String()); err != nil {
			return nil, err
		}
	}
	columns := minWidth
	if width.Type() == js.TypeNumber {
		// In this order, so that NaN is brought into the range too.
		if w := width.Float(); w >= maxWidth {
			columns = maxWidth
		} else if w > minWidth {
			columns = int(w)
		}
	}

	result, err := demo.Check(c.Before, c.After)
	if err != nil {
		return nil, err
	}
	r := result.Review
	items := make([]any, len(r.Items))
	for i, it := range r.Items {
		title := it.Title
		if title == "" {
			title = display.Quote(it.Names[0])
		}
		items[i] = map[string]any{"title": title + ", " + it.State, "danger": it.High(), "full": string(r.Read(i, columns))}
	}
	overview, _ := r.Overview(columns, height, 0, make([]bool, len(items)))
	return map[string]any{"state": result.State, "overview": string(overview), "items": items}, nil
}

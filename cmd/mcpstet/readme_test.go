package main

import (
	"bytes"
	"flag"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/achuong10/mcpstet/internal/demo"
	"github.com/achuong10/mcpstet/internal/page"
)

var update = flag.Bool("update", false, "draw the README's picture again")

func readme(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(text), "\r\n", "\n")
}

// part returns the text of the README from one heading to the next one of the
// same level.
func part(t *testing.T, heading string) string {
	t.Helper()
	_, rest, found := strings.Cut(readme(t), "\n"+heading+"\n")
	if !found {
		t.Fatalf("the README has no %q", heading)
	}
	level, _, _ := strings.Cut(heading, " ")
	rest, _, _ = strings.Cut(rest, "\n"+level+" ")
	return rest
}

// The picture is what the demo prints in a terminal, so it cannot show
// anything else.
func TestReadmePicture(t *testing.T) {
	const file = "../../docs/images/review.svg"
	c, err := demo.Find(demo.Attack)
	if err != nil {
		t.Fatal(err)
	}
	result, err := demo.Check(c.Before, c.After)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	a := app{stdout: &out, color: true, confirm: &player{width: 72, height: 24, inputs: []string{"q"}}}
	if err := a.ask(result.Review, page.About{}); err == nil {
		t.Fatal("nobody approved")
	}
	want := draw(t, out.String())
	if *update {
		if err := os.WriteFile(file, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
		t.Error("the review changed: run go test ./cmd/mcpstet -run TestReadmePicture -update, and read the text next to the picture")
	}
	if !strings.Contains(readme(t), `src="docs/images/review.svg"`) {
		t.Error("the README does not show the picture")
	}
}

// draw turns terminal output into a picture. A dark window looks right on
// GitHub's light and dark pages.
func draw(t *testing.T, output string) []byte {
	t.Helper()
	const rowHeight, top, left, width = 20, 34, 24, 640
	classes := map[string]string{"1": "b", "2": "d", "31": "r", "32": "g", "33": "y"}
	style := regexp.MustCompile("\x1b\\[(\\d+)m")
	rows := strings.Split(strings.TrimRight(output, "\n "), "\n")
	height := top + rowHeight*len(rows)
	var out bytes.Buffer
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-labelledby="title">
<title id="title">MCPstet's review of a dangerous change, as a terminal shows it</title>
<style>
text { font: 14px ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace; fill: #d5dbe3; white-space: pre; }
.b { fill: #fff; font-weight: 700; }
.r { fill: #ff8a80; }
.g { fill: #7ee787; }
.y { fill: #f0b94a; }
.d { fill: #9aa5b1; }
</style>
<rect width="%[1]d" height="%[2]d" rx="10" fill="#10141a"/>
`, width, height, width, height)
	class := ""
	for i, row := range rows {
		var line strings.Builder
		add := func(text string) {
			text = html.EscapeString(text)
			if class != "" && text != "" {
				text = fmt.Sprintf(`<tspan class="%s">%s</tspan>`, class, text)
			}
			line.WriteString(text)
		}
		for {
			at := style.FindStringSubmatchIndex(row)
			if at == nil {
				break
			}
			add(row[:at[0]])
			code := row[at[2]:at[3]]
			var known bool
			if class, known = classes[code]; !known && code != "0" {
				t.Fatalf("the picture has no color for style %s", code)
			}
			row = row[at[1]:]
		}
		add(row)
		if line.Len() > 0 {
			fmt.Fprintf(&out, "<text x=\"%d\" y=\"%d\" xml:space=\"preserve\">%s</text>\n", left, top+rowHeight*i, line.String())
		}
	}
	out.WriteString("</svg>\n")
	return out.Bytes()
}

// Every example in the README is what the program prints.
func TestReadmeExamples(t *testing.T) {
	text := readme(t)
	shown := func(name, output string) {
		if !strings.Contains(text, "```text\n"+output+"```\n") {
			t.Errorf("the README does not show what %s prints:\n%s", name, output)
		}
	}
	upgrade, err := filepath.Abs("../../testdata/chrome-devtools-mcp")
	if err != nil {
		t.Fatal(err)
	}
	// In the folder of the project, as in the README, so no path is printed.
	t.Chdir(newProject(t).dir)
	run := func(server, says, command, file string) string {
		var out bytes.Buffer
		a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &out, confirm: reviewer{says: says}}
		a.run([]string{command, file, "--name", server})
		return out.String()
	}
	run("tickets", "tickets", "snapshot", "before.json")
	shown("diff", "$ mcpstet diff after.json --name tickets\n"+run("tickets", "", "diff", "after.json"))

	const server = "chrome-devtools"
	run(server, server, "snapshot", filepath.Join(upgrade, "1.13.0.json"))
	diff, _, _ := strings.Cut(run(server, "", "diff", filepath.Join(upgrade, "1.14.0.json")), "\nNext:")
	shown("the diff of the upgrade", diff)
	question := "Type " + server + " to approve this list:"
	overview, _, _ := strings.Cut(run(server, "q", "approve", filepath.Join(upgrade, "1.14.0.json")), question)
	shown("the review of the upgrade", overview+question+"\n")
}

// The first minute of a reader is in the first 60 lines, and every number
// about how well it works is a published one.
func TestReadmeOrder(t *testing.T) {
	before, _, found := strings.Cut(readme(t), "\n## What it does with a change\n")
	if lines := strings.Count(before, "\n") + 1; !found || lines > 60 {
		t.Errorf("the first three parts take %d lines", lines)
	}
	published, err := os.ReadFile("../../docs/EVALUATION.md")
	if err != nil {
		t.Fatal(err)
	}
	works := part(t, "## How well it works")
	table := regexp.MustCompile(`(?m)^\|.*$`).FindAllString(works, -1)
	numbers := regexp.MustCompile(`\d[\d,.]*\d%?|\d%?`)
	for _, n := range numbers.FindAllString(strings.Join(table, "\n"), -1) {
		if !regexp.MustCompile(`(^|[^\d.,])` + regexp.QuoteMeta(n) + `($|[^\d%])`).Match(published) {
			t.Errorf("%s is not in docs/EVALUATION.md", n)
		}
	}
	if len(table) != 6 || !strings.Contains(works, "missed") {
		t.Error("the README shows four numbers, with a miss")
	}
}

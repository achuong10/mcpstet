package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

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

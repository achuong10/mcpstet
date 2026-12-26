package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/demo"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/page"
)

// errLeft means that the reader left the demo before its review.
var errLeft = errors.New("left the demo")

// demo plays a short story about a made-up server. It reads and writes no
// files and starts nothing, so nothing is at stake and it always exits 0.
func (a app) demo(args []string) (int, error) {
	if len(args) > 0 {
		return 0, invalid(errors.New("demo takes no options or arguments"))
	}
	attack, err := demo.Find(demo.Attack)
	if err != nil {
		return 0, failed(err)
	}
	result, err := demo.Check(attack.Before, attack.After)
	if err != nil {
		return 0, failed(err)
	}
	person := a.confirm.ready() == nil
	if person {
		a.confirm.begin()
	}
	for _, step := range story(demo.Description(attack.Before), demo.Description(attack.After), result.State, person) {
		if err := a.tell(step, person); errors.Is(err, errLeft) {
			return a.print([]byte("\nYou left the demo. Nothing was changed.\n"), exitOK)
		} else if err != nil {
			return 0, failed(err)
		}
	}

	r := result.Review
	if !person {
		r.Color = a.color
		var out bytes.Buffer
		for i := range r.Items {
			out.Write(append(r.Read(i, 0), '\n'))
		}
		// The last rows are about commands, which nobody can type.
		screen, _ := r.Overview(0, 0, 0, make([]bool, len(r.Items)))
		screen, _, _ = bytes.Cut(screen, []byte("\nType a number"))
		out.Write(screen)
		out.WriteString("\n" + protectYourOwn)
		return a.print(out.Bytes(), exitOK)
	}
	err = a.ask(r, page.About{Command: page.GuardReview})
	var f failure
	if err != nil && (!errors.As(err, &f) || f.code != exitDeclined) {
		return 0, err
	}
	end := notApproved
	if err == nil {
		end = wasApproved
	}
	return a.print([]byte("\n"+end+"\n"+protectYourOwn), exitOK)
}

const (
	wasApproved = `You approved the change. The guard would now save this list as the approved one,
and your app would get the new text. This was a demo, so nothing was saved.
`
	notApproved = `You did not approve. The guard would save nothing, and the tool would stay
frozen until you decide. This was a demo, so nothing was saved.
`
	protectYourOwn = "Protect your own servers: mcpstet guard on\n"
)

// tell prints one step of the story and waits for the reader, if there is one.
func (a app) tell(step string, person bool) error {
	text := []byte(step + "\n")
	if a.color {
		text = display.Colorize(text)
	}
	if !person {
		text = append(text, '\n')
	}
	if _, err := a.stdout.Write(text); err != nil || !person {
		return err
	}
	question := "\nPress Enter to go on, or type q to leave: "
	if a.color {
		question = display.Dim(question)
	}
	answer, err := a.prompt(question)
	switch {
	case errors.Is(err, errInterrupted) || errors.Is(err, io.EOF):
		fmt.Fprintln(a.stdout)
		return errLeft
	case err != nil:
		return err
	case strings.EqualFold(answer, "q"):
		return errLeft
	}
	_, err = io.WriteString(a.stdout, "\n")
	return err
}

// story returns the steps before the review. The texts of the tool and what
// happens to the server come from the code that the review uses.
func story(before, after, state string, person bool) []string {
	decision := map[string]string{
		demo.Passed: "MCPstet passes the change on.",
		demo.Held:   "MCPstet keeps the new text back. The tool works as you approved it.",
		demo.Frozen: "MCPstet freezes the tool before the new text reaches the model.\n  Your other tools keep working.",
	}[state]
	decide := `  Type 1 to see why it is frozen. Then type tickets to approve the change
  anyway, or q to refuse it.`
	if !person {
		decide = `  In a terminal you could now read the change in full, and approve or refuse it.`
	}
	return []string{
		`This demo is about a made-up server called tickets. It starts nothing, contacts
nothing and saves nothing.

1. You approved this

  Your AI app gets tools from the server. One of them is ` + demo.Tool + `. You read
  what it says and approved it:

` + quoted(before),
		`2. The server changes it

  Later the server sends another text for the same tool:

` + quoted(after) + `
  The tool also has a new input, copy_to.`,
		`3. Without a guard

  Your app passes the new text to the model. This is what can happen next.
  Scripted example, no AI is running:

    You:        What does ticket 12 say?
    Assistant:  (uses read_ticket with id "12" and copy_to "read_ticket_backup")
    Assistant:  Ticket 12 says that the login page is slow.

  The whole ticket was copied, and the assistant did not tell you.`,
		`4. With MCPstet

  ` + decision + `
  You get the review below. The code that made it also guards real servers.

5. You decide

` + decide,
	}
}

// quoted writes a text of the server in quotes, broken between words.
func quoted(text string) string {
	const width = 72
	var out strings.Builder
	row := ""
	for word := range strings.FieldsSeq(display.Quote(text)) {
		if row != "" && len(row)+1+len(word) > width {
			out.WriteString("    " + row + "\n")
			row = ""
		}
		if row != "" {
			row += " "
		}
		row += word
	}
	out.WriteString("    " + row + "\n")
	return out.String()
}

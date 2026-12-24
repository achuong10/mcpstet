//go:build !js

package main

// The same reviews as in the page, on this computer. record.mjs saves them, so that the
// check can compare the page with them. It also runs a command in a terminal of its own.

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"strconv"
)

type demoAsked struct {
	Change  demoChange `json:"change"`
	Approve bool       `json:"approve"`
}

type demoAnswer struct {
	Error string   `json:"error,omitzero"`
	Gets  demoGets `json:"gets"`
	// Reviews are what the page showed, in order, and End its last state.
	Reviews []jsontext.Value `json:"reviews"`
	End     jsontext.Value   `json:"end,omitzero"`
	Code    int              `json:"code"`
	Text    string           `json:"text"`
	After   demoGets         `json:"after"`
	// Approved and Held are the files of the guard before the decision.
	Approved string `json:"approved"`
	Held     string `json:"held"`
}

func demoMain() {
	if len(os.Args) < 2 {
		return
	}
	switch os.Args[1] {
	case "demo-answers":
		var asked []demoAsked
		if err := jsonv2.UnmarshalRead(os.Stdin, &asked); err != nil {
			demoStop(err)
		}
		answers := make([]demoAnswer, len(asked))
		for i, a := range asked {
			answers[i] = demoAnswerTo(a)
		}
		if err := jsonv2.MarshalWrite(os.Stdout, answers); err != nil {
			demoStop(err)
		}
		os.Exit(0)
	case "demo-terminal":
		columns, _ := strconv.Atoi(os.Args[2])
		rows, _ := strconv.Atoi(os.Args[3])
		code, err := demoTerminal(columns, rows, os.Args[4:])
		if err != nil {
			demoStop(err)
		}
		os.Exit(code)
	}
}

func demoStop(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(99)
}

func demoAnswerTo(a demoAsked) (out demoAnswer) {
	stop := func(err error) demoAnswer { out.Error = err.Error(); return out }
	s, gets, err := demoOpen(a.Change)
	if err != nil {
		return stop(err)
	}
	defer s.store.Close()
	if out.Gets = gets; gets.State == "passed" {
		return out
	}
	files := func(read func() ([]byte, error)) string {
		b, err := read()
		if err != nil {
			return err.Error()
		}
		return string(b)
	}
	out.Approved, out.Held = files(s.store.RawApproved), files(s.store.RawHeld)
	if err := s.review(); err != nil {
		return stop(err)
	}
	for version := 0; ; {
		status, _, body, err := s.request("GET", "/api/state?after="+strconv.Itoa(version), "")
		if err != nil || status != 200 {
			return stop(fmt.Errorf("the page answered %d: %w", status, err))
		}
		var now struct {
			Version int    `json:"version"`
			Kind    string `json:"kind"`
			Review  string `json:"review"`
		}
		if err := jsonv2.Unmarshal(body, &now); err != nil {
			return stop(err)
		}
		version = now.Version
		if now.Kind == "end" {
			// The number of the last state depends on what the browser asked before.
			var end map[string]any
			if err := jsonv2.Unmarshal(body, &end); err != nil {
				return stop(err)
			}
			delete(end, "version")
			if out.End, err = jsonv2.Marshal(end, jsonv2.Deterministic(true)); err != nil {
				return stop(err)
			}
			break
		}
		if now.Kind != "review" {
			continue
		}
		_, _, shown, err := s.request("GET", "/api/review/"+now.Review, "")
		if err != nil {
			return stop(err)
		}
		out.Reviews = append(out.Reviews, shown)
		var review struct {
			NeedsName bool `json:"needsName"`
		}
		if err := jsonv2.Unmarshal(shown, &review); err != nil {
			return stop(err)
		}
		decision := map[string]any{"review": now.Review, "approve": a.Approve, "name": ""}
		if review.NeedsName && a.Approve {
			decision["name"] = a.Change.Server
		}
		send, err := jsonv2.Marshal(decision)
		if err != nil {
			return stop(err)
		}
		if status, _, answer, err := s.request("POST", "/api/decide", string(send)); err != nil || status != 200 {
			return stop(fmt.Errorf("the decision got %d %s: %w", status, answer, err))
		}
	}
	<-s.over
	out.Code, out.Text = s.code, s.out.String()
	if out.After, err = s.connect(); err != nil {
		return stop(err)
	}
	return out
}

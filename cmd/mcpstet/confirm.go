package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// confirmer gets a decision from the reviewer. It is an interface so tests can
// answer. There is deliberately no flag that skips it.
type confirmer interface {
	// ready fails if nobody can read the review and answer.
	ready() error
	answer() (string, error)
}

// terminal asks the person at the terminal. This prevents accidents. It is not
// an access control: any program that has a terminal can answer.
type terminal struct {
	in, out *os.File
}

func (t terminal) ready() error {
	if !term.IsTerminal(int(t.in.Fd())) || !term.IsTerminal(int(t.out.Fd())) {
		return errors.New("this needs an interactive terminal, so that a person can review and confirm")
	}
	return nil
}

func (t terminal) answer() (string, error) {
	line, err := bufio.NewReader(io.LimitReader(t.in, 1024)).ReadString('\n')
	return strings.TrimSpace(line), err
}

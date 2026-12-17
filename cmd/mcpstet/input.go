package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/achuong10/mcpstet/internal/baseline"
)

// input is the parsed command line of one command.
type input struct {
	file   string
	server string
	dir    string
	json   bool
}

// parse accepts flags before and after the file. The flag package stops at the
// first positional argument, so it runs again on what follows.
func parse(command string, args []string) (input, error) {
	var in input
	reads := command == "verify" || command == "diff"
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&in.server, "name", "", "")
	flags.StringVar(&in.dir, "dir", ".", "")
	if reads {
		flags.BoolVar(&in.json, "json", false, "")
	}

	var files []string
	for {
		if err := flags.Parse(args); err != nil {
			return in, err
		}
		if flags.NArg() == 0 {
			break
		}
		files = append(files, flags.Arg(0))
		args = flags.Args()[1:]
	}
	switch {
	case len(files) == 0:
		return in, fmt.Errorf("%s needs an export file", command)
	case len(files) > 1:
		return in, fmt.Errorf("%s takes one export file, got %d", command, len(files))
	case in.server == "":
		return in, errors.New("--name is required")
	case files[0] == "-" && !reads:
		return in, fmt.Errorf("%s needs a file, because the terminal is used to confirm", command)
	}
	in.file = files[0]
	return in, baseline.CheckName(in.server)
}

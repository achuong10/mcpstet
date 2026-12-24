//go:build !windows && !js

package main

import "errors"

func demoTerminal(int, int, []string) (int, error) {
	return 0, errors.New("the terminal sessions of the demo are recorded on Windows")
}

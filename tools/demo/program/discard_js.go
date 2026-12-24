package main

import "os"

// A page has no terminal, so nothing was typed that could be thrown away.
func discardInput(*os.File) error { return nil }

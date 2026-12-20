package main

// The rsrc_windows_*.syso files give the Windows executable a version resource
// and a manifest that runs it as the invoking user. Antivirus heuristics trust
// an executable without them less. Edit winres/winres.json, bump its versions
// with each release, and run go generate ./cmd/mcpstet to rebuild them.
//
// go generate sets GOARCH, which go-winres would read, so --arch is explicit.
//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --out rsrc --arch amd64,386,arm64

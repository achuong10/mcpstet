// This folder is not a package of its own. build.mjs and record.mjs put its files into
// MCPstet with go build -overlay. This file keeps "go vet ./..." and the tests out of it.
module github.com/alx-chuong/mcpstet/tools/demo/program

go 1.27.0

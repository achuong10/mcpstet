# Contributing

Thanks for helping. Bug reports, export files that MCPstet reads wrongly and small fixes
are all welcome.

## Before you start

- **Security problems** go through private reporting, not issues. See
  [SECURITY.md](SECURITY.md).
- **Bugs:** open an issue with `mcpstet --version`, your OS, the command and, if you
  can, the export or baseline that shows the problem.
- **New behavior:** open an issue first. MCPstet's rules are written down in
  [docs/DESIGN.md](docs/DESIGN.md), so a change in behavior starts as a change to that
  file. Some things are out of scope on purpose: MCPstet never starts or contacts a
  server, and there is no flag that skips the confirmation.

## Development

You need [Go 1.27](https://go.dev/dl/) or later. There are no other build steps.

```sh
go build ./cmd/mcpstet
go vet ./...
go test ./...
```

CI also runs these, so run them before you push:

```sh
gofmt -l .                # must print nothing
go mod tidy -diff         # must print nothing
go test -race ./...
go test ./internal/catalog -run '^$' -fuzz '^FuzzParse$' -fuzztime 20s
go test ./internal/diff -run '^$' -fuzz '^FuzzCompare$' -fuzztime 20s
go test ./internal/display -run '^$' -fuzz '^FuzzWordEdits$' -fuzztime 20s
```

| Package | Job |
| --- | --- |
| `cmd/mcpstet` | Arguments, exit codes and confirmation |
| `internal/catalog` | Strict parsing, encoding and fingerprints |
| `internal/baseline` | Baseline format and safe storage |
| `internal/diff` | Pure comparison, no I/O |
| `internal/display` | Escaping, the review screen and the JSON report |

## Rules that matter here

- Treat every export as hostile. Tool names and text can contain anything, including
  terminal escapes and text that imitates MCPstet's own output.
- Read untrusted JSON only with `encoding/json/v2` and `encoding/json/jsontext`.
- Do not change the bytes of a fingerprint, a digest or a baseline file without a new
  `formatVersion`. The golden vectors in the design and the tests pin them.
- Add a test for every bug fix, and a fixture under `testdata` when the bug needs a
  real export.
- New dependencies need a strong reason. Today there are two, both from `golang.org/x`.

## Pull requests

- Keep each pull request to one change, and say what you tested.
- Use [Conventional Commits](https://www.conventionalcommits.org/) for the title, such
  as `fix: escape U+2066 in JSON reports`.
- Add a line to the Unreleased section of [CHANGELOG.md](CHANGELOG.md) when users will
  notice the change.

By contributing, you agree that your work is licensed under the
[Apache License 2.0](LICENSE).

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
  file. Some things are out of scope on purpose: only `mcpstet guard` starts servers,
  and there is no flag that skips the confirmation. The guard has its own
  [design](docs/DESIGN-GUARD.md), and so does the [next version](docs/v0.2/README.md).
  [`eval`](eval/README.md) measures it and is a separate Go module.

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
go generate ./cmd/mcpstet # must leave git status clean
go test -race -timeout 30m ./...
go test ./internal/catalog -run '^$' -fuzz '^FuzzParse$' -fuzztime 20s
go test ./internal/diff -run '^$' -fuzz '^FuzzCompare$' -fuzztime 20s
go test ./internal/words -run '^$' -fuzz '^FuzzWordEdits$' -fuzztime 20s
go test ./internal/risk -run '^$' -fuzz '^FuzzFindingPlaces$' -fuzztime 20s
go test ./internal/ability -run '^$' -fuzz '^FuzzEveryChangeHasALine$' -fuzztime 20s
go test ./internal/ability -run '^$' -fuzz '^FuzzAnyDefinition$' -fuzztime 20s
go test ./internal/ability -run '^$' -fuzz '^FuzzAcceptsLessIsTrue$' -fuzztime 20s
go test ./internal/display -run '^$' -fuzz '^FuzzReviewRows$' -fuzztime 20s -fuzzminimizetime 20x
go test ./internal/display -run '^$' -fuzz '^FuzzBreakRows$' -fuzztime 20s
go test ./internal/display -run '^$' -fuzz '^FuzzNewWords$' -fuzztime 20s
go test ./internal/gate -run '^$' -fuzz '^FuzzList$' -fuzztime 20s
go test ./internal/gate -run '^$' -fuzz '^FuzzResult$' -fuzztime 20s
go test ./internal/gate -run '^$' -fuzz '^FuzzAlwaysFine$' -fuzztime 20s
go test ./internal/guard -run '^$' -fuzz '^FuzzServerLines$' -fuzztime 20s
go test ./internal/release -run '^$' -fuzz '^FuzzRead$' -fuzztime 20s
go test ./internal/release -run '^$' -fuzz '^FuzzFix$' -fuzztime 20s
go test ./internal/release -run '^$' -fuzz '^FuzzAnswers$' -fuzztime 20s
go test ./internal/reviewer -run '^$' -fuzz '^FuzzCheck$' -fuzztime 20s
```

If you change `eval` or a package that it imports, also run `go vet ./...` and
`go test ./...` in `eval`.

| Package | Job |
| --- | --- |
| `cmd/mcpstet` | Arguments, exit codes and confirmation |
| `internal/catalog` | Strict parsing, encoding and fingerprints |
| `internal/baseline` | Baseline format and safe storage |
| `internal/diff` | Pure comparison, no I/O |
| `internal/display` | Escaping, the review screen and the JSON report |
| `internal/page` | The review in the browser, served to this computer only. The only package that uses the network |
| `internal/demo` | The made-up server and its changes, for `mcpstet demo` and the project page. No I/O |
| `cmd/demo-wasm` | The same demo as a program for a web page |
| `internal/words` | Word by word comparison of two texts. No I/O |
| `internal/gate` | What passes, waits or is frozen. No I/O |
| `internal/risk` | Fixed patterns for dangerous text |
| `internal/release` | Which package a command starts, the date that keeps new releases waiting, and what npm says about versions and security holes. No I/O |
| `internal/ability` | What a new or changed tool can newly do, by fixed rules. No I/O |
| `internal/guard` | Starts servers, passes messages and stores approvals |
| `internal/reviewer` | The question, the prompt and the strict check of the AI check's answer. No I/O |
| `internal/agent` | The MCP server that tells the user's AI what waits, in fixed words. No I/O of its own |
| `internal/clients` | The settings of Claude Code, Claude Desktop and Cursor |
| `internal/jsonedit` | Changes one JSON value and keeps every other byte |
| `internal/files` | Replaces files that other programs have open |
| `packaging` | Writes the Homebrew and winget files of a release. Not in the program |
| `eval` | Measures the review on recorded changes. A module of its own, not in the program |
| `tools/demo` | Makes a page and a video that show MCPstet at work. Not in the program |

## Rules that matter here

- Treat every export as hostile. Tool names and text can contain anything, including
  terminal escapes and text that imitates MCPstet's own output.
- Read untrusted JSON only with `encoding/json/v2` and `encoding/json/jsontext`.
- Do not change the bytes of a fingerprint, a digest or a baseline file without a new
  `formatVersion`. The golden vectors in the design and the tests pin them.
- Add a test for every bug fix, and a fixture under `testdata` when the bug needs a
  real export.
- Only `internal/guard` may start programs, and `internal/page/browser.go` the browser. Only
  `cmd/mcpstet/guard.go`, `review.go` and `check.go` may import `internal/guard`. Only `internal/page/page.go` may import
  `net` and `net/http`, to serve the review to this computer, never as a client. `internal/ability` may import only
  `internal/catalog`, `internal/diff`, `internal/risk`, `internal/words` and the standard
  library, but not `os`. `TestImportRules` and `TestPageOnlyServes` check this.
- New dependencies need a strong reason. Today there are two, both from `golang.org/x`.
  A new one also needs its license in [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt),
  which ships with the binaries.

## Pull requests

- Keep each pull request to one change, and say what you tested.
- Use [Conventional Commits](https://www.conventionalcommits.org/) for the title, such
  as `fix: escape U+2066 in JSON reports`.
- Add a line to the Unreleased section of [CHANGELOG.md](CHANGELOG.md) when users will
  notice the change.

## Releasing

For maintainers, with `0.2.0` standing for the new version:

1. In [CHANGELOG.md](CHANGELOG.md), move the Unreleased entries under `0.2.0` and the
   date, and update the links at the bottom.
2. Set the four version fields in `cmd/mcpstet/winres/winres.json` (`0.2.0.0` under
   `fixed`, `0.2.0` under `info`), then run `go generate ./cmd/mcpstet`.
3. Replace `0.1.0` in the README's install and CI examples. For the first release after
   the account was renamed, also change `--repo achuong10/mcpstet` to
   `--repo alx-chuong/mcpstet` in the `gh attestation verify` example, and remove the
   sentence about the original repository name. Keep that line as it is until then: only
   the old name verifies v0.1.0.
4. Merge, then run the checks on macOS, which CI leaves out: `gh workflow run mac.yml`.
   Wait until they pass. GitHub can take a while to find a free machine.
5. Tag the merge commit: `git tag v0.2.0 && git push origin v0.2.0`.

The release workflow runs the macOS checks again and stops if they fail. It then checks
that the binary and the Windows version resource carry the tag's version, builds the
archives into a draft release, attests them and then publishes the release.

It also writes the files for Homebrew and winget, but sends them nowhere. Each time, the
maintainer decides whether to publish them:

1. Download `packages` from the workflow run: `gh run download <run> -n packages`.
2. Homebrew: copy `homebrew/mcpstet.rb` to `Formula/mcpstet.rb` in
   [homebrew-tap](https://github.com/alx-chuong/homebrew-tap), then try
   `brew install alx-chuong/tap/mcpstet` on macOS. It must start without a warning.
3. winget: run `winget validate --manifest winget`, try the files on Windows, then open a
   pull request that adds them to `manifests/a/alx-chuong/mcpstet/0.2.0/` in
   [winget-pkgs](https://github.com/microsoft/winget-pkgs).
4. Name a way to install in the README only after it worked on a clean computer.

By contributing, you agree that your work is licensed under the
[Apache License 2.0](LICENSE).

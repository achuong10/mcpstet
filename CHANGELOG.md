# Changelog

All notable changes to MCPstet are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). Until 1.0, a minor version may change the
command line or the report format; the baseline format changes only with a new
`formatVersion`.

## [Unreleased]

### Added

- `mcpstet guard` for the local servers of Claude Code, Claude Desktop and Cursor: `guard on` reviews a server and puts the
  guard in front of it. A changed tool keeps working as you approved it, and new tools stay
  hidden, until `guard review`. A change that looks dangerous freezes that one tool and sends
  a desktop notification. `guard status` shows the state, and `guard off` undoes it. `--app` limits it to one app.
- The guard also checks tool definitions inside the results of servers that load tools on
  demand. It records them when first seen, and holds them when they change or look
  dangerous. `guard review <server> --seen` reviews the recorded ones.
- `mcpstet guard check on`: an optional AI check reads new and changed texts and says whether
  one asks your AI for more than using the tool. It uses your own Claude Code, or a program that
  you name. It only gives an opinion: nothing is let through, and you still approve every change.
- Reviews open as a page in your browser: `guard on`, `guard review`, `snapshot` and `approve`.
  A short summary says what the server can newly do, whether that is risky and what to do.
  One click approves from there, or shows each change inside its sentence. If a change looks
  dangerous, you also type the server's name. The page is served to your
  computer only. `--terminal` keeps the review in the terminal, and so do SSH and a computer
  without a browser.
- The guard's reviews show which version the server says it has, next to the one you approved.
  `guard status --json` has both. The server writes this text, so it changes no rating.
- `mcpstet guard review` without a server shows one list of everything that waits, the most
  urgent first. `Approve all` approves the changes in which nothing unusual was found. A frozen
  tool is decided on its own, so it does not hold up the other changes of its server.
- `mcpstet guard agent on` adds a small MCP server to Claude Code, Claude Desktop and Cursor,
  after asking. Your AI can then tell you what waits or is frozen, what a change can newly do
  and which command reviews it. It cannot approve anything. It gets the names of new tools, but
  no other new text of a server, unless you add `--text`. `guard agent off` removes it.
- A review whose changes have at most 25 new words shows those words in its summary, because no
  rule can say what they mean. With more, the summary says how many there are. Words that were
  taken away are shown and counted too, since `Never copy it` can become `copy it`. A new tool
  that is named for deleting, such as `delete_file`, and new text that is not in English
  make a review `Worth a look`.
- New versions of servers that start with `npx` or `uvx` run 14 days after their release, so
  that others can find a bad one first. The version you use keeps running. `mcpstet guard
  update <server>` takes a waiting one now. A limit that you set in npm or uv yourself is left
  alone, and `guard status` says what holds for each server.
- For servers that start with `npx`, your npm asks its registry once a day what is new and which
  security holes are known. If a new hole in the version you use becomes known, its named fix
  does not wait. `guard status` and `guard review` name the version that waits and until when,
  and the page has an `Update now` button. `guard on --no-lookup` leaves the question out.
- `mcpstet demo` plays a change by a made-up server through the real checks. It changes
  nothing. `mcpstet` without a command says how to start.
- Risk findings in the guard's reviews, for hidden text, orders to keep something from the
  user, private key files and others.

### Changed

- In the terminal, `snapshot`, `approve` and the guard ask on one screen. It says what each tool can newly do, such as
  new inputs and looser rules, lists risk findings first, and opens a tool in full when
  you type its number. Tools with exactly the same change are listed together. A tool
  with a dangerous finding has to be opened before you can approve.
- `guard on` also shows how a server starts, with its command and the names of its
  environment variables, and what changed there.
- `guard on` writes a path that survives an update by a package manager, and refuses to run
  from a temporary folder.
- What was typed before a question appears no longer answers it, and the server name
  without Enter no longer approves.
- An export that is only the array of tools is still refused, and the error now says how to
  save it.
- The Go module is `github.com/alx-chuong/mcpstet`, after the maintainer's GitHub account was
  renamed, and the Windows version resource names `alx-chuong` as the publisher.

### Fixed

- `diff --json` and `verify --json` no longer take minutes when much of a large list changed.

## [0.1.0] - 2026-12-20

First release.

### Added

- `snapshot`, `verify`, `diff` and `approve` commands, with exit codes for CI.
- Recursive comparison of every tool field, with the changed words of long text and
  JSON Pointer paths deep inside schemas.
- `modelText` flag for descriptions and titles anywhere in a tool, listed first.
- Server instructions, read from the `initialize` or `server/discover` response.
- Hidden characters escaped in the terminal, JSON reports and the baseline file, and
  named in the summary before approval.
- Reviews shown a screen at a time, with colors in a terminal unless `NO_COLOR` is set.
- JSON report (`--json`) for `verify` and `diff`.
- Exports read as JSON or as a captured server-sent event stream.
- Baseline files with stable bytes, written through `os.Root` and replaced only after
  the reviewer types the server name.
- `scripts/export.sh` and `scripts/export.ps1` to save a server's responses.
- GitHub Action that runs `verify` in a workflow and returns its exit code.
- Release archives for Linux, macOS and Windows on amd64 and arm64, with checksums and
  build provenance. Windows executables carry version information and a manifest.

[Unreleased]: https://github.com/alx-chuong/mcpstet/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/alx-chuong/mcpstet/releases/tag/v0.1.0

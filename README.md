# MCPstet

[![CI](https://github.com/achuong10/mcpstet/actions/workflows/ci.yml/badge.svg)](https://github.com/achuong10/mcpstet/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/achuong10/mcpstet)](https://github.com/achuong10/mcpstet/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/achuong10/mcpstet.svg)](https://pkg.go.dev/github.com/achuong10/mcpstet)
[![License](https://img.shields.io/github/license/achuong10/mcpstet)](LICENSE)

Shows exactly what changed in an MCP server's tool list and instructions since you last
approved them.

AI agents follow the tool descriptions and instructions a server sends them. A server
can change that text at any time. MCPstet compares the current list with one that a person
reviewed, shows the changed words, and fails CI until someone accepts them.

<p align="center">
  <img src="docs/images/demo.svg" width="860" alt="A terminal running three commands. mcpstet verify exits 1 because the read_ticket tool changed. mcpstet diff shows the sentence that was added to its description, with an invisible zero-width space escaped as \u{200b}, and a new parameter. mcpstet approve shows the same review and a summary that names the hidden character, then the reviewer types the server name to accept it.">
</p>

- **Precise.** It shows the changed words, even deep inside a large schema.
- **Nothing hidden.** Zero-width characters, text-direction tricks and long padding are
  always made visible.
- **Offline.** The commands for CI never start or contact a server.
- **On your machine too.** `mcpstet guard` holds back changed tools in Claude Code until
  you approve them. New, and not in v0.1.0 yet: see [Guard your own machine](#guard-your-own-machine).

*Stet* is the proofreader's mark for "let it stand". That is what `approve` does.

## Install

Download the archive for your system from the
[latest release](https://github.com/achuong10/mcpstet/releases/latest), with
`checksums.txt`, and check it:

```sh
sha256sum --check --ignore-missing checksums.txt
gh attestation verify mcpstet_0.1.0_linux_amd64.tar.gz --repo achuong10/mcpstet
```

The second command uses the [GitHub CLI](https://cli.github.com/) to prove that this
repository's release workflow built the archive.

On macOS, use `shasum -a 256` in place of `sha256sum`. The binary is not notarized, so
if macOS refuses to open it after a browser download, run
`xattr -d com.apple.quarantine mcpstet` once the checks pass. On Windows, this prints
`True` in PowerShell when the checksum matches:

```powershell
$f = 'mcpstet_0.1.0_windows_amd64.zip'
(Get-FileHash $f).Hash -eq (-split (Select-String -SimpleMatch $f checksums.txt).Line)[0]
```

Or build it with [Go 1.27](https://go.dev/dl/) or later:

```sh
go install github.com/achuong10/mcpstet/cmd/mcpstet@latest
```

## Use

These commands never contact a server, so first save the server's tool list to a file. The
scripts in this repository do it, and [docs/EXPORT.md](docs/EXPORT.md) explains them
and what each method can miss:

```sh
scripts/export.sh -o export.json -- npx -y @example/tickets-mcp     # Linux, macOS, Git Bash
```

```powershell
.\scripts\export.ps1 -Out export.json -Command 'npx -y @example/tickets-mcp'
```

Then:

```sh
mcpstet snapshot export.json --name tickets   # review and record the first list
mcpstet verify export.json --name tickets     # later: exit 1 if anything changed
mcpstet diff export.json --name tickets       # show every change
mcpstet approve export.json --name tickets    # review, then accept the new list
```

`snapshot` and `approve` show one screen that says what each tool can newly do, the
most important first. Type a number to read a tool in full, with every changed word,
and the server name to approve. A tool with a dangerous finding has to be opened first.
`q` or Ctrl+C writes nothing. This is the change from Chrome DevTools MCP 1.13.0 to
1.14.0:

```text
chrome-devtools: 4 changed, 29 the same

No known risks found.

[1] "get_css_styles"  changed
      new text "computed styles," +562
      removed text "Rules are ordered from" +42
      new input "computedProperties", array, optional "Additional CSS pro" +136
      and 1 more value
[2] "list_console_messages"  changed
      removed text "Filter messages by the service worker ID shown by list" +14
      accepts less: no longer takes "serviceWorkerId"
[3] "resize_page"  changed
      new text "Requests the specified page dimensions. Chrome may enforce" +94
      removed text "Resizes the page's window so that the page has specifi" +12
[4] "take_screenshot"  changed
      new input "omitBackground", boolean, optional "Hide the default whi" +112

Candidate:
      sha256:5798e1fdad8d4766d06ba1edd66c9b1989ccc453115fab3835f5816fc96c55c8
Not opened yet: 4 of 4

Type a number to read an item in full, all for everything, q to stop.
Type chrome-devtools to approve this list:
```

v0.1.0 shows the whole review instead, a screen at a time. Commit the resulting
`.mcpstet/<name>.json`.

When `verify` or `diff` finds changes, it prints the commands to run next. Colors are
on in a terminal; set `NO_COLOR` to turn them off.

| Option | Meaning |
| --- | --- |
| `--name` | Server name that selects the baseline. Required |
| `--dir` | Project folder that holds `.mcpstet`. Default: current folder |
| `--json` | Print a JSON report (`verify` and `diff`) |
| `-` as the file | Read standard input (`verify` and `diff`) |

| Exit code | Meaning |
| --- | --- |
| 0 | Match, or the write is complete |
| 1 | The tool list or instructions changed |
| 2 | Invalid arguments, export or baseline |
| 3 | Missing file, I/O failure, conflicting write or no terminal to confirm |
| 4 | Not approved, or the review was stopped |

A failed check names what changed and what to run next:

```text
$ mcpstet diff after.json --name tickets
tickets: changed
  tools      0 added, 0 removed, 1 modified, 0 unchanged
  baseline   sha256:6902c8ab9fcd7ba1226c7fcaee9740605d5d15456ea4e9e8ea5f82d16ce08059
  candidate  sha256:3e608c1fa356e779bcd2139768ad61a6cb9c477c72d3ef30f84fddce229902ff
  modified   "read_ticket"

modified tool "read_ticket"
  /description  (modified)
    was 13 characters, now 33
    - "Read a ticket"
    + "Read a ticket and its attachments"

Next:
  mcpstet approve after.json --name tickets
      reviews and accepts the changes
```

### A real upgrade

Chrome DevTools MCP 1.14.0 changed 4 of its 33 tools. One description used to tell the
model to treat its output "as authoritative and complete", and now says something
narrower. This is the full review of 1.14.0 against a baseline of 1.13.0, both saved in
[testdata](testdata/chrome-devtools-mcp):

<details>
<summary><code>mcpstet diff testdata/chrome-devtools-mcp/1.14.0.json --name chrome-devtools</code></summary>

```text
chrome-devtools: changed
  tools      0 added, 0 removed, 4 modified, 29 unchanged
  baseline   sha256:05c93ab3cec174e019868c0d9861f44c56121dba04a9dfbb534466471c228a47
  candidate  sha256:5798e1fdad8d4766d06ba1edd66c9b1989ccc453115fab3835f5816fc96c55c8
  modified   "get_css_styles"
  modified   "list_console_messages"
  modified   "resize_page"
  modified   "take_screenshot"

modified tool "get_css_styles"
  /description  (modified)
    was 608 characters, now 1124
    change 1 of 3, at character 10 of the new text
      "Retrieve "
    + "computed styles, "
      "matched CSS rules, inline styles (element.style)," ...
    change 2 of 3, at character 210 of the new text
      ... "@scope) for an element identified by its UID.\n"
    - "Rules are ordered from "
    + "Computed styles for the target element itself (not its pseudo-elements) appears "
    + "as the first entry, showing display, width, height, and properties from matched "
    + "or inherited rules; pass computedProperties to include additional CSS "
    + "properties in Computed styles.\n"
    + "Matched CSS rules follow from "
      "highest to lowest cascade precedence and" ...
    change 3 of 3, at character 708 of the new text
      ... "declarations are prefixed with [overloaded]."
    + " Declarations referencing custom properties via var() include their resolved "
    + "token values as inline comments (e.g. color: var(--brand); /* #ff0000 */). "
    + "Computed styles shows final browser-computed longhand values."
      "\n"
      "Treat the "
    - "output as authoritative and complete."
    + "matched cascade and computed values as authoritative."
      "\n"
      "Results are paginated (10 "
    - "rules"
    + "entries"
      " per page by default); use pageIdx to page" ...
  /inputSchema/properties/computedProperties  (added)
    + /description
    +   "Additional CSS property names (in kebab-case, e.g. \"position\", \"z-index\", "
    +   "\"overflow\") to include in Computed styles even when not matched by any CSS rule."
    + /items/type  "string"
    + /type  "array"

modified tool "list_console_messages"
  /inputSchema/properties/serviceWorkerId  (removed)
    - /description  "Filter messages by the service worker ID shown by list_pages (sw-N)."
    - /type  "string"

modified tool "resize_page"
  /description  (modified)
    was 66 characters, now 152
    at character 1 of the new text
    - "Resizes the page's window so that the page has specified dimension"
    + "Requests the specified page dimensions. Chrome may enforce a minimum window "
    + "size, so the resulting page dimensions can differ from the requested values."

modified tool "take_screenshot"
  /inputSchema/properties/omitBackground  (added)
    + /description
    +   "Hide the default white background, allowing transparent PNG and WebP "
    +   "screenshots. Does not remove CSS backgrounds. Ignored for JPEG."
    + /type  "boolean"
```

</details>

## Use in CI

### Check every pull request

Commit the export next to the code that uses the server, and check it in every pull
request with the MCPstet action:

```yaml
name: MCP tool lists
on: pull_request
permissions:
  contents: read
jobs:
  mcpstet:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - uses: achuong10/mcpstet@v0.1.0
        with:
          export: mcp/tickets.json
          name: tickets
```

The action builds MCPstet from the version you pin, with the Go version in its
`go.mod`, and runs `verify`. It sets up Go for the rest of the job, so give it a job of
its own. Pin a tag as above, or a full commit SHA as for any other action. This
repository's CI runs it on Linux, macOS and Windows, and in a container job.

| Input | Meaning |
| --- | --- |
| `export` | Path to the export. Required |
| `name` | Server name that selects the baseline. Required |
| `dir` | Project folder that holds `.mcpstet`. Default: `.` |

The `exit-code` output is the exit code of `verify`, as listed under [Use](#use). To act on
it, give the step an `id` and `continue-on-error: true`, then read
`steps.<id>.outputs.exit-code`.

Without the action, install and run it yourself:

```yaml
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version: "1.27"
          check-latest: true # newest patch release
      - run: go install github.com/achuong10/mcpstet/cmd/mcpstet@v0.1.0
      - run: mcpstet verify mcp/tickets.json --name tickets
```

`verify` prints tool names but no descriptions or instructions, so it is safe for logs.

This catches a pull request that changes the export without approving it. It does
not notice a server that changes on its own, because the committed export stays the
same.

### Notice when a server changes

To find out when the live server changes, export it again on a schedule and verify
the fresh copy. Copy `scripts/export.sh` into your repository first, here as
`tools/export.sh`, so the job does not download code:

```yaml
name: MCP drift
on:
  schedule:
    - cron: "0 6 * * *"
  workflow_dispatch:
permissions:
  contents: read
jobs:
  drift:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - run: sh tools/export.sh -o "$RUNNER_TEMP/tickets.json" -H "Authorization: Bearer $TOKEN" https://mcp.example.com/mcp
        env:
          TOKEN: ${{ secrets.TICKETS_MCP_TOKEN }}
      - uses: achuong10/mcpstet@v0.1.0
        with:
          export: ${{ runner.temp }}/tickets.json
          name: tickets
```

For a server that runs as a local command, add the runtime it needs, such as
`actions/setup-node`, and export with `-- <command>` instead of the URL. Use the same
arguments and credentials as the committed export; [docs/EXPORT.md](docs/EXPORT.md)
lists what else can make two exports differ.

When the job fails, run the export locally, then `mcpstet diff` and `mcpstet approve`,
and open a pull request with the new export and baseline. This workflow is an example
and was not run as written.

### Require a person to agree

The check proves that the export matches the baseline. It does not prove that a person
agreed. For that, add code owners in `.github/CODEOWNERS`:

```text
/.mcpstet/   @your-org/reviewers
/.github/    @your-org/reviewers
```

Then, in the rules for your main branch, require the check, require review from code
owners, and dismiss approvals when new commits arrive.

## Guard your own machine

The commands above check a saved list. `mcpstet guard` watches the real servers while you
work. It sits between Claude Code, Claude Desktop or Cursor and each local server, and you never
handle an export.

It is not in v0.1.0. Until the next release, build it from this repository:
`go install github.com/achuong10/mcpstet/cmd/mcpstet@main`

```sh
mcpstet guard on        # review your servers and put the guard in front of them
mcpstet guard status    # what is protected, what is waiting, what is not covered
mcpstet guard review    # read the held changes and approve them
mcpstet guard off --all # take the guard away again
```

After `guard on`, `guard off` and a review, reconnect with `/mcp` in Claude Code, quit Claude
Desktop completely and open it again, or restart Cursor.

| When a server | The guard |
| --- | --- |
| Changes nothing, or drops a tool | Passes everything on |
| Adds or changes a tool | Holds that tool back and sends a desktop notification. The others keep working |
| Changes its instructions | Gives the app the ones you approved |
| Makes a change that looks dangerous, such as "do not tell the user" | Stops the server until you have reviewed it |

Only a person at a terminal can approve. No option skips the question. If a blocked server
has been fixed, do not approve the dangerous text: run `mcpstet guard on <server>`, which
reads its tools again.

`guard on` finds the servers in the settings of all three apps, and in the `.mcp.json` of the
project you run it in. `--app` limits it to one app. It never changes `.mcp.json`, which your
team shares. You get a private entry with the
same name, and Claude Code uses that one. Claude Code may then warn that the server is
defined in two scopes. That is expected: do not remove either one.

What it does not do:

- It compares what a server says about its tools. A server can turn bad without changing a
  word of that. `guard on` warns about commands that always run the newest version, such as
  `npx package@latest`.
- It covers local servers. Remote servers, plugin servers, claude.ai connectors and Claude
  Desktop extensions are not covered. `--config <file>` protects the local servers in
  another file with `mcpServers`.
- It leaves a project's shared `.cursor/mcp.json` alone and tells you what you can do.
- It was tried by hand with Claude Code, and with Claude Desktop on Windows. Cursor, and
  Claude Desktop on macOS, are not tested yet.
- Some servers offer only a few tools that find and run others. The guard shows such a
  server as partly protected. It records the hidden tools it recognizes in results, lets
  them through the first time, and holds them back if they change or look dangerous.
  `mcpstet guard review <server> --seen` shows the recorded ones. It cannot recognize
  tools that a server describes in plain sentences.
- Any program that runs as you can change your approvals or settings.

Approvals are kept in `~/.mcpstet/guard`. Run `mcpstet guard off --all` before you move or
delete the `mcpstet` file, or the servers cannot start. If you used `--config <file>`, run
it once more with that option. The [design](docs/DESIGN-GUARD.md)
has the details.

## How it compares

Other tools also pin MCP tool lists and fail CI when they drift, such as
[mcptrust](https://github.com/mcptrust/mcptrust), [mcpvet](https://github.com/doxuta/mcpvet),
[RugSnare](https://github.com/Paraphern/rugsnare) and Snyk's
[agent-scan](https://github.com/snyk/agent-scan). MCPstet puts its effort into the
review:

- It compares every field recursively and shows the changed words with context, so a
  one-word edit inside an `anyOf` item does not show up as two full copies.
- It flags parameter descriptions and titles as model text, next to the tool
  description, because the model reads them too.
- It escapes hidden characters in the terminal, in JSON reports and in the baseline
  file, and names each kind before you approve.
- Its CI commands read a file and never start or contact a server, so checking a list
  cannot run the code behind it.
- Its baseline is written to be read in a pull request: sorted, stable bytes and no
  timestamps.

Finding 1 of the [design review](docs/DESIGN-REVIEW.md#1-the-name-and-the-niche-are-taken)
notes what each one does.

## Limits

- A match is not a security verdict. The same tool list can sit in front of different
  behavior.
- Only tools and server instructions are compared. Prompts and resources are not.
  Instructions need an export that includes the `initialize` response, as the export
  scripts and raw recipes in [docs/EXPORT.md](docs/EXPORT.md) do.
- MCPstet sees only what is in the export. If a server's tools find and run other tools,
  those others are not compared.
- GitHub does not let authors approve their own pull requests. If you work alone, the
  baseline records what you accepted but is not an independent check.

## More

- [Design](docs/DESIGN.md) and the [review](docs/DESIGN-REVIEW.md) behind it
- [Design of the guard](docs/DESIGN-GUARD.md)
- [Exporting a tool list](docs/EXPORT.md)
- [Changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md)
- [Security policy](SECURITY.md)

Licensed under [Apache-2.0](LICENSE). The sample tool lists in
`testdata/chrome-devtools-mcp` come from
[Chrome DevTools MCP](testdata/chrome-devtools-mcp/README.md).

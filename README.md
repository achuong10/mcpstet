# MCPstet

Shows exactly what changed in an MCP server's tool list and instructions since you last
approved them.

AI agents follow the tool descriptions and instructions a server sends them. A server
can change that text at any time. MCPstet compares the current list with one that a person
reviewed, shows the changed words, and fails CI until someone accepts them.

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

- **Precise.** It shows the changed words, even deep inside a large schema.
- **Nothing hidden.** Zero-width characters, text-direction tricks and long padding are
  always made visible.
- **Offline.** It never starts or contacts a server.

*Stet* is the proofreader's mark for "let it stand". That is what `approve` does.

> **Status:** v0.1 works, and its tests pass on Linux, macOS and Windows. It is not released yet.

## Install

Needs [Go 1.27](https://go.dev/dl/) or later:

```sh
go install github.com/achuong10/mcpstet/cmd/mcpstet@latest
```

Until the first release, `@latest` installs the newest commit on `main`. Pin a
tagged version once one exists.

## Use

MCPstet never contacts a server, so first save the server's tool list to a file. The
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

`snapshot` and `approve` show the review in the terminal, a screen at a time when it
is long: Enter shows more, `q` skips to the summary. The summary right before the
question lists hidden characters by name and any external schema references. Type
the server name to approve. Any other answer, or Ctrl+C, writes nothing. Commit the
resulting `.mcpstet/tickets.json`.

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
| 4 | Not approved: the answer was not the server name, or the review was stopped |

## Use in CI

### Check every pull request

Commit the export next to the code that uses the server, and check it in every pull
request:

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
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version: "1.27"
      - run: go install github.com/achuong10/mcpstet/cmd/mcpstet@latest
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
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version: "1.27"
      - run: go install github.com/achuong10/mcpstet/cmd/mcpstet@latest
      - run: sh tools/export.sh -o "$RUNNER_TEMP/tickets.json" -H "Authorization: Bearer $TOKEN" https://mcp.example.com/mcp
        env:
          TOKEN: ${{ secrets.TICKETS_MCP_TOKEN }}
      - run: mcpstet verify "$RUNNER_TEMP/tickets.json" --name tickets
```

For a server that runs as a local command, add the runtime it needs, such as
`actions/setup-node`, and export with `-- <command>` instead of the URL. Use the same
arguments and credentials as the committed export; [docs/EXPORT.md](docs/EXPORT.md)
lists what else can make two exports differ.

When the job fails, run the export locally, then `mcpstet diff` and `mcpstet approve`,
and open a pull request with the new export and baseline. These workflows are
examples and were not run as written.

### Require a person to agree

The check proves that the export matches the baseline. It does not prove that a person
agreed. For that, add code owners in `.github/CODEOWNERS`:

```text
/.mcpstet/   @your-org/reviewers
/.github/    @your-org/reviewers
```

Then, in the rules for your main branch, require the check, require review from code
owners, and dismiss approvals when new commits arrive.

## Limits

- A match is not a security verdict. The same tool list can sit in front of different
  behavior.
- Only tools and server instructions are compared. Prompts and resources are not.
  Instructions need an export that includes the `initialize` response, as the export
  scripts and raw recipes in [docs/EXPORT.md](docs/EXPORT.md) do.
- MCPstet sees only what is in the export.
- GitHub does not let authors approve their own pull requests. If you work alone, the
  baseline records what you accepted but is not an independent check.

## More

- [Design](docs/DESIGN.md) and the [review](docs/DESIGN-REVIEW.md) behind it
- [Security policy](SECURITY.md)

Licensed under [Apache-2.0](LICENSE). The sample tool lists in
`testdata/chrome-devtools-mcp` come from
[Chrome DevTools MCP](testdata/chrome-devtools-mcp/README.md).

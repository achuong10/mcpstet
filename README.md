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
```

- **Precise.** It shows the changed words, even deep inside a large schema.
- **Nothing hidden.** Zero-width characters, text-direction tricks and long padding are
  always made visible.
- **Offline.** It never starts or contacts a server.

*Stet* is the proofreader's mark for "let it stand". That is what `approve` does.

> **Status:** v0.1 works, and its tests pass on Linux, macOS and Windows. It is not released yet.

## Install

Needs [Go 1.27](https://go.dev/dl/) or later. From a clone of this repository:

```sh
go install ./cmd/mcpstet
```

## Use

First save the server's tool list to a file. [docs/EXPORT.md](docs/EXPORT.md) has tested
recipes for local and HTTP servers, and what each one can miss.

```sh
mcpstet snapshot export.json --name tickets   # review and record the first list
mcpstet verify export.json --name tickets     # later: exit 1 if anything changed
mcpstet diff export.json --name tickets       # show every change
mcpstet approve export.json --name tickets    # review, then accept the new list
```

`snapshot` and `approve` ask you to type the server name in a terminal. Commit the
resulting `.mcpstet/tickets.json`.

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
| 3 | Missing file, I/O failure, conflicting write or no confirmation |

## Use in CI

Commit the export next to the code that uses the server, and check it in every pull
request:

```yaml
- run: mcpstet verify mcp/tickets.json --name tickets
```

`verify` prints tool names but no descriptions or instructions, so it is safe for logs.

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
  Instructions need an export that includes the `initialize` response, as the raw
  recipes in [docs/EXPORT.md](docs/EXPORT.md) do.
- MCPstet sees only what is in the export.
- GitHub does not let authors approve their own pull requests. If you work alone, the
  baseline records what you accepted but is not an independent check.

## More

- [Design](docs/DESIGN.md) and the [review](docs/DESIGN-REVIEW.md) behind it
- [Security policy](SECURITY.md)

Licensed under [Apache-2.0](LICENSE). The sample tool lists in
`testdata/chrome-devtools-mcp` come from
[Chrome DevTools MCP](testdata/chrome-devtools-mcp/README.md).

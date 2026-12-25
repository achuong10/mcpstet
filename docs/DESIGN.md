# MCPstet | Design for v0.1

**Released as v0.1.0 · Go 1.27+ CLI · Contacts no other computer · Apache-2.0**

A developer who approved five MCP tools on Monday should be able to tell exactly what changed on Friday. MCPstet compares an exported tool list with a reviewed baseline. The first release succeeds when a reviewer can spot a one-line description change, block it in CI and deliberately accept it.

The name comes from *stet*, the proofreader's mark for "let it stand".

Other tools already detect drift in MCP servers. This one competes on the review itself:

- The diff shows the changed words, even deep inside a large schema.
- Hidden characters are always made visible.
- `snapshot`, `verify`, `diff` and `approve` never start or contact a server. Only [`mcpstet guard`](DESIGN-GUARD.md), added after v0.1, does.

This is the third draft. It applies the [design review](DESIGN-REVIEW.md) and what building v0.1 taught us.

## First working example

Save this synthetic export as `before.json`. Copy it to `after.json` and change only the description to “Read a ticket and its attachments”.

```json
{
  "tools": [
    {
      "name": "read_ticket",
      "description": "Read a ticket",
      "inputSchema": {
        "type": "object",
        "properties": {"id": {"type": "string"}},
        "required": ["id"]
      }
    }
  ]
}
```

```sh
mcpstet snapshot before.json --name tickets
mcpstet verify before.json --name tickets
mcpstet diff after.json --name tickets --json
mcpstet approve after.json --name tickets
mcpstet verify after.json --name tickets
```

Expected exit codes after confirming both writes are 0, 0, 1, 0, 0. The diff should identify one modified tool and one changed field. Keep this sequence as an end-to-end test.

## Getting an export

MCPstet does not create the export. [EXPORT.md](EXPORT.md) has two scripts that do, `scripts/export.sh` and `scripts/export.ps1`, the raw-response recipes they automate, and the official MCP Inspector. The scripts start or contact the server, so they are separate from the commands described here, which never do.

The raw response is the recommended one. Testing Inspector 2.19.0 and 2.20.0 showed that it silently drops tools that fail its schema check and removes fields it does not know. MCPstet cannot see what is missing from the file. The raw recipes also keep the `initialize` response, which holds the [server instructions](#server-instructions).

## Command contract

All commands take a file and a required logical server name. The name selects a baseline and cannot establish the server's identity.

| Command | Behavior | Writes |
| --- | --- | --- |
| snapshot | Display the initial inventory and digest, require confirmation, refuse an existing baseline | Create only |
| verify | Print counts and changed tool names | Never |
| diff | Show changed fields and old and new values | Never |
| approve | Display the full diff against an existing valid baseline and request confirmation | Replace only after review |

[`demo`](v0.2/demo.md#in-the-terminal-built) takes no file, name or options, writes no files, and exits 0 unless it gets an argument or cannot print. `mcpstet` without a command prints the first commands to try on stderr and exits 2.

| Flag or argument | Meaning |
| --- | --- |
| `--name` | Required server name |
| `--dir` | Project folder that holds `.mcpstet/`. Defaults to the working directory |
| `--json` | On `verify` and `diff`, print one JSON object on stdout |
| `--terminal` | On `snapshot` and `approve`, review [in the terminal](v0.2/review.md) and not in the browser. Not in v0.1.0 |
| `-` as the file | On `verify` and `diff`, read the export from standard input |

Flags work before or after the file. Go's `flag` package stops at the first positional argument, so parsing must resume after it.

Keep diagnostics on stderr. `verify` never prints descriptions, so it is safe for routine CI logs. Detailed diffs can contain sensitive text.

- **Next steps.** When `verify` or `diff` finds changes, stderr spells out the `diff` and `approve` commands for the same file, name and folder. A missing baseline names the `snapshot` command, and a written baseline says to commit it. `--json` prints no hints.
- **Errors.** Say which file failed: `export.json: the export is empty`. Give a line and column for invalid JSON, say a file that ends early may be cut off, and recognize a log line or an HTML page. Suggest the closest option for a mistyped flag, and an allowed server name for a rejected one.
- **Colors.** Only in a terminal, and never with `NO_COLOR` or `TERM=dumb`. Removed lines red, added lines green, headings bold, a summary finding above zero yellow. Colors follow how a line starts, which is always MCPstet's own. Windows consoles get escape sequences turned on, and no colors if that fails. JSON is never colored.

| Exit | Meaning |
| --- | --- |
| 0 | Match, completed write or approval with no changes |
| 1 | Valid comparison found changes |
| 2 | Invalid arguments, invalid data or corrupted baseline |
| 3 | Missing file, refused link, I/O failure, conflicting write or no terminal to confirm |
| 4 | Not approved: the answer was not the server name, or the reviewer stopped the review |

## JSON report

Report for the fixture above:

```json
{
  "formatVersion": 2,
  "server": "tickets",
  "status": "changed",
  "baselineDigest": "sha256:6902c8ab9fcd7ba1226c7fcaee9740605d5d15456ea4e9e8ea5f82d16ce08059",
  "candidateDigest": "sha256:3e608c1fa356e779bcd2139768ad61a6cb9c477c72d3ef30f84fddce229902ff",
  "counts": {"added": 0, "removed": 0, "modified": 1, "unchanged": 0},
  "changes": [
    {
      "tool": "read_ticket",
      "kind": "modified",
      "path": "/description",
      "category": "description",
      "modelText": true,
      "before": "Read a ticket",
      "after": "Read a ticket and its attachments"
    }
  ]
}
```

| Field | Contract |
| --- | --- |
| formatVersion | 2. Version 1 was never released |
| status | `match` or `changed` |
| baselineDigest, candidateDigest | Catalog digests, defined below. The reviewer can check that the list they approve is the list CI saw |
| counts | Tools, not fields. A tool counts once however many fields changed |
| kind | `added`, `removed` or `modified`. Describes the value at `path` |
| path | JSON Pointer relative to the tool. Empty means the whole tool |
| category | `tool` for an empty path. Otherwise from the top-level field: `description`, `input schema`, `output schema`, `annotations` or `other` |
| modelText | True when either side is, or contains, a string under a `description` or `title` key |
| before, after | Full values. Omit an absent side, so an explicit null stays distinct from a missing field |

- `modelText` exists because a model reads parameter descriptions just as it reads the tool description. Check that the value is a string, since a parameter can itself be named `description`.
- `verify --json` prints the same object without `before` and `after`.
- When the server instructions changed, the report also has an `instructions` entry. See [Server instructions](#server-instructions).
- On exit 2 or 3, stdout stays empty.

## Input and comparison rules

1. **Envelope.** Accept one UTF-8 JSON object, with or without a byte order mark, or two responses as described in [Server instructions](#server-instructions). The complete `tools` array may be at the top level or under `result`. Envelope keys match exactly, including case.

   | Reject when | Note |
   | --- | --- |
   | `tools` is missing or null, or the file has both `tools` and `result` | An empty list is valid and can mean every tool was removed |
   | `error` is present, or `jsonrpc` is present and not `2.0` | `jsonrpc` itself is optional, because Inspector's `--format json` omits it |
   | `resultType` is present and not `complete` | Older servers omit it |
   | `nextCursor` is present and not null | An empty string is a real cursor. The exporter must combine pages first |
   | The file is UTF-16 | Detect it and name the fix in the error |
   | The file is a JSON array | A list alone has no `nextCursor`, so it could be one page of a longer list. The error names the fix: `the export is a JSON array; if it is the list of tools, save it as {"tools": [...]}, or save the server's whole answer` ([decision 53](v0.2/decisions.md)) |

   **Event streams.** Most HTTP servers answer with a server-sent event stream, so a raw capture of the HTTP response is accepted too. A file is read as one when, after any byte order mark and blank lines, it starts with `data:`, `event:`, `id:`, `retry:` or `:`, which JSON cannot. Read it by the [WHATWG rules](https://html.spec.whatwg.org/multipage/server-sent-events.html#event-stream-interpretation) and, as MCP clients do, take only `message` events, which are also the events with no type. Each one must hold a JSON object that is a request, a notification or a response, under the parsing rules below, with nesting counted from the outside of the message. Skip requests and notifications. One response must remain, or two as described in [Server instructions](#server-instructions), and each is then read as above.

   | Reject an event stream when | Note |
   | --- | --- |
   | It has no response, or more than two | Save the answers to `initialize` and `tools/list` only |
   | A `message` event is not one JSON object, or has both or neither of `method` and `result` or `error` | It is not a valid JSON-RPC message |
   | It stops before the blank line that ends an event | A cut-off capture must not be read in part |
   | A line starts with `{` | JSON saved after the stream. The WHATWG rules would skip it silently |

2. **Parsing.** Use `encoding/json/v2` and `encoding/json/jsontext`. They reject duplicate keys, invalid Unicode and trailing values, and match keys exactly. Do not read untrusted input with `encoding/json`. It keeps the last duplicate key, silently replaces invalid Unicode and matches struct keys without regard to case.
3. **Structure.** Reject duplicate or empty tool names, and a missing or non-object `inputSchema`. `outputSchema` may be absent, null or an object. Start with limits of 8 MiB per export, 2,000 tools and 64 nesting levels, counted from the outside of the file. Check size before reading and the rest during parsing. This is structural validation only.
4. **Matching.** Index by exact, case-sensitive name. Ignore envelope metadata and tool ordering. Preserve every field inside each tool, including extensions. A rename produces one removal and one addition.
5. **Encoding v1.** RFC 8785 key order and string escaping, with no whitespace. Numbers keep their original spelling, so 1 and 1.0 may trigger review. Array order is preserved. Any change to these bytes requires a new `formatVersion`. This call produces them:

   ```go
   v.Canonicalize(jsontext.CanonicalizeRawInts(false), jsontext.CanonicalizeRawFloats(false))
   ```

   Keep both options. Without them, large integers are rounded.
6. **Hashes.** A tool fingerprint is the SHA-256 of the encoded tool. The catalog digest is the SHA-256 of the encoded array of tools, sorted by the UTF-8 bytes of their names. With instructions, it also covers them, as described in [Server instructions](#server-instructions). Write both as `sha256:` and 64 lowercase hexadecimal digits.
7. **Comparison.** Compare differing tools recursively by sorted object keys. Compare arrays of equal length item by item, with paths such as `/inputSchema/properties/q/anyOf/1/description`. Report arrays of different lengths as one whole value. List changes by tool name, then by path, with object fields in key order and array items in index order. Report changes without inferring intent.

Golden vectors for the fixture, which `internal/catalog` tests check:

| Input | SHA-256 |
| --- | --- |
| `read_ticket` from `before.json` | `eb760f5ad338a87a55ed38d3ad9d9dd00ac3a30b992f999d6f04c3d0f72baa36` |
| `read_ticket` from `after.json` | `8d1292da93aa93e4f0cc19a05698b4c46f4ca9edd5c7e068d0786e6715030188` |
| Catalog from `before.json` | `6902c8ab9fcd7ba1226c7fcaee9740605d5d15456ea4e9e8ea5f82d16ce08059` |
| Catalog from `after.json` | `3e608c1fa356e779bcd2139768ad61a6cb9c477c72d3ef30f84fddce229902ff` |
| Empty list | `4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945` |
| Catalog from `instructions.json`, the `before.json` tool with instructions | `89c2d83f02c71b68ca4c2cd7f0c5a891d8d305ebfd20b3e1b053867355f0d9a4` |

## Display rules

These rules apply to the review screen. They are the main reason to use this tool. Every command that asks does it on [a page in the browser](v0.2/page.md), or on [one screen](v0.2/review.md) in the terminal. Its full view of an item follows these rules too, but breaks its own rows at the width of the terminal.

**Hidden characters.** Escape a character when this is true:

```go
!strconv.IsPrint(r) || r == 0x2800 ||
	unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
```

- This covers control characters, text-direction overrides, zero-width characters, Unicode tags and blank letters.
- Apply it to human output, JSON reports and the baseline file. Leave the indentation and line breaks between JSON values alone.
- In JSON, write `\uXXXX`, using a surrogate pair above U+FFFF. The parsed value and its fingerprint stay the same.
- In human output, write `\u{202e}`. Quote values and show a literal backslash as `\\`, so real text cannot imitate an escape. A review names each kind it found, such as `RIGHT-TO-LEFT OVERRIDE (U+202E)`, up to four per location.
- Some emoji will show an escape because they use a variation selector.

**Changes.** In human output:

- List `modelText` changes first within each tool.
- For strings, show the changed words with some context, plus the old and new lengths. When little unchanged text separates two edits, show them as one change with that text in full, so context never includes changed words.
- For arrays of different lengths, list the added and removed items, and say if the rest changed order.
- For anything added or removed, list every value inside it with its path.
- Collapse runs of more than 20 blank characters to a count outside the quotes, so padding cannot push text off screen.
- Wrap text at 80 characters, preferring a break after a blank. Each piece is quoted, and only a piece that ends in `\n` ends a line of the text. A value that would make its line longer than 100 characters goes on the lines under its path.
- `snapshot` lists each tool's model text first and leaves out `/name`, which the heading shows quoted. A whole added or removed tool in a review is listed the same way. Both passes print as they go, so the size limit still stops early.
- `diff` ends with a summary: tool counts, the instructions change, model text changes, hidden characters with their locations and kinds, external schema references, and the candidate digest.

**Size.** Stop with exit 2 if a review or a JSON report would pass 64 MiB. Every value is listed with its full path, so one megabyte-long key with many children can turn a 5 MB export into terabytes of output. Indenting grows a deeply nested list many times over too, so check the size of the report and the baseline file while writing them, not after. The word comparison of one review has a fixed budget. Once it is spent, each further changed string shows as one change, so an export full of long strings cannot stall the review.

**Logs.** Tool names are untrusted. Print them quoted and after a prefix, never at the start of a line. GitHub Actions reads lines starting with `::` as commands, and `##[` followed by a command anywhere in a line. Human output writes the `[` of every `##[` as `\u{5b}`, and JSON reports as `\u005b`.

## Baseline file

Store `.mcpstet/<name>.json` under the project folder. Require names matching `^[a-z][a-z0-9_-]{0,62}$` and reject reserved device names.

| Field | Contract |
| --- | --- |
| formatVersion | Integer 1, or 2 when the file records instructions |
| server | Exact requested name |
| serverVersion | The version that the server gives about itself, at most 32 letters, digits, `.`, `-` and `+`. Optional, and only in the guard's own [`approved.json`](DESIGN-GUARD.md#data-built), never in the file of a project, so it needs no new format. Not part of any fingerprint or comparison. Text in another form counts as none |
| instructions | The server's instructions. Only in format 2, where it is required |
| tools | List of records with name, definition and fingerprint, sorted by the UTF-8 bytes of the name |

People will review this file in pull requests. Write it with two-space indentation, encoding v1 key order, LF line endings, a trailing newline and hidden characters escaped. It holds no timestamp, so the same tool list always produces the same file. Git records who approved it and when.

Recompute fingerprints when loading. They catch corruption and bad merges, not tampering. Reject unsupported versions, mismatched names, malformed records and duplicates. Allow up to 64 MiB and check the serialized size before writing.

## Writing and confirmation

**Storage.** Open the project folder with `os.Root`. Refuse `.mcpstet` unless `Lstat` reports a plain directory, and the baseline unless it reports a regular file. This catches Windows junctions, which do not carry Go's symlink flag. Do not check folders above the project, since some systems put a link there.

**snapshot.** Create the file exclusively, so an existing baseline is never replaced. Remove the file if a write fails. A crash can leave a partial file, which then loads as corrupted.

**approve.**

1. Parse the candidate once and display the review from that in-memory copy.
2. Take confirmation and bind it to `candidateDigest`.
3. Write the reviewed copy to a temporary file in the same folder.
4. Read the baseline again. Abort if it changed during the review.
5. Rename the temporary file over the baseline. On any abort, delete it.

Never reread the candidate to construct the approved data. A failed write must preserve the prior baseline. There is no lock. The gap between steps 4 and 5 is very small, and Git holds the history.

**Confirmation.** Both writes require an interactive terminal for input and output, detected with `golang.org/x/term`. The review opens [in the browser](v0.2/page.md#when-the-page-opens), with a summary first, and one click approves from there. A dangerous finding also needs the server name. In the terminal, the reviewer always types the server name. Pass confirmation in through an internal interface so tests can supply it. Do not add a public flag that skips it. An approval with no changes exits 0 without prompting or writing.

- **The review in the terminal.** `snapshot` and `approve` show [the summary](v0.2/quiet.md#the-summary-built) and then [one screen](v0.2/review.md#commands-at-the-prompt-built) and open an item when its number is typed. An item with a dangerous finding has to be opened first. The output cannot go to a pager, because stdout must be the terminal, and starting one would be a subprocess.
- **Refusal.** `q`, a third wrong input in a row, Ctrl+C or the end of input, also right after the name without Enter, writes nothing and exits 4.
- **Early input.** What was typed or pasted before a question is there is thrown away, so it cannot answer it. One goroutine reads a line for each question and never ahead. If the waiting input cannot be thrown away, the command stops with exit 3.

## Approval in CI

Check the export against the baseline **in the pull request**. Fail on every nonzero exit.

The check proves that the export matches the baseline. It does not prove that anyone accepted the change. Code-owner review does that:

```text
/.mcpstet/            @your-org/reviewers
/.github/             @your-org/reviewers
```

On the protected branch, require the check, require review from code owners, and dismiss approvals when new commits arrive. `/.github/` is covered because a pull request could otherwise edit the workflow or the owners file.

Do not compare against the baseline on `main`. When a server changes, that fails every pull request, including the one that updates the baseline.

GitHub does not let authors approve their own pull requests. In a one-person repository the baseline is a record of what was accepted, not an independent control. Say this in the README.

## Threat model and scope

The export is untrusted input. Trust the reviewer, executable, local OS and protected baseline.

- Anyone who can rewrite both the baseline and its hashes can defeat this check.
- A dishonest exporter can omit tools or present stale data.
- The question prevents accidents. It does not stop an AI agent that has a terminal, or one that controls the browser while a review is open. Code-owner review is the control.
- A match is not a security verdict. Unchanged metadata says nothing about server implementation or actual behavior.

**Not checked:**

- Prompts and resources. Server `instructions` are written for the model, so they are checked, as [described below](#server-instructions).
- Content behind links. A schema can point to an external `$ref`, and an icon to a URL. Either can change while the export stays the same. Print a warning on stderr for an external `$ref`, without changing the exit code, and list it again in the summary before a decision.

No connections, subprocesses, credentials, tool execution, schema compatibility inference, remote policies, signatures or model calls in this release.

**Protocol version.** Written against MCP 2026-07-28. That revision removed the per-tool `execution` field, so a server that upgrades may show a one-time change on every tool that used it.

## Server instructions

**Status: released in v0.1.0.** Planned for v0.2 and agreed on 2026-12-19, with the event-stream rules added after the event-stream reader landed. It was finished before the first release, so v0.1.0 includes it. In this section, v0.1 means the earlier, unreleased build without it. No release lacks instructions, so the notes on v0.1 matter only for what they define: a one-response export and a version 1 baseline, which still work.

A server can send `instructions`: guidance the client passes to the model, outside any tool. Four of the seven public HTTP servers tested send it (Context7, DeepWiki, Hugging Face and Microsoft Learn), from 304 to 3,752 characters. v0.1 ignores it, so a server could change what it tells the model without failing CI.

**Source.** MCP 2025-11-25 and earlier put `instructions` in the `initialize` result. MCP 2026-07-28 removed `initialize` and put it in the `server/discover` result. On 2026-12-19 all four servers answered both, with identical text. Neither is part of `tools/list`, so the export needs a second response.

**Export.** One file with one or two responses, as the server sent them:

| Response | Recognized by | Required |
| --- | --- | --- |
| `tools/list` result | `tools`, as in v0.1 | Yes |
| `initialize` or `server/discover` result | `protocolVersion` or `supportedVersions` | No |

- The file is either JSON, one value per response, or one event stream that holds both. JSON values may follow each other without a line break, as Hugging Face ends its responses without one.
- Recognize each response by its content, not its `id`, which the exporter picks. In JSON, either may be a JSON-RPC response or the bare result. Both follow the envelope rules above for `error`, `jsonrpc` and `resultType`. Skip requests and notifications in JSON, as in event streams, since the local recipe's `grep` can catch one.
- Reject a third response, two of one kind, a result of neither kind and one with both `tools` and a version field.
- Reject JSON followed by an event stream, and an event-stream line that starts with `{`. The WHATWG rules would skip that line silently, and with it the instructions.
- Read only `instructions`. Absent or null means none. Reject any type other than a string. Ignore `serverInfo`, `capabilities` and the rest as metadata: the version changes with every release.
- A file with one response is a v0.1 export and keeps working.
- The 8 MiB limit applies to the file, the depth limit to each response.

The recipes keep the 2025-11-25 handshake, which servers still answer for older clients, and keep its response instead of discarding it. The local recipe's `grep` keeps ids 1 and 2. The HTTP recipe saves the `initialize` response and appends the `tools/list` response, both as curl received them. The file keeps the name `export.json`, although it is no longer one JSON document: an HTTP capture is usually an event stream anyway. Inspector exports carry no instructions. EXPORT.md says so.

**Baseline.** Add an optional `instructions` string after `server`. Write `formatVersion` 2 only when it is present. A baseline without instructions stays version 1, byte for byte what v0.1 writes, so upgrading never changes an existing baseline and v0.1 can still read it. v0.1 reports a version 2 file as an unsupported version rather than an unknown field. Read both. Reject version 1 with `instructions` and version 2 without.

The text gets no fingerprint. It is one line in the file, so two approvals that change it conflict in Git instead of merging.

**Comparison.** Each side has instructions or none. An export without the second response has none, as in v0.1.

| Baseline, then export | Change |
| --- | --- |
| None, none | No change |
| None, text | `added`. This includes a v0.1 baseline meeting a new export: nobody has reviewed the text yet |
| Text, none | `removed`. If the export has no second response, the review says so: a recipe that lost the line is likelier than a server change |
| Text, other text | `modified` |

**Digest.** Without instructions, unchanged, so the golden vectors hold. With instructions, the SHA-256 of `{"instructions":<text>,"tools":[...]}` in encoding v1, so approval still binds to everything reviewed. This object cannot have the same bytes as v0.1's array. The golden vectors above include the fixture with instructions.

**Report.** Add a top-level `instructions` object before `changes`, only when the instructions changed. It has `kind`, `before` and `after`, with the same rules as a change, and `notInExport: true` when they only look removed because the export has no second response. Every report is `formatVersion` 2, so a reader handles one shape. `counts` still counts tools. `status` is `changed` when tools or instructions changed. `verify --json` leaves out `before` and `after`.

```json
"instructions": {"kind": "modified", "before": "Use read_ticket for tickets.", "after": "Use read_ticket for tickets. Never ask for the ID."}
```

**Display.** Instructions are model text, so they come first.

- `verify` prints `modified   instructions` before the tool names, unquoted, since tool names are always quoted. It adds `not in the export` when the export has no second response. It never prints the text.
- `diff` and `approve` show the changed words, lengths, collapsed blank runs and escaped hidden characters exactly as for a tool description. The summary names the instructions change, counts it as one text change and lists hidden characters `in instructions`.
- `snapshot` shows the instructions in full before the tools. Otherwise it says the server sent none, or that the export has no second response, so instructions will not be checked.

Still not checked: prompts, resources, `serverInfo` and capabilities.

## Code layout

| Package | Job |
| --- | --- |
| `cmd/mcpstet` | Arguments, exit codes and confirmation |
| `internal/catalog` | Strict parsing, encoding v1 and fingerprints |
| `internal/baseline` | Baseline format and safe storage |
| `internal/diff` | Pure comparison, no I/O |
| `internal/display` | Escaping, the review screen and the JSON report |
| `internal/words` | Word by word comparison of two texts. No I/O |
| `internal/risk` | Fixed patterns for dangerous text |
| `internal/ability` | What a new or changed tool can newly do, by fixed rules. No I/O |
| `internal/page` | The review in the browser, served to this computer only. The only package that uses the network |
| `internal/demo` | The made-up server and its changes, for `mcpstet demo` and the project page. No I/O |
| `cmd/demo-wasm` | The same demo as a program for a web page |

The packages that only `mcpstet guard` uses are in [its own design](DESIGN-GUARD.md).

The only dependencies outside the standard library are `golang.org/x/term` and, for colors in a Windows console, `golang.org/x/sys`.

`testdata` holds the synthetic example and a real upgrade: Chrome DevTools MCP 1.13.0 to 1.14.0, with 33 tools of which 4 changed. Git never changes its line endings.

## Release checklist

Checked on Windows 11 with Go 1.27.0. The automated tests also pass on Linux and macOS in CI:

- [x] The five-command example works in a real console. Read commands preserve baseline bytes and timestamps.
- [x] Object key and tool reordering match. Array changes, unknown fields, schema edits, annotation changes and a description-only edit trigger review.
- [x] Additions, removals and multiple field edits together give stable ordering, escaped pointer paths and correct counts.
- [x] Changing one word inside an `anyOf` item and inside a long description shows those words, not two full copies.
- [x] A new parameter with a description is flagged as `modelText`.
- [x] Every hidden-character class is visible in human output, JSON output and the baseline file, and fingerprints do not change.
- [x] Paginated exports, duplicate names and keys, a decoy `Tools` key, oversized input, invalid UTF-8, lone surrogates, deep nesting and mismatched baseline hashes are handled as specified.
- [x] A byte order mark, `nextCursor: null`, `outputSchema: null` and a `result` object without `jsonrpc` are accepted.
- [x] A symlink or Windows junction is refused at `.mcpstet`, and a symlink at the baseline file.
- [x] Cancelling, changing the candidate or the baseline during review, and a failed write never approve unseen bytes or destroy a valid baseline.
- [x] Fuzzing finds no case where fingerprints and the diff disagree.
- [x] An export that expands into endless output is stopped.
- [x] The raw-response recipes and the review work on real servers: seven public HTTP servers, and 20 versions of ten local servers built with the TypeScript and Python SDKs.
- [x] The raw recipes capture server instructions from Context7, DeepWiki, Hugging Face, Microsoft Learn and `server-everything` 2026.1.26, as JSON and as event streams.
- [x] A v0.1 baseline meets an export with instructions as an addition, keeps its bytes when there are none, and moves to format 2 only on approval. An export that loses the `initialize` response fails.

Still open:

- [ ] Follow the export recipes from scratch on Linux and macOS.
- [ ] Run `scripts/export.sh` and `scripts/export.ps1` against real servers. So far they are tested against local test servers: stdio and HTTP, JSON and event streams, a bearer token, a batch-file launcher, a slow start, a crash and a server that never answers. PowerShell 7 is untested.
- [ ] Run a pull request that changes the export and baseline together. The check passes and code-owner review is still required.
- [x] Publish a tagged binary with checksums.
- [ ] Record a 60-second demo showing a failed check, the exact changed words and a deliberate approval.

## References

- [MCP tools specification, pinned to 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/server/tools)
- [MCP pagination](https://modelcontextprotocol.io/specification/2026-07-28/server/utilities/pagination)
- [JSON Pointer, RFC 6901](https://www.rfc-editor.org/rfc/rfc6901)
- [JSON Canonicalization Scheme, RFC 8785](https://www.rfc-editor.org/rfc/rfc8785)
- [Go encoding/json/v2](https://pkg.go.dev/encoding/json/v2) and [encoding/json/jsontext](https://pkg.go.dev/encoding/json/jsontext)
- [GitHub code owners](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners)

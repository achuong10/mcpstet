# MCPstet | Design for v0.1

**Proposed · Go 1.27+ CLI · Offline · Apache-2.0 · 10-hour prototype budget**

A developer who approved five MCP tools on Monday should be able to tell exactly what changed on Friday. MCPstet compares an exported tool list with a reviewed baseline. The first release succeeds when a reviewer can spot a one-line description change, block it in CI and deliberately accept it.

The name comes from *stet*, the proofreader's mark for "let it stand".

Other tools already detect drift in MCP servers. This one competes on the review itself:

- The diff shows the changed words, even deep inside a large schema.
- Hidden characters are always made visible.
- It never starts or contacts a server.

This is the second draft. It applies the [design review](DESIGN-REVIEW.md).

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

MCPstet does not create the export. Proposed recipe, using the official [MCP Inspector](https://github.com/modelcontextprotocol/inspector):

```sh
npx @modelcontextprotocol/inspector --cli <server command> --method tools/list --output before.json
```

- This starts the server, so run it where you would normally trust that server.
- Use `--output`, not a shell redirect. Windows PowerShell 5.1 writes `>` as UTF-16.
- Use the same credentials and scopes every time. A server may list different tools for different callers.

**Test before publishing the recipe.** Inspector's source drops tools that fail its schema check. Confirm whether it warns when that happens. If it stays silent, say so in the README, because MCPstet cannot see a tool that is missing from the file.

## Command contract

All commands take a file and a required logical server name. The name selects a baseline and cannot establish the server's identity.

| Command | Behavior | Writes |
| --- | --- | --- |
| snapshot | Display the initial inventory and digest, require confirmation, refuse an existing baseline | Create only |
| verify | Print counts and changed tool names | Never |
| diff | Show changed fields and old and new values | Never |
| approve | Display the full diff against an existing valid baseline and request confirmation | Replace only after review |

| Flag or argument | Meaning |
| --- | --- |
| `--name` | Required server name |
| `--dir` | Project folder that holds `.mcpstet/`. Defaults to the working directory |
| `--json` | On `verify` and `diff`, print one JSON object on stdout |
| `-` as the file | On `verify` and `diff`, read the export from standard input |

Flags work before or after the file. Go's `flag` package stops at the first positional argument, so parsing must resume after it.

Keep diagnostics on stderr. No colors when redirected. `verify` never prints descriptions, so it is safe for routine CI logs. Detailed diffs can contain sensitive text.

| Exit | Meaning |
| --- | --- |
| 0 | Match, completed write or approval with no changes |
| 1 | Valid comparison found changes |
| 2 | Invalid arguments, invalid data or corrupted baseline |
| 3 | Missing file, I/O failure, conflicting write or cancelled confirmation |

## JSON report

Report for the fixture above:

```json
{
  "formatVersion": 1,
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
- On exit 2 or 3, stdout stays empty.

## Input and comparison rules

1. **Envelope.** Accept one UTF-8 JSON object, with or without a byte order mark. The complete `tools` array may be at the top level or under `result`. Envelope keys match exactly, including case.

   | Reject when | Note |
   | --- | --- |
   | `tools` is missing or null, or appears in both places | An empty list is valid and can mean every tool was removed |
   | `error` is present, or `jsonrpc` is present and not `2.0` | `jsonrpc` itself is optional, because Inspector's `--format json` omits it |
   | `resultType` is present and not `complete` | Older servers omit it |
   | `nextCursor` is present and not null | An empty string is a real cursor. The exporter must combine pages first |
   | The file is UTF-16 or a captured event stream | Detect both and name the fix in the error |

2. **Parsing.** Use `encoding/json/v2` and `encoding/json/jsontext`. They reject duplicate keys, invalid Unicode and trailing values, and match keys exactly. Do not read untrusted input with `encoding/json`. It keeps the last duplicate key, silently replaces invalid Unicode and matches struct keys without regard to case.
3. **Structure.** Reject duplicate or empty tool names, and a missing or non-object `inputSchema`. `outputSchema` may be absent, null or an object. Start with limits of 8 MiB per export, 2,000 tools and 64 nesting levels. Check size before reading and the rest during parsing. This is structural validation only.
4. **Matching.** Index by exact, case-sensitive name. Ignore envelope metadata and tool ordering. Preserve every field inside each tool, including extensions. A rename produces one removal and one addition.
5. **Encoding v1.** RFC 8785 key order and string escaping, with no whitespace. Numbers keep their original spelling, so 1 and 1.0 may trigger review. Array order is preserved. Any change to these bytes requires a new `formatVersion`. This call produces them:

   ```go
   v.Canonicalize(jsontext.CanonicalizeRawInts(false), jsontext.CanonicalizeRawFloats(false))
   ```

   Keep both options. Without them, large integers are rounded.
6. **Hashes.** A tool fingerprint is the SHA-256 of the encoded tool. The catalog digest is the SHA-256 of the encoded array of tools, sorted by the UTF-8 bytes of their names. Write both as `sha256:` and 64 lowercase hexadecimal digits.
7. **Comparison.** Compare differing tools recursively by sorted object keys. Compare arrays of equal length item by item, with paths such as `/inputSchema/properties/q/anyOf/1/description`. Report arrays of different lengths as one whole value. Sort changes by tool name, then path. Report changes without inferring intent.

Golden vectors for the fixture, to pin before release:

| Input | SHA-256 |
| --- | --- |
| `read_ticket` from `before.json` | `eb760f5ad338a87a55ed38d3ad9d9dd00ac3a30b992f999d6f04c3d0f72baa36` |
| `read_ticket` from `after.json` | `8d1292da93aa93e4f0cc19a05698b4c46f4ca9edd5c7e068d0786e6715030188` |
| Catalog from `before.json` | `6902c8ab9fcd7ba1226c7fcaee9740605d5d15456ea4e9e8ea5f82d16ce08059` |
| Catalog from `after.json` | `3e608c1fa356e779bcd2139768ad61a6cb9c477c72d3ef30f84fddce229902ff` |
| Empty list | `4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945` |

## Display rules

These rules apply to the review screen. They are the main reason to use this tool.

**Hidden characters.** Escape a character when this is true:

```go
!strconv.IsPrint(r) || r == 0x2800 ||
	unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
```

- This covers control characters, text-direction overrides, zero-width characters, Unicode tags and blank letters.
- Apply it to human output, JSON reports and the baseline file. Leave the indentation and line breaks between JSON values alone.
- In JSON, write `\uXXXX`, using a surrogate pair above U+FFFF. The parsed value and its fingerprint stay the same.
- In human output, quote values and show a literal backslash as `\\`, so real text cannot imitate an escape.
- Some emoji will show an escape because they use a variation selector.

**Changes.** In human output:

- List `modelText` changes first within each tool.
- For strings, show the changed words with some context, plus the old and new lengths.
- For `required` and `enum` arrays of different lengths, list the added and removed items.
- Collapse runs of more than 20 spaces or line breaks to a count outside the quotes, so padding cannot push text off screen.
- End with a summary next to the prompt: tool counts, text changes and hidden characters with their locations.

**Logs.** Tool names are untrusted. Print them quoted and after a prefix, never at the start of a line. GitHub Actions reads lines starting with `::` as commands.

## Baseline file

Store `.mcpstet/<name>.json` under the project folder. Require names matching `^[a-z][a-z0-9_-]{0,62}$` and reject reserved device names.

| Field | Contract |
| --- | --- |
| formatVersion | Integer 1 |
| server | Exact requested name |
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

**Confirmation.** Both writes require an interactive terminal, detected with `golang.org/x/term`. The reviewer types the server name. Pass confirmation in through an internal interface so tests can supply it. Do not add a public flag that skips it. An approval with no changes exits 0 without prompting or writing.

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
- The terminal prompt prevents accidents. It does not stop an AI agent that has a terminal. Code-owner review is the control.
- A match is not a security verdict. Unchanged metadata says nothing about server implementation or actual behavior.

**Not checked in v0.1:**

- Server `instructions`, prompts and resources. `instructions` is written for the model, so it is the first candidate for v0.2.
- Content behind links. A schema can point to an external `$ref`, and an icon to a URL. Either can change while the export stays the same. Print a warning on stderr for an external `$ref`, without changing the exit code.

No connections, subprocesses, credentials, tool execution, schema compatibility inference, remote policies, signatures or model calls in this release.

**Protocol version.** Written against MCP 2026-07-28. That revision removed the per-tool `execution` field, so a server that upgrades may show a one-time change on every tool that used it.

## Implementation order

Keep CLI and storage separate from the pure comparison function. Use `cmd/mcpstet`, `internal/catalog`, `internal/baseline`, `internal/diff`, `internal/display` and `testdata`. Prefer the Go standard library. `golang.org/x/term` is the one planned dependency.

| Budget | Deliverable |
| --- | --- |
| 2 h | Fixtures, export recipe and command tests |
| 2 h | Strict parser, encoding v1, golden vectors and baseline reader |
| 2 h | Recursive diff, display rules and JSON report |
| 2 h | `snapshot`, `verify` and `diff` commands with a CI example |
| 2 h | `approve`, negative tests, fuzzing, README and demo |

The hours are carried over from the first draft and have not been re-estimated.

Fixtures need one real upgrade as well as the synthetic example, because a one-tool file cannot show whether a diff is readable. Candidate: Chrome DevTools MCP 1.13.0 to 1.14.0, where [RugSnare's README](https://github.com/Paraphern/rugsnare) reports three changed input schemas across 33 tools. Check its license before committing the export. Mark `testdata` as binary-safe in `.gitattributes` so Git never changes its line endings.

If time runs short, cut release packaging and the demo. Never cut the display rules. Keep `approve` disabled until its tests pass. Until then, a developer can delete a baseline, run `snapshot` again and have the file reviewed in a pull request.

## Release checklist

- [ ] Run the five-command example against a temporary directory. Verify read commands preserve baseline bytes and timestamps.
- [ ] Follow the export recipe from scratch on Windows, macOS and Linux.
- [ ] Object key and tool reordering match. Array changes, unknown fields, schema edits, annotation changes and a description-only edit trigger review.
- [ ] Exercise simultaneous additions, removals and multiple field edits. Check stable ordering, escaped pointer paths and counts.
- [ ] Change one word inside an `anyOf` item and inside a long description. The review shows those words, not two full copies.
- [ ] Add a parameter with a description. It is flagged as `modelText`.
- [ ] Every hidden-character class is visible in human output, JSON output and the baseline file, and fingerprints do not change.
- [ ] Reject paginated exports, duplicate names and keys, a decoy `Tools` key, oversized input, invalid UTF-8, lone surrogates, deep nesting and mismatched baseline hashes.
- [ ] Accept a byte order mark, `nextCursor: null`, `outputSchema: null` and a `result` object without `jsonrpc`.
- [ ] Refuse a symlink or Windows junction at `.mcpstet` and at the baseline file.
- [ ] Cancel a write, change the candidate during review, change the baseline during review and simulate a write failure. Never approve unseen bytes or destroy a valid baseline.
- [ ] Run a pull request that changes the export and baseline together. The check passes and code-owner review is still required.
- [ ] Fuzz parsing and comparison. Fingerprints differ exactly when the diff has at least one change.
- [ ] Run Go tests and vet on Linux, Windows and macOS. Publish a tagged binary with checksums, README walkthrough and SECURITY.md.
- [ ] Record a 60-second demo showing a failed check, the exact changed words and a deliberate approval.

## References

- [MCP tools specification, pinned to 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/server/tools)
- [MCP pagination](https://modelcontextprotocol.io/specification/2026-07-28/server/utilities/pagination)
- [JSON Pointer, RFC 6901](https://www.rfc-editor.org/rfc/rfc6901)
- [JSON Canonicalization Scheme, RFC 8785](https://www.rfc-editor.org/rfc/rfc8785)
- [Go encoding/json/v2](https://pkg.go.dev/encoding/json/v2) and [encoding/json/jsontext](https://pkg.go.dev/encoding/json/jsontext)
- [GitHub code owners](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners)

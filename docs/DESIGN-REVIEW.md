# Design review: MCPstet v0.1 (first draft, then called MCPTrust)

Reviewed 2026-12-16. **Status: all 16 findings are applied in [DESIGN.md](DESIGN.md).** The text below describes the first draft, so its names, paths and rule numbers are the old ones.

Two things differ from what was proposed here:

- **Finding 1:** the new name is MCPstet. See the note in that section.
- **Finding 7:** text changes get a `modelText` flag instead of a category. A category would have missed the description inside a newly added parameter.

**Verdict:** the core is sound, but don't start coding from this version. The name is taken by a direct competitor, the CI rule can block its own approvals, and a reviewer can approve text they cannot see. All three are cheap to fix on paper.

Evidence labels:

- **Tested**: run on Windows 11 with Go 1.27.0.
- **Read**: taken from the linked spec, docs or source, not run.
- **Reasoned**: follows from the design text.

## Summary

| # | Priority | Finding | Change |
| --- | --- | --- | --- |
| 1 | Before coding | Name and niche are taken | Rename, and pick what makes this different |
| 2 | Before coding | CI rule blocks the PR that approves a change | Check the PR's own baseline, protect it with code owners |
| 3 | Before coding | Hidden characters survive the review screen | Escape a defined set, in JSON output too |
| 4 | Before coding | Go's default JSON parser accepts what the design rejects | Use `encoding/json/v2` |
| 5 | Before coding | Fingerprints depend on the Go version | Define the bytes independently of Go |
| 6 | High | Array and long-text diffs don't show what changed | Recurse into arrays, show the changed span |
| 7 | High | Parameter descriptions are filed as schema changes | Give model-visible text its own category |
| 8 | High | No export recipe, and the obvious ones are rejected | Document one tested recipe, loosen the envelope |
| 9 | High | Storage rules miss junctions and over-engineer locking | Use `os.Root`, drop the lock |
| 10 | High | The terminal check is not an approval control | Say so, and make confirmation testable |
| 11 | Medium | Pinned MCP spec is out of date | Move to 2026-07-28 |
| 12 | Medium | Blind spots are not stated | List them, warn on external `$ref` |
| 13 | Medium | Report and digest are underspecified | Define them (text below) |
| 14 | Medium | Baseline file is not designed for PR review | Fix the layout, drop `createdAt` |
| 15 | Medium | CLI and log details | See below |
| 16 | Medium | The cut line removes the product | Cut storage extras instead of readability |

## Before coding

### 1. The name and the niche are taken

[mcptrust/mcptrust](https://github.com/mcptrust/mcptrust) is also a Go CLI, also Apache-2.0, also built from `cmd/mcptrust`. It does lockfiles, drift detection and a CI gate for MCP servers. It dates from December 2025, has 6 stars and was last pushed in March 2026. Two binaries with the same name and purpose would confuse users, and theirs came first. **(Read)**

Others cover the same ground:

| Tool | Overlap |
| --- | --- |
| [mcpvet](https://github.com/doxuta/mcpvet) | Go binary, `lock` and `check`, fails CI on drift |
| [RugSnare](https://github.com/Paraphern/rugsnare) | Baseline, diff and CI gate. Also compares two saved `tools/list` files offline |
| [agent-scan](https://github.com/snyk/agent-scan) | Snyk's scanner for agents and MCP servers, about 3,400 stars |

**Change:** rename before the first commit that others will see. `toolsignoff` and `mcpsignoff` had no GitHub repositories, npm packages or PyPI packages by that name on the review date. Domains and trademarks were not checked.

**Outcome:** renamed to MCPstet. No GitHub repository, npm, PyPI or crates.io package is called `mcpstet`. The closest name is [Stet](https://github.com/stet-dev/stet), a guardrail tool for AI coding agents. Two other ideas were dropped because they clash directly: VerifyMCP ([verifymcp.io](https://verifymcp.io) scores MCP servers and tracks their tool changes) and MCParity ([mcp-parity](https://github.com/mustafakayaaslann/mcp-parity) is a lockfile for MCP tools).

**Positioning:** "detects drift" is no longer a difference. The design's best claim is the review itself: the clearest diff, no hidden text, and no server execution. That makes findings 3, 6 and 7 the product rather than polish.

### 2. The CI rule can block its own approvals

The design compares the export with the baseline on a trusted branch and fails on any difference. **(Reasoned)**

- **Live export in CI:** the server changes, so every PR goes red. That includes the PR that updates the baseline, because the check still reads the old one from `main`. Merging needs an admin bypass or a direct push.
- **Committed export:** one PR containing both the new export and the new baseline always fails. Splitting it works only if the baseline lands first, and other PRs fail until the export follows.

Reading from `main` also doesn't stop a PR from editing the workflow itself.

**Change:** replace the CI rule with this:

> Check the export against the baseline in the pull request. Require code-owner review for `.mcptrust/` and `.github/workflows/`, enforced by a branch rule. The check proves that the export matches the baseline. The code-owner review proves that a person accepted it.

GitHub does not let authors approve their own PRs, so in a one-person repository this is a record of acceptance, not an independent control. Say that in the README.

### 3. A reviewer can approve text they cannot see

The design escapes "control characters" in human output. Text-direction overrides, zero-width characters and Unicode tag characters are not control characters, yet they can hide or reorder instructions. **(Tested)**

- `strconv.Quote` missed 6 of 14 hidden or blank characters tried: U+FE0F, U+E0100, U+3164, U+2800, U+115F and U+034F.
- `encoding/json` wrote U+202E, U+200B, U+E0041 and U+007F raw, so `--json` output has the same problem.

**Change:** escape a rune when any of these is true. This caught all 14 and left ordinary Latin, Chinese, Arabic and emoji text alone.

```go
!strconv.IsPrint(r) || r == 0x2800 ||
	unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
```

Also:

- Apply it to JSON output and the baseline file as `\uXXXX`. The JSON value stays the same.
- Print a count next to the prompt, such as `2 hidden characters in read_ticket/description`.
- Collapse long whitespace runs, such as `[5000 spaces]`, so padding cannot push text off screen.

Emoji that use a variation selector will show an escape. That is an acceptable cost.

### 4. Go's default parser accepts what the design rejects

With `encoding/json`, all of these parsed without an error. **(Tested)**

| Input | Result |
| --- | --- |
| Raw byte `0xFF`, `\ud800`, `\udead` and a real U+FFFD | All four get the same fingerprint |
| `{"d":"evil","d":"ok"}` | Keeps `ok` |
| `{"tools":[EVIL],"Tools":[approved]}` into a struct | Returns the approved list |
| `{"tools":[]} {"tools":[1]}` through `Decoder` | Ignores the second value |

The third is the serious one. If the envelope is decoded into a struct, which is the usual way to write it, `verify` exits 0 while a client that matches keys exactly sees the malicious tool.

**Change:** name `encoding/json/v2` and `encoding/json/jsontext` in the design. Both are standard library from [Go 1.27](https://go.dev/doc/go1.27). In the same tests they rejected the invalid text, duplicate keys and trailing data, and matched `tools` exactly. This removes most of the custom parser. The 8 MiB, 2,000-tool and 64-level limits still need code, since 64 levels is far stricter than the library's own depth limit.

### 5. Fingerprints depend on the Go version

Rule 4 defines the encoding as "Go's JSON encoder" with "default string escaping". That output has changed before: [Go 1.22](https://go.dev/doc/go1.22) began writing `\b` and `\f` in place of `\u0008` and `\u000c`. **(Read)**

Loading a baseline recomputes its fingerprints, so a similar change would make valid baselines fail as corrupted (exit 2) after a rebuild. Default escaping also turns `<` into `<`, which makes descriptions harder to review.

**Change:** replace rule 4 with this:

> Encoding v1 is RFC 8785 key order and string escaping, with no whitespace. Numbers keep their original spelling. Array order is preserved. Any change to these bytes requires a new `formatVersion`.

One call does this, and it kept `1.0` and `12345678901234567890` intact. **(Tested)**

```go
v.Canonicalize(jsontext.CanonicalizeRawInts(false), jsontext.CanonicalizeRawFloats(false))
```

Full RFC 8785 rounds that integer to `12345678901234567000`, so keep both options.

## High priority

### 6. Diffs stop being exact on real schemas

Rule 5 treats arrays as whole values. If one word changes in a description inside `anyOf`, the reviewer gets two full copies of the array. Long descriptions have the same problem, since the report prints the whole string twice. That misses the stated goal of seeing exactly what changed. **(Reasoned)**

**Change:**

- Same-length arrays: recurse by index, giving paths such as `/inputSchema/properties/q/anyOf/1/description`.
- Different-length arrays: report the whole value, and list added and removed items for `required` and `enum`.
- Strings: in human output, show the changed span with some context and the old and new lengths. Keep full values in `--json`.

Fingerprints are unaffected. Add one invariant to the fuzz test: fingerprints differ exactly when the diff has at least one change.

### 7. Parameter descriptions are instructions too

Categories come from the top-level field, so `/inputSchema/properties/id/description` is filed as "input schema" beside type changes. The model reads that text just as it reads the tool description, which makes it an easy place to hide an instruction. **(Reasoned)**

**Change:** put any string under a `description` or `title` key, at any depth, in a `text` category and list those changes first. Check that the value is a string, because a parameter can itself be named `description`.

### 8. There is no export recipe, and obvious ones fail

v0.1 depends on a file it never explains how to create. Likely first attempts:

| Export method | Outcome under the current rules | Evidence |
| --- | --- | --- |
| [MCP Inspector](https://github.com/modelcontextprotocol/inspector) with `--output before.json` | Accepted: writes `{"tools": …}` and walks all pages | Read |
| Inspector with `--format json` | Rejected: `{"result": …}` has no `jsonrpc` field | Read |
| `>` in Windows PowerShell 5.1 | Rejected: writes UTF-16 | Tested |
| `Out-File -Encoding utf8` in PowerShell 5.1 | Rejected: adds a byte order mark | Tested |
| Python SDK `model_dump_json(by_alias=True)` | Rejected: unset fields become `"nextCursor": null` and `"outputSchema": null` | Read |

**Change:**

- Document and test one recipe: `npx @modelcontextprotocol/inspector --cli <server> --method tools/list --output before.json`. This starts the server, so say so.
- Accept a UTF-8 byte order mark, and a `result.tools` object without `jsonrpc`.
- Reject `nextCursor` only when it is not null. The [spec](https://modelcontextprotocol.io/specification/2026-07-28/server/utilities/pagination) treats null as the end of the list and an empty string as a real cursor.
- Accept `outputSchema: null` and preserve it.
- Detect UTF-16 and event-stream captures, and name the fix in the error.
- Accept `-` for standard input on `verify` and `diff` only.

**Exporter caveat:** Inspector's source drops tools that fail its schema check, and its CLI handler doesn't mention dropped entries. A more lenient client could still load such a tool. Test this before recommending the recipe. **(Read)**

**Outcome:** tested while building v0.1. Inspector 2.19.0 dropped the tool, exited 0 and printed no warning. It also removed unknown fields. [EXPORT.md](EXPORT.md) now recommends saving the raw response instead.

### 9. Storage rules miss one link type and add avoidable work

- **Junctions:** on Windows a junction does not carry Go's symlink flag, so a symlink check passes and an ordinary read follows it out of the folder. `os.Root` refused the same path. **(Tested)**
- **Scope:** "refuse links in the storage path" is ambiguous. Checking every parent would reject macOS temp folders, which sit behind a system symlink, and break the design's own temp-directory test. **(Reasoned)**
- **Locking:** holding a lock while a person reads leaves a stale lock after a crash, and Go's standard library has no public file-lock API. The rule "abort if the baseline changed during review" already covers the real case. **(Reasoned)**
- **Create-only snapshot:** `os.Rename` silently replaced an existing file, so it cannot provide this. **(Tested)**

**Change:** open the working directory with `os.Root`, and reject links only at `.mcptrust` and the baseline file. Drop the lock. For `snapshot`, create the file exclusively. For `approve`, re-read the baseline just before the rename and abort if it changed. The remaining race is tiny, and Git holds the history.

### 10. The terminal check is not an approval control

Requiring a terminal stops accidental piping. It does not stop an AI agent that has a terminal, which is a likely user of this tool. The control is code-owner review from finding 2. **(Reasoned)**

It also conflicts with the plan to run the five-command example as an automated test, because two commands need confirmation and CI has no terminal. A common standard-library check, `ModeCharDevice`, returned true for the null device. **(Tested)**

**Change:** state the limit in the threat model. Pass confirmation in as an internal interface so tests can supply it, with no public `--yes` flag. Use `golang.org/x/term` for detection. Ask the reviewer to type the server name rather than `y`.

## Medium priority

### 11. The pinned MCP spec is out of date

The design links 2025-11-25. The current revision is [2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/changelog). **(Read)**

- The per-tool `execution` field is gone from the tool definition, so a server that upgrades may show every tool that used it as changed once.
- Results now carry `resultType`. Reject anything other than `complete`, and treat a missing value as `complete`.
- The tool list may vary with the caller's authorization. Take both exports with the same credentials and scopes, or tools will appear to come and go.
- `ttlMs` and `cacheScope` are envelope fields, which the design already ignores.

### 12. Blind spots should be stated

- Server `instructions`, prompts and resources are not checked. `instructions` is guidance written for the model, so it carries the same risk as a tool description. Make it the first v0.2 candidate.
- A schema can point to an external `$ref`, and an icon to a URL. The content behind either can change while the export stays identical. Print a warning for external `$ref`.

### 13. Report and digest gaps

Undefined today: the values of `status`, the `kind` of a field added to an existing tool, the category of a whole added tool, how `verify --json` differs from `diff --json`, what `--json` prints on an error, and how the "digest" that approval binds to is computed. Proposed text:

> - `status` is `match` or `changed`.
> - `kind` is `added`, `removed` or `modified` and describes the value at `path`. An empty path means the whole tool, with category `tool`.
> - `verify --json` is the same object as `diff --json` without `before` and `after`.
> - On exit 2 or 3, stdout is empty and the diagnostic goes to stderr.
> - The catalog digest is the SHA-256 of the encoded array of tools, sorted by name. Reports include `baselineDigest` and `candidateDigest`.

Showing `candidateDigest` in both CI and `approve` lets the reviewer confirm they are approving the list CI saw.

### 14. Design the baseline for PR review

The file will be reviewed on GitHub, but its layout isn't specified.

**Change:** indented JSON, tools sorted by name, LF endings, trailing newline, hidden characters escaped. Drop `createdAt`: it changes on every approval, and Git already records when and by whom. The same tool list then always produces the same file.

### 15. CLI and log details

- Go's `flag` package stops at the first positional argument, so the documented `before.json --name tickets` left `--name` empty. Parsing must resume after the file. **(Tested)**
- Add `--dir` to choose the baseline folder. Otherwise, using another checkout means changing directory first.
- GitHub Actions treats log lines that start with `::` as commands, and tool names are untrusted. Always print names quoted and after a prefix. **(Reasoned)**

### 16. Move the cut line

The design says to cut formatting polish first. The readable diff is the reason to choose this tool. Cut the lock and release packaging first.

The one-tool fixture also can't show whether the diff is readable. Add a real upgrade. RugSnare's README cites Chrome DevTools MCP 1.13.0 to 1.14.0, where three input schemas changed across 33 tools.

## Keep as is

- No connections, subprocesses or credentials. It is a clear, testable boundary.
- Hashing the whole tool definition, including unknown fields.
- Building the approved baseline from the same in-memory copy the reviewer saw.
- Separate exit codes for "changed" and "could not check".
- Rejecting partial lists, and treating an empty list as valid.
- The plain statement that unchanged metadata says nothing about behavior.

## Suggested build order

1. Fixtures: the synthetic example, one real upgrade and a tested export recipe.
2. Strict parsing and encoding v1, with golden vectors.
3. Diff and display rules, including hidden text.
4. `snapshot`, `verify`, `diff` and a working CI example.
5. `approve`, then fuzzing and release packaging.

Steps 1 to 4 already make a usable tool, because until `approve` exists a developer can delete the baseline, run `snapshot` again and have the file reviewed in a PR.

## Not checked

- Nothing was run on Linux or macOS.
- Competing tools were read, not installed or compared side by side.
- The Inspector and Python SDK rows come from their docs and source.

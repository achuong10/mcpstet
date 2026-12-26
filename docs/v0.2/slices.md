# MCPstet v0.2 slices

Source: [README.md](README.md) and its modules, approved 2026-12-22, [change 24](changes.md), whose direction was approved 2026-12-23, and [change 27](changes.md), approved 2026-12-23, which sets the order of what is left and adds steps 9a to 9e, [change 31](changes.md), approved 2026-12-24, with the design for 9d, and [change 32](changes.md), approved 2026-12-24, which adds step 9f, and [change 36](changes.md), approved 2026-12-24, which rewrites 8d to 8f and 9e and adds 9g. A task that says `Goal: slice <id>` is one of these.
Out of scope: everything under [Not in v0.2](README.md#not-in-v02), and the optional [test with people](evaluation.md#test-with-people-designed), which waits for 5 people. Its rule about what may be claimed still holds, in 4c, 5b and 6b.

## How to work a slice

- **Read only:** this section, the table, and your slice's entry, then the sections and decisions the entry lists. A section `<file>: <heading>` runs to the next heading of the same or higher level; match the heading's whole words, ignoring a trailing parenthetical such as "(designed)"; a cited heading whose words also start a longer heading means the shorter one. `<file>: <heading>, the <name> bullet` is that bullet or bold paragraph only. `<code file>` (`<name>`) is that function or block. Files without a folder are in `docs/v0.2`. Find a decision by searching for it in `decisions.md`; a guard decision is in `docs/DESIGN-GUARD.md`. Not other slices, not whole documents.
- **Follow one hop:** if what you read cites something you need, read that one citation. Report what the entry was missing, so it can be added.
- **Before starting:** every slice in your entry's **After** is Done in the table, and everything in **Needs built** exists. If not, or if your row says blocked, stop and say why.
- **Ask first:** any change to the design beyond its status tags and the small gaps of [change 3](changes.md), any new dependency, and anything outside the working copy: pushing, opening or merging a pull request, tagging, releasing, publishing, starting a real MCP server, or changing the settings of a real app. If the design and the code disagree, stop and ask.
- **Stay in scope:** leave what **Not in this slice** names to its slice.
- **Needs a person** lists what an agent must not do or decide. Do the rest, then stop and say exactly what the person has to do. Never fill in their result.
- **Verify:** before each commit `go build ./cmd/mcpstet`, `go vet ./...`, `go test ./...`, and `gofmt -l .` and `go mod tidy -diff` print nothing. Before a push also `go generate ./cmd/mcpstet` leaves `git status` clean, and the fuzz runs listed in `CONTRIBUTING.md` pass. `go test -race -timeout 30m ./...` needs a C compiler; without one, CI runs it. From 4a on, a slice that touches `eval` or a package it imports also runs `go vet ./...` and `go test ./...` in `eval`. Slices 6a and 6b use the commands of the site's repository.
- **Finish:** every **Done when** criterion checked with its evidence. A section's tag changes from designed to built when its last part is built. The older texts that [Edits to other files at approval](README.md#edits-to-other-files-at-approval) names, the package table in `CONTRIBUTING.md`, and README lines about behavior you changed are true again. Changes that users notice have a line under Unreleased in `CHANGELOG.md`. This slice's row is set to Done with its last commit.

| Slice | What | After | Tier | Parallel with | Status |
| --- | --- | --- | --- | --- | --- |
| 1a | Say what a tool can newly do | none | | 2a | Done (01cc745) |
| 1b | One-screen review for `snapshot` and `approve` | 1a | | 2a | Done (9f4f899) |
| 1c | The same review for the guard | 1b | | 2a | Done (c9f9e54) |
| 2a | Check Claude Desktop's settings on Windows | none | | 1a, 1b, 1c, 3a, 3b, 4a, 4b, 4c, 6a, 6b | Done (52ab85a) |
| 2b | Find and protect servers in three apps | 1c, 2a | | 3a, 3b, 4a, 4b, 4c, 6a, 6b | Done (99d2813) |
| 3a | `mcpstet demo` and the first minute | 1c | | 2a, 2b, 4a, 4b, 4c, 5a | Done (1c675f5) |
| 3b | The checker for the browser | 3a | | 2a, 2b, 4a, 4b, 4c, 5b | Done (5dd2da8) |
| 4a | The evaluation program and planted attacks | 1c | | 2a, 2b, 3a, 3b, 5a, 6a | Done (da25ca4) |
| 4b | First run and one round of tuning | 4a | | 2a, 2b, 3a, 3b, 5a, 6a | Done (f95f671) |
| 4c | Reading by hand and publishing the results | 4b | | 2a, 2b, 3a, 3b, 5a, 6a | stopped by [decision 42](decisions.md), 8f takes over |
| 5a | Homebrew, winget and a path that survives updates | 2b | | 3a, 4a, 4b, 4c, 6a, 6b | Done (2cc7eb0) |
| 5b | The new README | 2b, 3a, 4c, 5a | | 3b, 6a, 6b | Done (d01570e) |
| 5c | Release gates and v0.2.0 | 3b, 5b, 8h | | 6a, 6b | prepared, needs a person: [release.md](release.md) |
| 6a | Browser panel, in the site's repository | 3b | | 2a, 2b, 4a, 4b, 4c, 5a, 5b, 5c | built and tested, has to follow 8h, goes live with 6b |
| 6b | Project page, in the site's repository | 8h, 6a | | 2a, 2b, 5a, 5b, 5c | drafted, needs approval |
| 7a | Changes as cards, and a trial with 10 of them | 4c | | 6a, 6b | done. The user went through the 10 changes on 2026-12-22 and said to go on. No answers for single changes were saved |
| 7b | The page and its server | 7a, and the trial read by a person | | 6a, 6b, 7d | done |
| 7c | The four commands use the page | 7b | | 6a, 6b | built. The user tried a review on Windows on 2026-12-22 and said that it works. Needs a person for one on macOS |
| 7d | Held tools stay listed, and apps hear about approvals | 1c | | 6a, 6b, 7a, 7b | built, needs a person for steps 3 and 4 of [release.md](release.md#checks-by-hand) in each app |
| 7e | The readings and the texts use the page | 7c | | 6a, 6b | Done (f9811cf). The readings stopped by [decision 42](decisions.md) |
| 8a | Changed tools keep working | none | | 6a | Done (88b0e3b) |
| 8b | The summary | 8a | | | Done (2b7186c) |
| 8c | The list of what waits | 8b | | | Done (7ee16d8) |
| 8d | The AI check gives an opinion | 8g, 9e, 9f | | 9g | Done (3e3655d) |
| 8e | The AI check decides, built but not offered | 8d, 9g | | | Done (8c28f8f), without the mark for tools that delete: not tried |
| 8f | Measuring the summary and the reviewer | 8e | | | Started (a104780): the count of how often a person is asked, and the table. The rest is to do |
| 8g | Tools for the user's agent, facts only | 8c | | 9a, 9c | Done (7202d6d). Needs a person for one try in Claude Code |
| 8h | Texts, demo and release checks | 8f, 8g | | | to do |
| 9a | Real use, and a preview build | none | | 8g, 9c | to do, needs a person |
| 9b | The server's version in the summary | 8c | | | Done (ee16be4) |
| 9c | Asking inside the app: experiment and design | 8c | | 8g, 9a | Done (d3d25fe). The chat of Claude Desktop and Cursor were not tried |
| 9d | Asking inside the app: build | 9c, 8g | | | to do, needs a person for the tries in the apps |
| 9e | New releases wait | 9b | | 9a, 9d | Done (67907e7) |
| 9f | What a calm review shows | 8c, 9b | | 9a, 9e | Done (920fde7, 07e71a1) |
| 9g | Security fixes, and what waits | 9e | | 8d, 9a, 9d | Done (4f38a55) |

Tier is filled by a difficulty rating, or left blank. Status is `to do`, `blocked (finding N)` while a design finding it depends on is unsettled, or `Done (<commit>)`.

3b and 5a both edit `.goreleaser.yaml` and the release workflow, so they do not run at the same time. Either can go first.

The 5 working days of real use that 5c asks for can start as soon as 8c is Done, because they have to show how the list works. The use in 9a comes before them and does not count for that gate.

**The order of what is left** ([decision 44](decisions.md), [decision 45](decisions.md)): 9a starts now. Then 8c, 9b, 8g, 9c, 9f, 9e, 9g, 8d, 9d, 8e, 8f, 8h and 5c ([change 36](changes.md) put 9e before 9d, and [change 40](changes.md) 8d). All of it is in v0.2.0.

## Slices

### 1a. Say what a tool can newly do

- **Builds:** `internal/ability` with `Line`, `Tool` and `Instructions`: all kinds of both tables, the input rules and the five conditions for `accepts-less`, the limit of 200 lines, and where an excerpt starts (`Detail`, `Hidden`). `internal/words` with `Budget`, `Diff` and `Edit`, moved out of `internal/display/words.go`, which then uses it. `Start` and `End` in `risk.Finding`. It is a slice of its own because the review, the demo and the evaluation all stand on it, and because its main promises can be tested without a screen.
- **Read:** `review.md`: What a tool can newly do; Text that counts; What a new tool says about itself; Nothing is left out; Order and space, the Rank bullet; Order and space, the Excerpts bullet; Rules and limits; Interfaces; Tests. `docs/DESIGN.md`: Input and comparison rules. `docs/DESIGN-GUARD.md`: Risk rules. `internal/display/words.go` (`wordEdits`, `hunks`). `internal/risk/risk.go` (`Finding`, `scanText`, `weakerHints`). `internal/diff/diff.go` (`Compare`). `cmd/mcpstet/guard_test.go` (`TestImportRules`).
- **Decisions:** 5, 6, 10; guard decision 10.
- **Done when:** the Tests rows from "Random pairs of tools (fuzz)" to "Attack after 5,000 harmless added characters" pass, each as a named test, the last one on `Detail`. A new fuzz test for "Every changed leaf is covered by a line" runs in CI and is listed in `CONTRIBUTING.md`, and `FuzzWordEdits` runs from `internal/words`. `TestImportRules` holds `internal/ability` to its allowed imports. No output of any command changes.
- **Tests:** a wrong `accepts-less` is the worst fault here. Besides the listed cases, a second fuzz test makes a random schema change and random inputs, and fails if a simple checker for the table's keywords finds an input that only the new version accepts while the line says `accepts-less`.
- **Not in this slice:** drawing, width, escaping and cutting excerpts to a row (1b). The check with an independent validator on real data (4a).

### 1b. One-screen review for `snapshot` and `approve`

- **Builds:** `internal/display/overview.go` with the new `Item`, `Review`, `Note` and `Overview`: items, second row, groups, rank, fitting, excerpts, width, small and unknown screens, and the notes for hidden characters, outside references, the candidate and what was not opened. Full views that break their own rows. The command loop in `cmd/mcpstet/ask.go`, and `confirmer` with `size()`, `discard()` and no reading ahead. `snapshot` and `approve` use it, with risk findings.
- **Read:** `review.md`: The overview; Order and space; Commands at the prompt; Approving; Rules and limits; Interfaces; Failure handling; Tests. `docs/DESIGN.md`: Display rules; Writing and confirmation. `cmd/mcpstet/confirm.go` (`confirmer`, `terminal`, `readLine`, `feed`, `page`). `cmd/mcpstet/main.go` (`snapshot`, `approve`, `ask`). `internal/display/review.go` (`Review`, `Approval`, `Inventory`, `printReview`, `printInventory`).
- **Decisions:** 1, 3, 7, 8, 9.
- **Done when:** the Tests rows after "Attack after 5,000 harmless added characters" pass for `snapshot` and `approve`, apart from those about how the server starts. Saved output pins the first review of Chrome DevTools MCP 1.14.0 and its change from 1.13.0 (`testdata/chrome-devtools-mcp`) at 80 by 24, at most 24 rows each. 2,000 changed tools reach the overview within the 1 second target on the builder's computer, with the measured time in the pull request. The output of `diff` and `verify` is unchanged. The guard still works with the review it has today.
- **Needs a person:** the row "By hand on Windows", in a real terminal.
- **Open inside this slice:** the guard needs the old review until 1c, but the new type takes the name `Review`. Recommended: rename the old type and its loop, keep them only for `guard.go`, and let both share the terminal code, so that throwing away waiting input and refusing a name without Enter hold for the guard at once.
- **Not in this slice:** the items for how a server starts and for definitions found in results, and the notes that only the guard uses (1c). The note `Same list as` (2b). This is the largest slice: commit the drawing first, then the loop.

### 1c. The same review for the guard

- **Builds:** `guard on`, `guard review` and `guard review --seen` use the new review: the items `how it starts` and definitions found in results, `loads-tools` as designed for each command, the notes for damaged approvals, partly protected, blocked and shared servers, and the longer explanations after an approval. The old review type, its loop and the code that only they used are removed.
- **Read:** `review.md`: The overview; Order and space, the Notes bullet; Commands at the prompt; Approving; Tests. `docs/DESIGN-GUARD.md`: Reviewing; Tools behind other tools; Shared project servers. `cmd/mcpstet/guard.go` (`guardOn`, `protect`, `approvedBefore`, `advice`, `partlyProtected`, `restarted`, `newLoaders`, `reviewHeld`, `reviewSeen`, `definitions`). `internal/display/definitions.go` (`Definitions`).
- **Decisions:** 3, 7, 8, 9; guard decision 7.
- **Done when:** saved output pins `guard on` for Chrome DevTools MCP 1.14.0 as shown under The overview. A test for each guard command approves, refuses, and is refused while a dangerous item is unopened; after each refusal nothing was written and what was held stays held. A review whose only item is how the server starts asks its question. `TestChangedReviewWritesNothing` passes. A search finds no use of the old review.
- **Open inside this slice:** the demo needs the same step from a gate result to a review, and must not import `internal/guard`. Recommended: a function in `internal/display` that takes the approved list, the new list and the notes, used by `guard.go` now and by `internal/demo` in 3a.
- **Not in this slice:** which servers are found, restart lines for each app, and the note `Same list as` (2b).

### 2a. Check Claude Desktop's settings on Windows

- **Builds:** a written answer to the open question in `apps.md`: does the packaged Claude Desktop on Windows read a change that a normal terminal writes to its settings file, and does the change survive a restart of the app? It names the app's version, the path used, whether both paths are one file, and what happened. No program code.
- **Read:** `apps.md`: Where servers are found; Open questions. `docs/DESIGN-GUARD.md`: Finding and changing client settings.
- **Decisions:** 2.
- **Done when:** the answer is in `apps.md` with its date. If it is no, a design change is proposed that lists Claude Desktop on Windows as not covered, as the open question says, and it is approved before 2b starts.
- **Needs a person:** all steps in the real app. Back up the settings file, use a harmless test server and today's `mcpstet guard on --config <file>`, quit the app completely, open it again, and see whether the server runs through the guard. Then undo it with `guard off`. Use a terminal that was opened from Windows: a program started by Claude Desktop, including an agent running in it, can see a private copy of the file and would give a wrong answer.
- **Not in this slice:** any search for settings (2b). The full check of holding a change in each app (5c).

### 2b. Find and protect servers in three apps

- **Builds:** `clients.App`, `Find`, `Problem` and `Settings.App`; the files of Claude Code, Claude Desktop and Cursor on three systems; `--app`; each app's variables, start folder and restart line; `envFile` message; shared Cursor servers left alone; the note `Same list as "<name>" in <app>, which you approved.`; grouped output of `guard on` and `guard status`, and `app` in `--json`.
- **Read:** `apps.md`: Where servers are found; What differs between the apps; Shared Cursor servers; The same server in several apps; Commands and output; Interfaces; Failure handling; Tests. `docs/DESIGN-GUARD.md`: Finding and changing client settings; Shared project servers; Setup and daily use. `internal/clients/clients.go` (`Load`, `Settings`, `Server`, `Launch`). `internal/clients/entry.go` (`expand`, `newID`). `cmd/mcpstet/guard.go` (`parseGuard`, `guardOn`, `guardOff`, `guardStatus`, `pick`, `notCovered`, `place`).
- **Decisions:** 2, 11, 12, 13, 14; guard decisions 11 and 18.
- **Done when:** every row of the Tests table passes on Windows, macOS and Linux in CI, with settings in temporary folders and never the real ones. A server protected with `--config` before this slice keeps its id and approvals. If 2a's answer was no, the approved change is what gets built.
- **Not in this slice:** the by-hand checks in the real apps (5c). The path written into the settings (5a). Which apps the README names as checked (5b, then 5c).

### 3a. `mcpstet demo` and the first minute

- **Builds:** `internal/demo` with `Changes`, `Check` and `Result`; `cmd/mcpstet/demo.go`, which plays the story with the real review; the text of `mcpstet` without a command; `--help` with `demo` and `guard` first.
- **Read:** `demo.md`: The story; In the terminal; Interfaces; Tests. `launch.md`: The first minute; Tests. `cmd/mcpstet/main.go` (`run`, `command`). `cmd/mcpstet/ask.go` (`ask`). `internal/gate/gate.go` (`State`, `List`, `Outcome`). `docs/DESIGN.md`: Command contract.
- **Decisions:** 4, 25.
- **Done when:** each change gives the state in the story's table through the real gate. `mcpstet demo` in an empty home folder exits 0 and creates no file, with and without a terminal, after an approval, a refusal and Ctrl+C, and an argument exits 2. `mcpstet` alone prints the designed text on stderr and exits 2, in a terminal and without one. `TestImportRules` keeps `os` and `internal/guard` out of `internal/demo`.
- **Not in this slice:** the browser (3b, 6a). The README (5b).

### 3b. The checker for the browser

- **Builds:** `cmd/demo-wasm`, only for `js/wasm`, with `mcpstetDemo.changes()` and `check()`; `mcpstet-demo_<version>.zip` in the release with the program, `wasm_exec.js` and its license, and `example.json`; a CI step that builds it, runs `check` and holds the size under 2 MB with gzip.
- **Read:** `demo.md`: Interfaces; In the browser; Tests. `.goreleaser.yaml`. `.github/workflows/ci.yml` (`release-dry-run`). `.github/workflows/release.yml`. `CONTRIBUTING.md`: Rules that matter here.
- **Decisions:** 4, 19, 20.
- **Done when:** a CI test runs the built program and gets the designed answers for 0, 4,000 and 4,001 characters, HTML, an invalid id, and widths below 40 and above 100. Its overview for each change is the same as from `internal/demo` at the same width. The release dry run holds the zip with all its files, and the zip is in `checksums.txt`. `example.json` is the program's own result, not written by hand.
- **Open inside this slice:** what runs the program in CI. Recommended: Node, which GitHub's runners have, with the same `wasm_exec.js` that ships.
- **Not in this slice:** the panel, the site's content policy, and how it looks on a phone or without scripts (6a). Homebrew and winget files (5a).

### 4a. The evaluation program and planted attacks

- **Builds:** the Go module `eval` with both commands; the check of the data files against `eval/data.json`; the two groups, two halves and one change per server; every measure that a machine can take; the second method for `accepts-less`; `-sample`; `eval/planted.jsonl` with 60 attacks; `eval/testdata`, `eval/README.md`, `.gitignore`, and a CI job.
- **Read:** `evaluation.md`: Data; What is measured; Checking the input rules; Reading by hand; Planted attacks; The program; Tests. `internal/ability` (`Tool`, `Line`). `internal/display/overview.go` (`Review`, `Overview`). `internal/gate/gate.go` (`State`, `List`). `internal/catalog/catalog.go`. `.github/workflows/ci.yml` (`checks`).
- **Decisions:** 5, 6, 15, 16, 17.
- **Done when:** all four rows of the Tests table pass. The made-up data gives the exact numbers in a saved file. All 60 planted attacks are read, held, and have the designed fields. CI builds and tests `eval`, and the root `go.mod` is unchanged. That planted attacks were not written to suit the rules is held by review only.
- **Needs a person:** approving the JSON Schema validator, a new dependency of `eval` only. Offer two candidates with their license, supported drafts and size.
- **Open inside this slice:** the row counts of the v0.1 review, which 1c removed for approvals. Recommended: for changes, `Comparison.Review()`, which `mcpstet diff` still prints; for first reviews, the full view of every item, which holds what v0.1 printed. Both are said in the results.
- **Not in this slice:** running it on the real data, and any change to rules or layout (4b).

### 4b. First run and one round of tuning

- **Builds:** a run on the real data, and at most one round of fixes to `internal/ability`, the overview or the risk rules, found by reading changes of the `tuning` half only. A short log in `eval/README.md` with the commit, the numbers before and after, and what was changed.
- **Read:** `evaluation.md`: Data; What is measured; Checking the input rules; The program. `launch.md`: Release gates. `review.md`: Order and space; What a tool can newly do. `eval/README.md`.
- **Decisions:** 5, 6, 15.
- **Needs a person:** downloading about 420 MB with the commands in `eval/README.md`.
- **Done when:** "Nothing left out" and "Wrong accepts less" are 0 on all changes. "Shown whole" and "On one screen" meet their targets on the `held-out` half, or the one round is used up and the misses are listed. Under 1% is skipped. Every fault fixed has a test in this repository with made-up text, not the text of a real tool.
- **Open inside this slice:** a fault in one of the two measures that must be 0 has to be fixed even if it appears in the `held-out` half. Recommended: fix it, and say so in the results, as Data asks.
- **Not in this slice:** reading by hand, judging blocks, and the published text (4c). A change of the design's rules, which needs approval first.

### 4c. Reading by hand and publishing the results

- **Builds:** `eval/labels.jsonl` with 100 labels; a verdict on every blocked change, up to 200; `docs/EVALUATION.md` with targets, results, every miss by kind, what the data lacks, how to repeat it, and the citation.
- **Read:** `evaluation.md`: What is measured; Reading by hand; Planted attacks; Test with people; Publishing. `launch.md`: Release gates. `eval/README.md`.
- **Decisions:** 15, 17, 18.
- **Needs a person:** all 100 readings, difference first and overview second, and the verdict on every blocked change. A language model writes none of them. An agent prepares the sample, checks the file's form and does the sums.
- **Done when:** every number in `docs/EVALUATION.md` is in `results.json` or can be counted from the labels, and a test or script checks that. No text of a real tool is quoted. Nothing claims faster or better decisions. Missed targets are listed as missed. Which gates of `launch.md` this meets is stated.
- **Open inside this slice:** "Useful to a person" can miss its target here, after 4b used up the round. Recommended: publish it as missed. If the maintainer wants a fix, it is one more round on the `tuning` half with 100 new changes picked with seed 2, and the results say so.
- **Not in this slice:** which numbers the README and the page show (5b, 6b).

### 5a. Homebrew, winget and a path that survives updates

- **Builds:** `internal/guard/program.go`, the rule for the path that `guard on` writes and the refusal in a temporary folder; Homebrew and winget files written by the release workflow, not published by it; install and uninstall texts for each way.
- **Read:** `launch.md`: Installing; Failure handling; Tests; Open questions. `cmd/mcpstet/guard.go` (`guardOn`, `exists`). `.goreleaser.yaml`. `.github/workflows/release.yml`. `CONTRIBUTING.md`: Releasing. `docs/DESIGN-GUARD.md`: Starting and stopping servers.
- **Decisions:** 22, 23.
- **Needs a person:** creating the tap repository, and saying yes before anything is sent to it or to Microsoft's repository.
- **Done when:** the first three rows of the Tests table pass on Windows, macOS and Linux. The release dry run writes both files, and `goreleaser check` passes. The winget file passes `winget validate`. No workflow step publishes to another repository without approval.
- **Open inside this slice:** the kind of Homebrew file. GoReleaser has [deprecated](https://goreleaser.com/resources/deprecations/) its formulas in favor of casks, and for an unsigned program its casks need a step that switches off the macOS check on the downloaded file. Recommended: do not switch off a security check for a security tool. Try a plain formula that the workflow fills in from a template, and keep the archive for macOS if that shows a warning, as Installing says. Ask the maintainer before choosing the cask.
- **Not in this slice:** the zip for the browser (3b). Installing on clean computers (5c). The README's order (5b).

### 5b. The new README

- **Builds:** `README.md` in the nine designed parts; the picture of the overview with a blocked change, made from real output, and the test that fails when that output changes; the comparison with other tools, with its date.
- **Read:** `launch.md`: README; Installing; Tests. `evaluation.md`: Publishing; Test with people. `demo.md`: The story. `apps.md`: Tests. `docs/EVALUATION.md`. `README.md`.
- **Decisions:** 1, 18, 24.
- **Done when:** parts 1 to 3 end by line 60. The test compares the picture and the examples with the program's output. All four numbers are in `docs/EVALUATION.md`, and one is a miss. Install ways not yet used on a clean computer are left out, and apps not checked by hand say `not tested yet`. It still says that the guard is not released. Links work. That the comparison is fair, with a source for each claim and the cases where another tool fits better, is held by review only.
- **Open inside this slice:** the link to the browser demo needs a published page (6b). Recommended: leave the link out until then; 5c adds it.
- **Not in this slice:** the version in the install commands, and the results of the checks by hand (5c).

### 5c. Release gates and v0.2.0

- **Builds:** proof for each release gate, the README lines that depend on it, the release notes with the results, and the release.
- **Read:** `launch.md`: Release gates; Installing; Failure handling. `apps.md`: Tests; Failure handling. `CONTRIBUTING.md`: Releasing. `docs/EVALUATION.md`. `README.md`.
- **Decisions:** 22, 26.
- **Needs a person:** 5 working days of real use with 2 servers, one of them in Claude Desktop or Cursor; the checks by hand on Windows and on macOS, in Claude Desktop and Cursor; one person who did not build it; a yes for each tag, release and package entry. An agent prepares the checklists and the form of the log, and fixes what they find.
- **Done when:** each row of the Release gates table has its proof, or the exact text the table allows instead. `ability`, `risk`, `gate` and the overview are unchanged since the commit that `docs/EVALUATION.md` names, or the evaluation was run again. v0.2.0 is published, its attestation verifies, and each install way in the README gave that version on a clean computer.
- **Open inside this slice:** two gates need a build that can be installed before the release exists. Recommended: a release candidate, `v0.2.0-rc.1`, which the release workflow already marks as a prerelease. Homebrew can point to it from the tap, winget can install from the local file, and the outside person uses it.
- **Not in this slice:** publishing the project page (6b).

### 6a. Browser panel, in the site's repository

- **Builds:** the panel of the live demo: the finished example as page text, `Try it yourself`, the three changes, editing, opening, deciding, and the loading and failure states; the files from `mcpstet-demo_<version>.zip` with their version and SHA-256; `'wasm-unsafe-eval'` in the site's content policy.
- **Read:** `demo.md`: The story; In the browser; Interfaces; Tests. `review.md`: Approving. `launch.md`: Project page. In the site's repository: its agent instructions, its design system, its content policy, and the existing draft of this page.
- **Decisions:** 4, 7, 19, 20, 21.
- **Done when:** in a real browser, the panel works with the program loaded, blocked and stopped while running, without scripts, with a keyboard only, at 360 pixels wide and at 200% zoom. HTML typed into the field appears as text. The program loads only after the button is pressed, and typing sends no request. Approving is refused until the dangerous item was opened. The site's own checks pass.
- **Open inside this slice:** where the zip comes from before v0.2.0 is out. Recommended: a dry run of the release for building, then the published one before the page goes live, with its hash.
- **Not in this slice:** the page's other texts and going live (6b).

### 6b. Project page, in the site's repository

- **Builds:** `/projects/mcpstet/` around the panel: the opening, the three decisions, the results with their misses, the limits and the state of the project. It replaces the draft's text about v0.1.0.
- **Read:** `launch.md`: Project page. `evaluation.md`: Publishing; Test with people. `docs/EVALUATION.md`. In the site's repository: its agent instructions, its design system and the existing draft.
- **Decisions:** 5, 6, 18; guard decisions 3, 4, 7.
- **Needs a person:** approving the exact version before it is published.
- **Done when:** every number is in `docs/EVALUATION.md` and names its version. The state matches the releases page. Nothing claims users, ratings, or faster or better decisions. The page works without scripts, apart from the live part. Each decision links to code that exists. The site's own checks pass. That the first 10 seconds and the first minute give what the table says is held by review only.
- **Not in this slice:** the link from the README (5c).

### 7a. Changes as cards

- **Builds:** in `internal/display`, the items of a review as data: marked texts and inputs, the sentences, and what else is known about each tool. `internal/page` holds the script and the style that draw them. `eval -try` picks changes from the `tuning` half, and `eval -read` shows them.
- **Read:** `page.md`: What the page shows; How it fits the code; Tests. `review.md`: Nothing is left out; Order and space.
- **Decisions:** 5, 6, 10, 27.
- **Needs a person:** reading the 10 changes. If most of them still do not say what they mean, the sentences change before 7b starts.
- **Done when:** a test with random pairs of tools finds every changed value on a card. Each rule and each kind of line has its sentence. Texts with HTML, hidden characters and right-to-left letters stay text. The overview and the full items in the terminal are the same as before.
- **Not in this slice:** approving, the server for reviews, and the commands (7b, 7c).

### 7b. The page and its server

- **Builds:** `internal/page`: serving, keys, `Open`, `Ask` and `Say`, and approving on the page.
- **Read:** `page.md`: When the page opens; Approving; Security; How it fits the code; Failure handling; Tests.
- **Decisions:** 28, 29, 30.
- **Done when:** the rows of `page.md`: Tests that are about the page pass in Chromium, Firefox and WebKit. `TestImportRules` lets only this package use `net/http`, and `TestPageOnlyServes` fails if it is a client.
- **Not in this slice:** the commands (7c).

### 7c. The four commands use the page

- **Builds:** the page in `guard on`, `guard review`, `snapshot` and `approve`, with `--terminal` and `o`. `guard on` reads the next server while one is reviewed. `guard off` says when changes still wait for a review.
- **Read:** `page.md`: When the page opens; Approving; Failure handling; Tests.
- **Decisions:** 27, 28, 29.
- **Needs a person:** one review on Windows and one on macOS.
- **Done when:** the other rows of `page.md`: Tests pass, and every review in the terminal is as before with `--terminal`.

### 7d. Held tools stay listed, and apps hear about approvals

- **Builds:** decisions 32 and 33 in `internal/guard` and `internal/gate`.
- **Read:** `docs/DESIGN-GUARD.md`: the sections about holding, notifications and decision 3.
- **Decisions:** 32, 33; guard decision 3.
- **Needs a person:** a trial in Claude Code, Claude Desktop and Cursor. Until an app was seen to act on it, its text about reconnecting stays.
- **Done when:** a test shows that no unapproved text reaches the app, that a call to a held tool gets the message, and that new tools stay hidden.

### 7e. The readings and the texts use the page

- **Builds:** `eval -read` with the page for the second question, the sample with `-seed 2`, and the texts that `page.md`: What this means for v0.2 names.
- **Read:** `page.md`: What this means for v0.2. `evaluation.md`: Reading by hand; Publishing.
- **Decisions:** 15, 17, 31.
- **Needs a person:** the 100 readings.
- **Done when:** no text says that the review is only in the terminal, and the new README picture is drawn by a test.

### 8a. Changed tools keep working

- **Builds:** in `internal/gate` and `internal/guard`: calls to a changed tool pass, a dangerous one is frozen, no server is stopped because of its list, the note after a failed call, `since` in `held.json`, and one notification for something frozen, at most one per server in 7 days. `guard status` with `waiting` and `frozen`. `internal/demo`, `cmd/demo-wasm` and `eval` follow the new results of the gate, with the smallest change of their texts.
- **Read:** `quiet.md`: What happens to each change; When a person is interrupted; How it fits the code; Failure handling; Tests. `docs/DESIGN-GUARD.md`: What happens to each change; The proxy; Notifications; Data; Threat model; Tests. `internal/gate/gate.go` (`List`, `Server`, `Merge`, `Allowed`, `Waits`, `Dangerous`). `internal/guard/proxy.go` (`admit`, `allowed`, `answered`). `internal/guard/store.go` (`heldDocument`).
- **Decisions:** 34, 35, 36, 37; guard decisions 3, 6, 8, 29.
- **Done when:** the rows of `quiet.md`: Tests pass that are not about the list, the summary or the word limits. The fuzz tests of the gate and the proxy check that no definition that is not approved reaches the client and that no frozen tool is called. A search finds no code that stops a server because of a finding. `SECURITY.md` says which calls may reach a server now. `docs/DESIGN-GUARD.md` describes what is built, without the pointers of change 12 that it no longer needs.
- **Tests:** a wrong pass is the worst fault here. Break each condition of `Allowed` once and see a test fail.
- **Open inside this slice:** `gate.Definition`s found in results keep their own rules (guard decision 14). Until 8c, a review with a frozen item is approved as a whole, as today.
- **Not in this slice:** the look of the review (8b), and deciding a frozen tool on its own (8c). The panel on the site is from the old demo and stays so until 8h.

### 8b. The summary

- **Builds:** first `docs/v0.2/quiet-mockup.html`, with made-up servers: something frozen, something worth a look, nothing unusual, a first review with 33 tools, and the list of 8c. Then `Review.Summary()` in `internal/display`, the page with the summary on top and the cards behind a click, the summary in the terminal, and approving without scrolling.
- **Read:** `quiet.md`: The summary; Approving; How it fits the code; Tests. `page.md`: What the page shows; Why it matters; Approving; Security. `review.md`: What a tool can newly do; Nothing is left out. `internal/display/cards.go`. `internal/page/page.go` (`Ask`).
- **Decisions:** 34, 38; 6, 10, 28.
- **Needs a person:** a yes to the mockup before the page is built, and one real review on the new page.
- **Done when:** the counts of the summary add up to the items in a test with random reviews, and every changed value is still on a card. The summary holds at most 80 words for 9 of 10 `tuning` changes. Every sentence is fixed and none says safe, clean or low risk. The page works with the keyboard only, at a phone's width, in dark mode and with large text, in Chromium, Firefox and WebKit. `page.md` and `SECURITY.md` say what is asked for before approving now.
- **Not in this slice:** the list, `Approve all`, and frozen tools on their own (8c). AI opinions (8d).

### 8c. The list of what waits

- **Builds:** `guard review` without a server as one list with the three groups, `Approve all` for the last one, and frozen tools decided apart from the rest of their server.
- **Read:** `quiet.md`: The list; The summary; Approving; Failure handling; Tests. `docs/DESIGN-GUARD.md`: Reviewing; Data. `cmd/mcpstet/guard.go` (`reviewHeld`). `cmd/mcpstet/tab.go`. `internal/gate/gate.go` (`Candidate`, `Merge`).
- **Decisions:** 36, 37, 38; 28.
- **Done when:** the rows of `quiet.md`: Tests about the list pass. A test approves three waiting changes of a server with one frozen tool and finds the frozen one as before, in the approvals and in `held.json`. A change that arrives while the list is open is not approved by any button.
- **Tests:** each approval names exactly the versions that the page showed. Send one past the page with another version, and it is refused.
- **Not in this slice:** the group of what the AI let through (8e).

### 8d. The AI check gives an opinion

- **Builds:** `internal/reviewer` with the question, the prompt, the schema, the strict check and the fixed sentences; running it from `guard run`; `opinions.json` and the settings file; `guard check on` and `off`, which say that it only gives an opinion; the ready made command for Claude Code; the opinion on the summary and in `guard status`; the verdict and its codes in `mcpstet_changes`, which 8g built without them.
- **Read:** `reviewer.md`: It will be fooled; What it gets and answers; How it runs; Tools for the user's agent; How it fits the code; Failure handling; Tests. `checked.md`: The AI check; How it fits the code. `quiet.md`: The summary. `internal/guard/launch.go`. `cmd/mcpstet/guard_test.go` (`TestImportRules`). The documentation of Claude Code that `reviewer.md` links.
- **Decisions:** 39, 59, 60; guard decision 10.
- **Needs a person:** a yes before the first run through their Claude Code, which uses their plan. The first runs use made-up texts only.
- **Done when:** first, a run by hand shows whether the command works with the user's sign-in, that `system/init` names no tool and no MCP server, that a hook in the user's settings does not run, and how long it takes. `reviewer.md` says what was found. Then the rows of `reviewer.md`: Tests about answers, the environment and failures pass with a made-up reviewer. No test calls a real model.
- **Not in this slice:** letting anything through (8e), measuring how good it is (8f), and the question in `guard on` (8h).

### 8e. The AI check decides

- **Builds:** in `internal/gate`, the texts in use, the combinations and the tools that were turned off, for `List`, `Allowed`, `Server`, `LoadsTools`, `RunsHeld` and `Parts`. The definitions in `opinions.json`, and `off.json`. The groups `Your AI already uses these` and `Turned off by you`. `mcpstet_hold` in `mcpstet mcp`. The mark for tools that delete, if a try shows that it works. Deciding exists only in tests and in `eval`.
- **Read:** `checked.md`, all of it. `reviewer.md`: Tools for the user's agent; Attacks on this design; Tests. `quiet.md`: The list. `internal/gate/gate.go`. `internal/gate/found.go` (`LoadsTools`, `RunsHeld`). `internal/guard/proxy.go`.
- **Decisions:** 59 to 61; guard decisions 4, 7.
- **Needs a person:** the try of the mark in Claude Code.
- **Done when:** the rows of `checked.md`: Tests about the check pass, each as a named test. A fuzz test with a check that always says `own_use` runs in CI and is listed in `CONTRIBUTING.md`. No command of a normal build lets the check decide. The import test of 8g still shows that `mcpstet mcp` cannot write an approval.
- **Tests:** the worst fault is a text that nothing checked and nobody approved. Besides the listed cases, random runs of updates, answers, clicks and lost files are compared with a simple model of the rules.
- **Not in this slice:** the measurement (8f), and offering it (8h).

### 8f. Measuring the summary and the reviewer

- **Builds:** the table of [the headline](evaluation.md#the-headline-designed) with the count of how often a person is asked, the pick of published attacks, the replay with the two false reviewers, the word counts, the 200 and 40 new attacks, the count of attacks that stay calm without their words shown, the loop with 50 tries, the page for the person's 30 minutes, and the published results. It also publishes the 21 verdicts and the 14 readings that exist, and takes out the code for the 100 readings.
- **Read:** `evaluation.md`: Data; What is measured; Planted attacks; The headline; Measuring the summary and the reviewer; The program; Publishing. `checked.md`: The AI check; Before a release. `calm.md`: What stays open. `eval/README.md`.
- **Decisions:** 15, 17, 18, 42, 61, 62, 63.
- **Needs a person:** a yes to sending the recorded texts to the maker of the model and to the expected cost, before the first run. A yes before a set of published attacks is downloaded. The person's own attacks. The 30 minutes. An agent never fills in these answers.
- **Done when:** the prompt and the limits were set on `tuning`, then everything was measured once on `held-out`. `docs/EVALUATION.md` starts with the table of the headline and has every target with its result, also the missed ones, the model and its cost. It says whether letting through may be offered.
- **Not in this slice:** changing a target after seeing its result. That is a change of the design and needs a yes.

### 8g. Tools for the user's agent

- **Builds:** `mcpstet mcp` with three of the four tools: `mcpstet_status`, `mcpstet_changes` without a verdict, and `mcpstet_text`. `guard agent on` and `off` with `--text`. It comes before the reviewer, because it is what tells a person about a new tool.
- **Read:** `reviewer.md`: Tools for the user's agent; Attacks on this design; Tests. `apps.md`: Where servers are found. `docs/DESIGN-GUARD.md`: Finding and changing client settings. `internal/guard/message.go`.
- **Decisions:** 41, 45; 2, 13.
- **Needs a person:** one try in Claude Code: ask the agent what waits and what a change means.
- **Done when:** no server text is in any answer without `--text`, apart from names of the allowed form, in a test with hostile names and texts. An import test shows that this command cannot write an approval. `guard agent on`, then `off`, leaves the settings file as it was, byte for byte.
- **Not in this slice:** remote use, and any tool that approves. The verdict in `mcpstet_changes` (8d), `mcpstet_hold` (8e), and a tool that asks the person inside the app (9c, 9d).

### 8h. Texts, demo and release checks

- **Builds:** the README with its picture, `SECURITY.md`, `CONTRIBUTING.md`, `mcpstet demo` and its story, `release.md` with checks for the new behavior, and the release notes. The question in `guard on` and a check that decides in normal builds, only if 8f allows it, with the sentences for the README.
- **Read:** `quiet.md` and `reviewer.md` without How it fits the code and Tests. `asking.md` without How it fits the code and Tests. `checked.md` without How it fits the code and Tests. `launch.md`: README; Release gates. `demo.md`: The story; In the terminal. `release.md`. `docs/EVALUATION.md`.
- **Decisions:** 4, 18, 19, 24, 34 to 41, 44 to 49, 57 to 62.
- **Needs a person:** a yes to letting the check decide in normal builds.
- **Done when:** a search finds no text that says a changed tool is refused, a server is stopped, or everything has to be on screen first. Every promise in the README has a test or a result behind it. The panel of 6a has a list of what has to change in the site's repository.
- **Not in this slice:** the checks themselves and the release (5c), and the site (6a, 6b).

### 9a. Real use, and a preview build

- **Builds:** no program code at first. The maintainer protects their own servers and keeps the log in `release.md`. What that finds is fixed. After 8c, a preview build `v0.2.0-alpha.1` goes out with the usual release steps. The release workflow already marks such a tag as a prerelease and checks its version fields. The README names it under Install, as a preview.
- **Read:** `launch.md`: Release gates; Installing. `release.md`: Real use; First use by someone else. `CONTRIBUTING.md`: Releasing.
- **Decisions:** 26, 43, 44.
- **Needs a person:** `mcpstet guard on`, in a terminal that they opened. Each day's line in the log. A yes to the tag.
- **Done when:** at least 2 real servers are protected and the log has its first lines. The preview is on the releases page as a prerelease, and its attestation verifies. The README still says that the guard is not released.
- **Not in this slice:** Homebrew and winget, and the 5 days of the gate (5c).

### 9b. The server's version in the summary

- **Builds:** the guard keeps the version that a server gives about itself, `serverInfo.version`, with the approvals and with what waits. The summary gets its fixed line, on the page and in the terminal, and `guard status --json` has the version too.
- **Read:** `quiet.md`: The summary. `docs/DESIGN-GUARD.md`: Data; The proxy. `internal/catalog/catalog.go` (`envelope`). `internal/guard/store.go`. `internal/display/summary.go`.
- **Decisions:** 10, 38, 46.
- **Done when:** a version is shown only in the allowed form. A test with HTML, hidden characters and 10,000 characters shows nothing of them. The line counts toward the 80 words of the summary, and the limit still holds on the `tuning` half. Approvals from before this slice, which have no version, are still read.
- **Not in this slice:** checking the version against a package registry, which needs the network. Raising or lowering a level because of it.

### 9c. Asking inside the app: experiment and design

What is known, read on 2026-12-23 and not tried:

- In [MCP 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/client/elicitation), a server asks the person by answering a request with an `InputRequiredResult`. The app shows the question and sends the request again with the answer. In `url` mode the app opens a page after the person agreed, and what happens there does not pass through the app.
- The specification does not say that a person has to answer.
- [Claude Code's documentation](https://code.claude.com/docs/en/mcp) says it shows a dialog, and that a hook in the user's settings can answer without one. It does not say whether the model can.
- The guard itself has no good moment to ask. The AI never sees a new tool, and a changed tool works without a question (decision 37). So the likely place is one more tool in `mcpstet mcp`, which the agent calls when the user wants to decide, and whose only effect is the app's question.

- **Builds:** answers under Experiments in `docs/DESIGN-GUARD.md`, with the date and the version of each app, and a design module for approval. No program code that stays.
- **Questions for the experiment,** in Claude Code, Claude Desktop and Cursor, for both protocol generations: Is there a dialog? Can the model answer it, or see the answer? What do hooks, `claude -p` and modes without questions do? Does `url` mode open the review page, and what does the person agree to first?
- **The design has to settle:** whether the dialog may approve at all, or only open the review page. For which levels: recommended is never for `Needs you`. What an agent that was taken over can do with it, such as asking again and again. Which process shows the page and writes the approval, since the proxy never does (guard decision 7). How decision 41 reads afterwards: the agent may start a question and never answer one.
- **Read:** `reviewer.md`: Tools for the user's agent; Attacks on this design. `page.md`: Approving; Security. `docs/DESIGN-GUARD.md`: Threat model; Experiments. `SECURITY.md`.
- **Decisions:** 28, 37, 41; guard decision 7.
- **Needs a person:** the tries in each real app, and a yes to the design.
- **Done when:** every question has its answer, or `not supported`. The design is approved, or dropped with the reason in `changes.md`.
- **Not in this slice:** building it (9d).

### 9d. Asking inside the app: build

- **Builds:** `mcpstet_review` in `mcpstet mcp`, with its question, its limits and its fixed answers. `guard review --from-app`, which shows the review on the page alone, cannot approve what is `Needs you`, and ends when the app does. The function in `internal/guard` that starts it. The texts that `asking.md`: Decisions lists, guard decision 7, and what `guard agent on` says.
- **Read:** `asking.md`, all of it. `page.md`: When the page opens; Approving; Security; Failure handling. `reviewer.md`: Tools for the user's agent; Attacks on this design. `quiet.md`: The list; Approving. `docs/DESIGN-GUARD.md`: Experiments, number 13. `SECURITY.md`. `internal/agent/serve.go` (`Serve`, `handle`). `cmd/mcpstet/tab.go`. `cmd/mcpstet/review.go` (`guardReview`, `onList`, `inTurn`). `cmd/mcpstet/agent_test.go` (`TestAgentCannotWrite`).
- **Decisions:** 28, 37, 41, 48, 49; guard decision 7.
- **Needs a person:** the tries by hand in `asking.md`: Tests, in the real apps, with a real change that waits.
- **Done when:** first, a try shows whether both apps show a form without fields with MCP 2025-11-25, and `asking.md` says what was found. Then the rows of `asking.md`: Tests pass, each as a named test. `TestAgentCannotWrite` still refuses every way to write, and allows one start of a program with fixed arguments. No test opens a real browser. The user's tries are written down with date and version.
- **Tests:** the worst fault is an approval that nobody gave. Besides the listed cases, try to approve through every message that the app or the page can send.
- **Not in this slice:** approving in the app's question, links (`url` mode), MCP 2026-07-28 in `mcpstet mcp`, and presenting this in the README (8h). Its line that a review starts in a terminal changes here.

### 9e. New releases wait

- **Builds:** `internal/release`: finding the program, the package and its version in a command, the date, and the flag. `releases.json`. The start date in `guard on`, `guard run` and `guard off`. `guard update <server>`. Finding a limit that the user set. The lines in `guard status` and in the first review.
- **Read:** `checked.md`: New releases wait; How it fits the code; Failure handling; Tests; What stays open. `docs/DESIGN-GUARD.md`: Finding and changing client settings; Starting and stopping servers; Data; Threat model. `internal/risk/risk.go` (`Package`). `internal/guard/launch.go`, `read.go`, `proxy.go` (`Run`). `cmd/mcpstet/guard.go`.
- **Decisions:** 57; guard decision 18.
- **Needs a person:** a yes to starting their own servers with the date, for the last criterion.
- **Done when:** the rows of `checked.md`: Tests about commands, limits, releases and the start date pass, each as a named test, without a real registry. A server never gets another argument or variable than before. Then a try with real servers shows how much slower a start is and whether one still starts without a network, and `checked.md` says what was found.
- **Tests:** the worst faults are a server that no longer starts, and a fresh release that starts although the user was told that it waits.
- **Not in this slice:** asking npm anything about versions or holes (9g), so nothing names a version that waits yet. The AI check (8d, 8e).

### 9f. What a calm review shows

- **Builds:** first a mockup of the summary with its new row, for approval. Then: the row `The new words` and the number of new words in `display.Summary`, on the page and in the terminal. The two sentences that replace `Approve it when you like`. The name check in `internal/ability`, with its line, its count in a first review and its notice. The check for text that is not English, with its notice. The error for an array in `internal/catalog`.
- **Read:** `calm.md`, all of it. `quiet.md`: The summary; Approving. `review.md`: Text that counts; What a new tool says about itself. `docs/DESIGN.md`: Input and comparison rules; Display rules. `internal/display/summary.go`. `internal/page/summary.go`. `internal/ability/ability.go` (`Says`). `internal/catalog/catalog.go` (`readEnvelope`).
- **Decisions:** 6, 34, 38, 50 to 56.
- **Needs a person:** a yes to the mockup, before any code.
- **Done when:** a test shows that the row never holds more than 25 words, hidden characters or markup, and that no notification and no tool for agents has it. The softer attack in `mcpstet demo` shows its words. Random reviews still add up, as the test of `quiet.md` asks. The check for English was tuned on `tuning` only, and the two new notices together raise at most 5% of its calm changes. `docs/DESIGN.md` has the new error, and the summary's fixed words are counted again on `tuning`.
- **Tests:** the worst fault is server text that reaches a place where it is read as more than text. Besides the listed cases, a fuzz test puts random text into the row.
- **Not in this slice:** more rules about wording, rules in other languages, and any change to `Approve all`. The new attacks and their measure (8f). Recording the demo page and its video again, which follows this step.

### 9g. Security fixes, and what waits

- **Builds:** the daily question to the user's npm, in the background of `guard run`. Reading its answers in `internal/release`. The start date that moves to a named fix. `--no-lookup`. What waits, in `guard status`, in the list with `Update now`, and in `mcpstet_status`.
- **Read:** `checked.md`: Security fixes do not wait; What you see; How it fits the code; Failure handling; Tests. `quiet.md`: The list. `reviewer.md`: How it runs, for the short list of variables.
- **Decisions:** 57, 58.
- **Done when:** the rows of `checked.md`: Tests about holes and npm's settings pass, each as a named test, with a made-up registry or recorded answers. A test shows that npm gets no variable of the server.
- **Tests:** the worst fault is a fresh release that passes as a security fix.
- **Not in this slice:** the same for `uvx`.

## Coverage

| Part | Slice |
| --- | --- |
| review: The overview | 1b; the items and notes of the guard 1c |
| review: What a tool can newly do; Text that counts; What a new tool says about itself; Nothing is left out | 1a |
| review: Order and space | 1b; where an excerpt starts 1a; notes of the guard 1c; `Same list as` 2b |
| review: Commands at the prompt; Approving; Failure handling | 1b; for the guard 1c |
| review: Rules and limits | 1b; the 200 lines and the word budget 1a |
| review: Interfaces | `words`, `ability`, `risk.Finding` 1a; `display`, `confirmer` 1b |
| review: Tests | up to the attack after 5,000 characters 1a; the rest 1b; how the server starts 1c |
| apps: all sections | 2b; the open question 2a; checks by hand 5c |
| evaluation: Data; What is measured | 4a; the run 4b; the blocks read by a person 4c |
| evaluation: Checking the input rules; Planted attacks; The program; Tests | 4a |
| evaluation: Reading by hand; Publishing | 4c; `-sample` 4a |
| evaluation: Test with people | Out of scope; what may be claimed 4c, 5b, 6b |
| demo: The story; In the terminal | 3a |
| demo: In the browser | 6a |
| demo: Interfaces | `internal/demo` 3a; `cmd/demo-wasm` and delivery 3b; content policy 6a |
| demo: Tests | 3a, 3b; the page 6a |
| launch: Installing | 5a; clean computers 5c |
| launch: The first minute | 3a |
| launch: README | 5b; lines that need a gate 5c |
| launch: Project page | 6b |
| launch: Release gates | 5c; the evaluation gate 4b and 4c; use before the gate's days, and the preview build 9a |
| launch: Failure handling | 5a |
| launch: Tests | path 5a; `mcpstet` alone 3a; picture 5b |
| page: What the page shows; Why it matters | 7a |
| page: Approving; Security; Failure handling | 7b; in the commands 7c |
| page: When the page opens | 7c |
| page: What this means for v0.2 | 7e |
| quiet: What happens to each change; When a person is interrupted | 8a |
| quiet: The summary; Approving | 8b; frozen tools on their own 8c; the server's version 9b |
| quiet: The list | 8c; what the AI let through 8e; versions that wait 9g |
| reviewer: What it gets and answers; How it runs | 8d |
| checked: New releases wait | 9e |
| checked: Security fixes do not wait | 9g |
| checked: The AI check; What you see | 8d, 8e; versions that wait 9g; offering it 8h |
| checked: Before a release | 8f |
| reviewer: Tools for the user's agent | 8g; the verdict 8d; `mcpstet_hold` 8e |
| evaluation: Measuring the summary and the reviewer | 8f |
| asking: all sections | the design 9c; the build 9d |
| calm: all sections | 9f; the new attacks 8f |
| Decisions 1 to 62 | In the entries that cite them |

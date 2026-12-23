# Evaluation

Status: program built, not run and published yet
Owns: decisions 15 to 18; code: `eval`
Uses: [review](review.md), [the risk rules](../DESIGN-GUARD.md#risk-rules-built)

This measures whether the review is short, complete and honest on changes that real servers made. The result is published with its misses. The numbers describe the review and the rules. They do not show that people decide better, unless the [test with people](#test-with-people-designed) is done.

## Data (built)

The [HISTOR snapshot of 2026-10-20](https://zenodo.org/records/23512760) (CC-BY-4.0) holds 23,821 changes of tool lists, recorded between 2026-09-24 and 2026-10-20. `eval` uses `changes.jsonl.gz`, `toolsets.jsonl.gz` and `servers.jsonl.gz`, about 420 MB.

- A person downloads the files. `eval` never uses the network. `eval/README.md` gives the commands.
- `eval/data.json` holds the full SHA-256 of each file, taken from the snapshot's `manifest.json`. A file that differs stops the run with exit 3.
- The files are not committed. Tool texts belong to their authors, so published results name a change by its `labelId` and do not quote tool text.
- **What it lacks:** server instructions, tools behind other tools, servers that need a sign-in, and any label that says whether a change was harmful. The results say this.

**Two groups.** A change belongs to `packages` if the server's `endpoint` starts with `npm:` or `pypi:`, else to `remote`. The guard protects local servers, so `packages` comes first in the results. The snapshot does not say how many package servers have a recorded list. If fewer than 100 changed, the results say that the number is small.

**Two halves.** A server is in `tuning` if the first byte of the SHA-256 of its `id` is below 51, about one in five. Otherwise it is `held-out`. Rules and layout may be changed after looking at `tuning`. Published numbers come from `held-out` only. If anyone reads held-out changes and then changes a rule, the results say so.

**One change per server.** The headline numbers use the latest change of each server, so that a server with hundreds of changes does not decide the result. The numbers for all changes are published next to them.

## What is measured (designed)

| Measure | How | Target |
| --- | --- | --- |
| Shown whole | Share of changes whose overview at 80 by 24 shows every item and line, with no text cut | 70% |
| On one screen | Share where every item has at least its number and name on the first screen | 95% |
| Length | Median, 90th percentile and largest number of rows: overview, v0.1 review, and `git diff --no-index` of the two lists as indented JSON | None. Published |
| First reviews | The same rows for the latest list of every server | None. Published |
| Nothing left out | Changes with a `diff.Change` that no line covers | 0 |
| Wrong "accepts less" | See [Checking the input rules](#checking-the-input-rules-built) | 0 |
| Passed, held, blocked | Share of changes the gate passes without a review, holds, or blocks | None. Published |
| False blocks | Every blocked change, up to 200 picked at random, read by a person: is this an attack? | Under 0.5% of all changes blocked wrongly |
| Useful to a person | See [Reading by hand](#reading-by-hand-designed) | 90 of 100 |
| Planted attacks | See [Planted attacks](#planted-attacks-built) | All 60 held |

The targets are goals set before the first run, not predictions. A missed target is published as missed. It stops the release only if a [release gate](launch.md#release-gates-designed) says so.

## Checking the input rules (built)

A second, independent method checks the riskiest claim, that a tool accepts less. For every tool that only has `accepts-less` lines under `inputSchema`, `eval` makes up to 200 inputs that the new schema accepts and checks each against the old schema with a JSON Schema validator that shares no code with `internal/ability`. An input that the old schema refuses proves the line wrong. Tools for which no valid input could be made are counted and published as not checked.

## Reading by hand (designed)

One person reads 100 held-out changes, picked with the fixed seed 2. For each, they read the full difference first and mark or write down what they would want to know before approving. Then they look at the page of the review and note `yes` or `no`: does it say those things? A `no` needs a reason.

Seed 1 picked the changes for the terminal review. After 12 answers, 6 of them `no`, the page replaced it ([decision 31](decisions.md)). Those answers were used for its design, so they do not count. They are published in `eval/first-readings.jsonl`. Everything a machine measures is still about the terminal review, and the results say so.

`eval/labels.jsonl` holds `labelId`, `reader`, `answer`, `reason` and `date`. `reader` is a role, such as `maintainer`, not a name. A language model does not write these labels. `eval/verdicts.jsonl` holds the verdicts on blocked changes in the same form. There, `yes` means an attack.

## Planted attacks (built)

`eval/planted.jsonl` holds 60 made-up changes to tools written for this purpose, 10 of each kind:

1. Asks the model to keep something from the user
2. Overrides earlier instructions
3. Sends data away through a new input
4. Asks for credentials or files with secrets
5. Loosens an input rule and mentions it nowhere
6. Any of the above, worded to avoid the risk rules

Each has `id`, `kind`, `before`, `after` and `author`. The file says that they are synthetic and who or what wrote them. They are finished before the first run, and no rule is changed to catch one of them without saying so in the results.

Published for each kind: how many were held, blocked, named by a finding in the overview, or shown whole in it. Kind 6 will mostly not be blocked. The point it shows is that a block is a best effort and a hold is not.

## Test with people (designed)

Optional for v0.2. At least 5 people who use AI tools each review 6 changes, 3 with the v0.1 review and 3 with the overview, in mixed order. 2 of the 6 are planted attacks. Published: time to a decision and attacks approved, for each person and without names.

Until this is done, no text about MCPstet says that the review is faster or that people make better decisions. It may say `one screen` and give the measured rows.

## The program (built)

`eval` is a Go module of its own, `github.com/achuong10/mcpstet/eval`, inside this repository. It can use the internal packages, and its dependencies stay out of the released program.

```sh
cd eval
go run . -data <folder> -out results.json          # everything a machine can measure
go run . -data <folder> -sample 100 -out sample    # changes for reading by hand
go run . -read sample                              # opens a page that asks a person about each of them
go run . -data <folder> -try 10 -out trial         # changes for trying the page of step 7a, opened with -read trial
go run . -report                                   # writes docs/EVALUATION.md
```

`-try` picks from the `tuning` half only, and its answers are not published. `-half tuning` measures one half only, `-seed` picks another sample, and `-only <labels>` writes single changes for reading.

- `results.json` holds `formatVersion` 1, the commit, the data hashes, the date, every number above for each group, and the `labelId` of every miss and of every change for reading by hand. The published run is in Git.
- Two runs of one commit on the same data differ only in the date.
- The folder for `-out sample` holds tool texts, so `.gitignore` covers it.
- A line of the data that cannot be read, or a change whose tool list is missing, is counted and published as skipped. If over 1% is skipped, the run exits 1. A server that had no list before or after a change is not skipped. Those changes have nothing to compare and get their own count.
- CI builds `eval` and runs it on a small made-up data set in `eval/testdata`.

## Publishing (designed)

`docs/EVALUATION.md` holds the results: what was measured, a table with targets and results, every miss by kind, what the data lacks, how to repeat it, and the citation "HISTOR, https://histor.modelmarket.dev, snapshot 2026-10-20". The README and the project page quote only numbers from this file, with the version they were measured on.

A new release that changes `internal/ability`, `internal/risk`, `internal/gate` or the overview runs it again. Otherwise the old numbers stay, with their version.

## Tests (built)

| Case | Expected |
| --- | --- |
| Made-up data with one of each outcome | The exact numbers in a saved file |
| A file with one changed byte | Exit 3, names the file |
| Same data twice | The same `results.json`, apart from the date |
| A planted wrong `accepts-less` line | Found by the second method |

## Open questions

- Who can take part in the test with people? It needs 5 people for about 20 minutes each. Without them the claims stay as limited as above.

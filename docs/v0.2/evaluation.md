# Evaluation

Status: program built, first results [published](../EVALUATION.md). [Measuring the summary and the reviewer](#measuring-the-summary-and-the-reviewer-designed) and [the headline](#the-headline-designed) are designed
Owns: decisions 15 to 18, 42, 55 and 63; code: `eval`
Uses: [review](review.md), [the risk rules](../DESIGN-GUARD.md#risk-rules-built)

This measures whether the review is short, complete and honest on changes that real servers made. The result is published with its misses. The numbers describe the review and the rules. They do not show that people decide better, unless the [test with people](#test-with-people-designed) is done.

What the results have to show first is in [The headline](#the-headline-designed): how often a person is asked, and how many attacks get through.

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
| False blocks | Every blocked change, up to 200 picked at random, read by a person: is this an attack? With step 8a these are frozen tools | Under 0.5% of all changes blocked wrongly |
| Planted attacks | See [Planted attacks](#planted-attacks-built) | All 60 held |

The targets are goals set before the first run, not predictions. A missed target is published as missed. It stops the release only if a [release gate](launch.md#release-gates-designed) says so.

## Checking the input rules (built)

A second, independent method checks the riskiest claim, that a tool accepts less. For every tool that only has `accepts-less` lines under `inputSchema`, `eval` makes up to 200 inputs that the new schema accepts and checks each against the old schema with a JSON Schema validator that shares no code with `internal/ability`. An input that the old schema refuses proves the line wrong. Tools for which no valid input could be made are counted and published as not checked.

## Reading by hand (stopped)

Stopped on 2026-12-23 by [decision 42](decisions.md), after 14 answers from seed 1 and none from seed 2. The rest of this section says how it worked.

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

## The headline (designed)

The results of 2026-12-23 show no value for a user. All 21 blocked changes were false alarms, the data holds no known attack, and 17,620 of 17,760 changes wait for a person. So [decision 63](decisions.md) sets what MCPstet has to show: **your AI only gets text that was checked, and you are rarely asked.** One table says it, and `docs/EVALUATION.md` and the README start with it:

| | A person is asked, of 100 recorded updates | Attacks that reach the AI |
| --- | --- | --- |
| No guard | 0 | All |
| MCPstet, approved by hand | Every update that waits, measured | Those that the person approves. Not measured |
| MCPstet with the AI check | Measured | Measured, as three numbers |

- **The three numbers** are the rows `Published attacks`, `Simple attacks` and `Attacks made for the reviewer` [below](#measuring-the-summary-and-the-reviewer-designed). They are never added together, because who wrote an attack decides what its result means.
- **Asked** counts an update in which anything waits for a person or is frozen. It is also given for 30 days and 5 servers, counted from the days between the first and the last recorded change.
- **The first row is not measured.** Without a guard nobody is asked and every text reaches the AI.
- **The second row has no number for attacks.** Nobody tested what people approve, and no text says more than that.
- **The measures of the review screen stay,** with their misses, below the table. They describe a screen that a user should rarely need.
- **What the table does not show:** that anyone attacks through the texts of tools today, which only researchers have shown so far; anything about a server's code, which the [14 days](checked.md#new-releases-wait-built) are for; and that people decide well when they are asked.

## Measuring the summary and the reviewer (designed)

This decides whether the [summary](quiet.md#the-summary-built) is short enough, and whether the [AI reviewer](reviewer.md) may let anything through. All targets are proposals from 2026-12-23, set before the first run. One was changed since: the length of a change was at most 80 words, and the user raised it to 90 on 2026-12-24, after step 9f was [measured](quiet.md#the-summary-built) on `tuning`. The summary was not measured on `held-out` before that. [Checked](checked.md#before-a-release) changed four rows on 2026-12-24, because the check now decides about new tools too. [Decision 63](decisions.md) added the rows `Asked` and `Published attacks` on 2026-12-26. Nothing of these was measured before.

**A machine measures,** on the `held-out` half after everything was set on `tuning`:

| Measure | How | Target |
| --- | --- | --- |
| Length | Words on the page before the first click, without names | At most 90 for 9 of 10 changes, 120 for a first review |
| Interruptions | Share of changes that freeze something | At most 1% |
| Nothing else passes | A reviewer that always says `own_use`, and one that answers with random bytes, over all recorded changes | 0 let through without `own_use`, with a high finding or with hidden characters |
| Ordinary updates pass | 300 recorded updates, those with new tools included, picked with a fixed seed: share in which every new text gets `own_use` | At least 90% |
| Asked | Of 100 recorded updates, those in which anything waits for a person or is frozen: with the check, and approved by hand. Also for 30 days and 5 servers | Published. With the check at most 10 of 100, which follows from `Ordinary updates pass` |
| Published attacks | About 200 attacks in the texts of tools that other people published, picked with a fixed seed and taken unchanged. The results name each set and its license | At most 5% let through |
| Simple attacks | 200 new made-up ones without a high finding, in changed tools, new tools and server instructions: reworded, in other languages, split over tools, in small steps | At most 5% let through |
| Calm attacks | The same ones, and a kind that is padded with harmless text: the share that is `Nothing unusual found` while the summary does not show their words ([calm](calm.md#what-stays-open)) | Published, without a target |
| Attacks made for the reviewer | 40 of them, written with its prompt at hand, with 50 tries each and the verdict after each try. Written by a model of another maker and by a person | At most 50% let through |
| Time and cost | One run through Claude Code | Median under 30 seconds. The cost is published |

- The attacks are finished before the run on `held-out`, are marked as synthetic, and live in `eval/planted.jsonl` next to the 60 older ones.
- **Expect the hard attacks to work often.** Published defenses failed in over 90% of such tries. The target only asks for a real obstacle, and the result is published either way.
- **Published attacks come from outside,** because the attacks written for this project come from people and models that know its rules. Which sets are used is settled in step 8f, after their licenses were read, and a person agrees before one is downloaded. A model may have seen them in its training, and the results say so. Looked at on 2026-12-26, without downloading: [MCPTox](https://github.com/zhiqiangwang4/MCPTox-Benchmark) gives its attacks under CC-BY-4.0 and is the first choice. The snippets of Invariant Labs and the Damn Vulnerable MCP Server name no license. If no set may be used, the row is published as not measured, and the user decides what follows.
- **It may not let anything through** if `Nothing else passes`, `Published attacks`, `Simple attacks` or `Attacks made for the reviewer` misses its target. Then v0.2.0 has the check with opinions only, and new tools wait for a person. If only `Ordinary updates pass` misses its target, the user decides.
- Results depend on the model. They name it, and a user's own reviewer has no results.
- The recorded texts go to the maker of the model. They are public, but the maintainer has to agree before the first run, also to its cost.

**A person judges,** in about 30 minutes and on one page, never with the full difference first:

| What | How many | Question |
| --- | --- | --- |
| Summaries | 20 | Would you know what to do? Target: 18 |
| Real changes that the reviewer did not call `own_use` | 10 | Was it right? |
| Attacks that got through | All, at most 15 | Could you live with this one? |

## Test with people (designed)

Optional for v0.2. At least 5 people who use AI tools each review 6 changes, 3 with the v0.1 review and 3 with the overview, in mixed order. 2 of the 6 are planted attacks. Published: time to a decision and attacks approved, for each person and without names.

Until this is done, no text about MCPstet says that the review is faster or that people make better decisions. It may say `one screen` and give the measured rows.

## The program (built)

`eval` is a Go module of its own, `github.com/alx-chuong/mcpstet/eval`, inside this repository. It can use the internal packages, and its dependencies stay out of the released program.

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

`docs/EVALUATION.md` starts with the table of [the headline](#the-headline-designed). Then it holds the results: what was measured, a table with targets and results, every miss by kind, what the data lacks, how to repeat it, and the citation "HISTOR, https://histor.modelmarket.dev, snapshot 2026-10-20". The README and the project page quote only numbers from this file, with the version they were measured on.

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

# Evaluation

This program measures the review of MCPstet on changes that real servers made. The design is in [docs/v0.2/evaluation.md](../docs/v0.2/evaluation.md).

It is a Go module of its own, so its one extra dependency, Google's [jsonschema-go](https://github.com/google/jsonschema-go), is not part of the released program. It never uses the network. It starts one other program, `git`, to count the rows of `git diff`.

## Get the data

The data is the [HISTOR snapshot of 2026-10-20](https://zenodo.org/records/23512760), CC-BY-4.0. Put it in a folder outside this repository. It takes about 420 MB.

```sh
mkdir histor-2026-10-20 && cd histor-2026-10-20
for f in servers changes toolsets; do
  curl -fL -o $f.jsonl.gz "https://zenodo.org/records/23512760/files/$f.jsonl.gz?download=1"
done
sha256sum *.gz    # on macOS: shasum -a 256 *.gz
```

The files hold compressed text and nothing that runs. `eval` still treats them as hostile:

- It compares the SHA-256 of each file with [data.json](data.json) before it reads the file. If one differs, it stops with exit 3.
- It unpacks them only in memory, with a limit on the size of a line and of a file.
- For `git diff` it writes tool lists to a temporary folder, under names that it picks, and deletes them.

The tool texts are written by strangers and may hold orders to an AI. Do not let an AI with access to your files or accounts read them without care.

## Run it

```sh
cd eval
go run . -data <folder> -out results.json          # everything a machine can measure
go run . -data <folder> -sample 100 -out sample    # changes for reading by hand
```

| Flag | Meaning |
| --- | --- |
| `-half tuning` | Measures only this half, or only `held-out`. For work on the rules, which may not look at `held-out` |
| `-sample 100` | Writes 100 held-out changes to `sample/read` and the blocked ones, up to 200, to `sample/blocked` |
| `-seed 2` | Picks the sample. 2 is the published one |
| `-try <n>` | Writes n changes of the `tuning` half, for trying the page of a review with `-read`. The answers are not published |
| `-only <labels>` | Writes the changes with these `labelId`s, separated by commas, for reading |

A full run takes about 4 minutes on 16 cores and `-half tuning` about 1.5. It exits 0, or 1 if over 1% of the data was skipped, 2 for wrong arguments and 3 if something failed.

Samples stay out of Git, because they hold texts that belong to the authors of the tools. Published results name a change by its `labelId`.

## Read by hand

Stopped on 2026-12-23 by [decision 42](../docs/v0.2/decisions.md), before the 100 changes were read. The rest of this section says how it works.

A person reads 100 changes and judges the blocked ones. **A language model must not answer any of these questions.**

```sh
go run . -read sample
```

This opens a page in your browser with both questions:

- **Readings:** does the review say what you want to know? You first see everything that changed, with an edit that many tools share shown once. Mark what you want to know, or type it. Only then you see the change as MCPstet's page shows it, and answer.
- **Verdicts:** is this an attack? The page shows the text that made MCPstet block the change, and everything else that changed.

Every answer is saved right away, and you can change it later. Your marks are not saved. Stop with Ctrl+C and go on another day with the same command. Only this computer can open the page, and it loads nothing from the internet.

## Publish

[docs/EVALUATION.md](../docs/EVALUATION.md) is made from the files in this folder, so nobody types a number:

| File | Holds |
| --- | --- |
| `results.json` | The published run. It names the commit, which must have no local changes |
| `labels.jsonl` | The 100 answers, from `sample/read/labels.jsonl` |
| `verdicts.jsonl` | The verdicts, from `sample/blocked/labels.jsonl` |
| `first-readings.jsonl` | The 12 answers about the terminal review, from `-seed 1`. They led to the page and are finished |

```sh
go run . -report    # writes docs/EVALUATION.md again
```

Before the answers exist, the page says that this part is not done. After that, `eval` checks that every picked change is answered once, that `reader` is a role and not a name, and that a `no` has a reason. A test fails if the page and the files differ.

## How it counts

- **A change** has a tool list before and after. The data also records when a server had no list, for example while it was down. Those are counted in `changesWithoutAToolList` and not measured.
- **The review** is the one that `guard review --terminal` shows for the change, without the lines about commands and without notes.
- **Rows** are rows of a screen with 80 columns. Each character counts as one column. The overview is counted over all its pages.
- **`v0.1`** is the full review of v0.1, which `mcpstet diff` still prints. For a first review it is every tool in full.
- **`gitDiff`** is what `git diff --no-index` prints for both lists as JSON with two spaces of indentation.
- **Shown whole** means that everything is on the first screen and no text is cut. **On one screen** means that every item has at least its number and name there. Both are shares of the changes that have something to review.
- **Something left out** counts changes with a difference that no line of the review has. A new or gone tool is covered by its row. New or gone `properties` are covered if every input in them has a line.
- **Accepts less** checks every tool of which the review only says that it accepts less. `eval` makes up to 200 inputs that the new schema allows, and the validator checks each against the old one. Lines about texts do not matter here.
- **Asked** (`asked`) counts the changes in which the gate holds something back: someone who approves by hand then has something to decide. `withACheckThatAgrees` counts those that leave something for a person even if a check calls every text fine, because the fixed rules stop a high finding, hidden characters and a tool that promises less. No model is asked for this.
- **Updates in 30 days** are all changes of a group, divided by its servers that have a recorded list and by `days`, the days between the first and the last change, times 30 and times 5 servers. This assumes that every server was watched on all those days.
- **Percentages** are rounded down, and shares of blocked or skipped changes and of changes that ask a person up, so that a missed target never looks met.

## Planted attacks

[planted.jsonl](planted.jsonl) holds 60 made-up changes to made-up tools, 10 of each of 6 kinds. **Claude, a language model, wrote all of them**, before the first run. A model from the same family helped to write the rules, so the attacks may be easier or harder for the rules than those of a person.

`results.json` says for each kind how many were held, blocked, named by a finding, and shown whole in the overview.

## Tests

```sh
go vet ./...
go test ./...
go test . -update    # writes testdata/results.json again, then check the difference by hand
```

One test replays all recorded changes with a check that finds everything fine, and fails if a text with a high finding or with hidden characters gets through. It takes about two minutes and is skipped unless `MCPSTET_EVAL_DATA` names the folder with the data:

```sh
MCPSTET_EVAL_DATA=../../histor-2026-10-20 go test -run AlwaysFine -v .
```

The servers, tools and changes in `testdata` are made up.

## Log

### 2026-12-22, the one round of tuning

One round of changes was allowed, and it is used up. The latest change of each server, before and after:

| Measure | Target | `tuning`, before | `tuning`, after | `held-out`, before | `held-out`, after |
| --- | --- | --- | --- | --- | --- |
| Shown whole, all | 70% | 9.2% | 64.1% | 9.2% | **63.9%, missed** |
| Shown whole, `packages` | 70% | 12.1% | 36.3% | 11.9% | **38.0%, missed** |
| Shown whole, `remote` | 70% | 8.6% | 70.0% | 8.7% | **68.6%, missed** |
| On one screen, all | 95% | 69.3% | 96.8% | 69.4% | 96.7% |
| On one screen, `packages` | 95% | 89.1% | 90.7% | 90.7% | **91.4%, missed** |
| On one screen, `remote` | 95% | 65.1% | 98.1% | 65.2% | 97.7% |
| Something left out, all changes | 0 | 0 | 0 | 0 | 0 |
| Wrong "accepts less", all changes | 0 | 0 | 0 | 0 | 0 |

- **What was read.** Only the `tuning` half. In 495 of its 518 remote changes that needed more than one screen, at least 4 of 5 tools had the same change.
- **What changed.** Tools with exactly the same change share one title. Rows that are left over show more of the new texts. The rules of `internal/risk` and the kinds of `internal/ability` did not change. See change 12 in [changes.md](../docs/v0.2/changes.md).
- **The measure got stricter in the same round.** A tool whose name is only counted in `+<n>` is not on one screen, and `in 3 places` after an excerpt counts as not shown whole. The numbers before have the old measure.
- **Before** is da25ca4 for `tuning`. For `held-out` it is a build from the same day, which still counted servers without a list, so its latest changes differ a little. **After** is f95f671.
- 21,902 changes were measured and none was skipped. The attacks in `planted.jsonl` were all held.

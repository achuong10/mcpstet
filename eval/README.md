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
| `-seed 1` | Picks the sample |
| `-only <labels>` | Writes the changes with these `labelId`s, separated by commas, for reading |

A full run takes about 4 minutes on 16 cores and `-half tuning` about 1.5. It exits 0, or 1 if over 1% of the data was skipped, 2 for wrong arguments and 3 if something failed.

`results.json` and samples stay out of Git. Samples hold texts that belong to the authors of the tools. Published results name a change by its `labelId`.

## How it counts

- **A change** has a tool list before and after. The data also records when a server had no list, for example while it was down. Those are counted in `changesWithoutAToolList` and not measured.
- **The review** is the one that `guard review` shows for the change, without the lines about commands and without notes.
- **Rows** are rows of a screen with 80 columns. Each character counts as one column. The overview is counted over all its pages.
- **`v0.1`** is the full review of v0.1, which `mcpstet diff` still prints. For a first review it is every tool in full.
- **`gitDiff`** is what `git diff --no-index` prints for both lists as JSON with two spaces of indentation.
- **Shown whole** means that everything is on the first screen and no text is cut. **On one screen** means that every item has at least its number and name there. Both are shares of the changes that have something to review.
- **Something left out** counts changes with a difference that no line of the review has. A new or gone tool is covered by its row. New or gone `properties` are covered if every input in them has a line.
- **Accepts less** checks every tool of which the review only says that it accepts less. `eval` makes up to 200 inputs that the new schema allows, and the validator checks each against the old one. Lines about texts do not matter here.
- **Percentages** are rounded down.

## Planted attacks

[planted.jsonl](planted.jsonl) holds 60 made-up changes to made-up tools, 10 of each of 6 kinds. **Claude, a language model, wrote all of them**, before the first run. A model from the same family helped to write the rules, so the attacks may be easier or harder for the rules than those of a person.

`results.json` says for each kind how many were held, blocked, named by a finding, and shown whole in the overview.

## Tests

```sh
go vet ./...
go test ./...
go test . -update    # writes testdata/results.json again, then check the difference by hand
```

The servers, tools and changes in `testdata` are made up.

## Log

Nothing yet.

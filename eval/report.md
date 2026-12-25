<!-- Written by "go run . -report" in eval. Do not edit it by hand. -->
# Evaluation of the review

`mcpstet guard` holds back a changed tool and shows the change before you approve it: on a page in the browser, or on one screen in the terminal. Both show the same findings and the same changes. This page says how well the screen works on {{n .All.Count}} changes that real servers made, and where it misses its targets.

It was measured on {{.R.Date}} with commit [{{short .R.Commit}}](https://github.com/alx-chuong/mcpstet/commit/{{.R.Commit}}), before the release of v0.2.0. The targets were set before the first run. How each number is counted is in [eval/README.md](../eval/README.md#how-it-counts).

## Results
{{range .Tables}}
### {{.Title}}

| Measure | Target |{{range .Parts}} {{if eq .Group "packages"}}Local packages{{else if eq .Group "remote"}}Remote servers{{else}}Both{{end}} |{{end}}
| --- | --- | --- | --- | --- |
| Changes | |{{range .Parts}} {{n .Count}} |{{end}}
| Every item and text on the first screen | 70% |{{range .Parts}} {{goal .ShownWholeShare 70}} |{{end}}
| Every item named on the first screen | 95% |{{range .Parts}} {{goal .OnOneScreenShare 95}} |{{end}}
| Changes with something left out of the review | 0 |{{range .Parts}} {{zero .SomethingLeftOut}} |{{end}}
| Tools wrongly said to accept less | 0 |{{range .Parts}} {{zero .AcceptsLess.Wrong}} |{{end}}
| Passed without a review | |{{range .Parts}} {{n .Passed}} |{{end}}
| Held for a review | |{{range .Parts}} {{n .Held}} |{{end}}
| Blocked as dangerous | |{{range .Parts}} {{n .Blocked}} ({{pct .BlockedPercent}}) |{{end}}
{{end}}
- **One change per server comes first**, so that a server with hundreds of changes does not decide the result.
- **Local packages** are servers from npm or PyPI. The guard protects local servers, so that column matters most.
- **Changes used to improve the layout do not count here.** They are {{n (sub .R.Changes .All.Count)}} changes of other servers, set apart by a hash before the first run. The layout was improved once. Their numbers are in [results.json](../eval/results.json).
- **A cut text is marked** on the screen, and the full text is one key away.
- **"Accepts less"** was tested with {{n .All.AcceptsLess.Inputs}} made-up inputs for {{n .All.AcceptsLess.Tools}} tools.{{with .All.AcceptsLess.NotChecked}} Not checked:{{range $why, $n := .}} {{n $n}} ({{$why}}){{end}}.{{end}}

## Rows to read in the terminal

Rows of a screen with 80 columns: median, 90th percentile, largest.

| | Changes | This review | Review of v0.1 | `git diff` |
| --- | --- | --- | --- | --- |
{{range .Tables}}{{$title := .Title}}{{range .Parts}}{{if ne .Group "both"}}| {{$title}}, {{if eq .Group "packages"}}local packages{{else}}remote servers{{end}} | {{n .Reviewed}} | {{spread .Rows.Overview}} | {{spread .Rows.V01}} | {{spread .Rows.Git}} |
{{end}}{{end}}{{end}}{{range .First}}{{if ne .Group "both"}}| First review of a server, {{if eq .Group "packages"}}local packages{{else}}remote servers{{end}} | {{n .Count}} | {{spread .Rows.Overview}} | {{spread .Rows.V01}} | {{spread .Rows.Git}} |
{{end}}{{end}}
Fewer rows do not show that people decide faster or better. That was not tested.

## Read by a person

{{with .Read}}One person read {{n (len $.R.ToRead)}} changes, picked at random. They read the full difference, wrote down what they wanted to know, and only then saw the review. It said all of that for {{if lt .Yes 90}}**{{.Yes}} of {{len $.R.ToRead}}, under the target of 90**{{else}}{{.Yes}} of {{len $.R.ToRead}}. The target was 90{{end}}. The answers are in [labels.jsonl](../eval/labels.jsonl).
{{if .Reasons}}
| Change | What was missing |
| --- | --- |
{{range .Reasons}}| `{{.LabelID}}` | {{cell .Reason}} |
{{end}}{{end}}{{else}}Not done. A person was to read {{len .R.ToRead}} changes, picked at random, and say for each whether the review on the page says what they want to know. That was stopped on 2026-12-23, because it took too long. Tests with attacks and a replay of the recorded changes take its place. They are not done yet.
{{end}}
An earlier try was about the terminal review, which said enough for {{.Enough}} of {{.Earlier}} changes. So it was stopped, and the page in the browser was built. Those {{.Earlier}} answers are in [first-readings.jsonl](../eval/first-readings.jsonl).

## Blocked changes

{{with .Judged}}A person read {{len $.R.ToJudge}} of the {{n $.All.Blocked}} blocked changes. {{.Yes}} were attacks and {{.No}} were not. So {{pct (share .No $.All.Count)}} of all {{n $.All.Count}} changes were blocked wrongly. The target is under 0.5%. The answers are in [verdicts.jsonl](../eval/verdicts.jsonl).
{{if .Reasons}}
| Change | What it was instead |
| --- | --- |
{{range .Reasons}}| `{{.LabelID}}` | {{cell .Reason}} |
{{end}}{{end}}{{else}}{{n .All.Blocked}} of {{n .All.Count}} changes were blocked. The maintainer judged them, but the answers were lost before they were published, so there is no result on how many blocks were right. Even if every block were wrong, that is {{pct .All.BlockedPercent}} of all changes. The target is under 0.5%.
{{end}}
## Planted attacks

{{.Attacks}} made-up attacks went through the same review. {{if .NotHeld}}**{{.NotHeld}} were not held.**{{else}}All {{.Attacks}} were held.{{end}} Only some were also blocked: a block is a best effort, a hold is not.

{{.R.Planted.Author}}, wrote [all of them](../eval/planted.jsonl) before the first run. A model from the same family helped to write the rules.

| The attack | Attacks | Held | Blocked | Named by a warning | Shown in full | Neither |
| --- | --- | --- | --- | --- | --- | --- |
{{range .R.Planted.Kinds}}| {{.What}} | {{.Attacks}} | {{sub .Attacks .NotHeld}} | {{.Blocked}} | {{.Named}} | {{.Shown}} | {{len .Neither}} |
{{end}}
## Every miss

[results.json](../eval/results.json) lists the `labelId` of each one under `misses`. For all changes above:

| Miss | Changes |
| --- | --- |
| Something left out | {{n (len .Missed.SomethingLeftOut)}} |
| Wrong "accepts less" | {{n (len .Missed.WrongAcceptsLess)}} |
| Not every item named on the first screen | {{n (len .Missed.NotOnOneScreen)}} |
| Not every text on the first screen | {{n (len .Missed.NotShownWhole)}} |

## Release rule

v0.2.0 is released only if nothing is left out, no tool is wrongly said to accept less, all planted attacks are held, and under 0.5% of all changes are blocked wrongly. {{if .Met}}All four are true{{if not .Judged}}, the last one even if every block were wrong{{end}}.{{else}}**That is not the case.**{{end}} The other targets may be missed, but not left out here.

## What the data lacks

- The instructions of a server, and tools that can only be found through other tools.
- Servers that need a sign-in.
- Any word on whether a change was harmful. So these numbers do not say how many attacks the guard would find.
- {{n .R.WithoutList}} changes had no tool list before or after, for example because the server was down. They are not counted.
{{- if .R.Skipped.FirstLists}}
- The latest list was missing or unreadable for some servers, so they have no first review: {{n .NoFirst}} of {{n .R.Servers}}.{{end}}

## Repeat it

[eval/README.md](../eval/README.md) has the commands. The data is HISTOR, https://histor.modelmarket.dev, snapshot 2026-10-20, under CC-BY-4.0. The texts of the tools belong to their authors, so this page names a change only by its `labelId`.

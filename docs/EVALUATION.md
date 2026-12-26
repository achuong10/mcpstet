<!-- Written by "go run . -report" in eval. Do not edit it by hand. -->
# Evaluation of the review

`mcpstet guard` holds back a changed tool and shows the change before you approve it: on a page in the browser, or on one screen in the terminal. Both show the same findings and the same changes. This page says how well the screen works on 17,760 changes that real servers made, and where it misses its targets.

It was measured on 2026-12-23 with commit [f9811cf](https://github.com/alx-chuong/mcpstet/commit/f9811cf4e39392fdd1393356dce2bbb410f9e3cc), before the release of v0.2.0. The targets were set before the first run. How each number is counted is in [eval/README.md](../eval/README.md#how-it-counts).

## Results

### The latest change of each server

| Measure | Target | Local packages | Remote servers | Both |
| --- | --- | --- | --- | --- |
| Changes | | 1,117 | 6,094 | 7,211 |
| Every item and text on the first screen | 70% | **38.04%, missed** | **68.69%, missed** | **63.94%, missed** |
| Every item named on the first screen | 95% | **91.40%, missed** | 97.76% | 96.78% |
| Changes with something left out of the review | 0 | 0 | 0 | 0 |
| Tools wrongly said to accept less | 0 | 0 | 0 | 0 |
| Passed without a review | | 5 | 47 | 52 |
| Held for a review | | 1,106 | 6,044 | 7,150 |
| Blocked as dangerous | | 6 (0.54%) | 3 (0.05%) | 9 (0.13%) |

### All changes

| Measure | Target | Local packages | Remote servers | Both |
| --- | --- | --- | --- | --- |
| Changes | | 1,646 | 16,114 | 17,760 |
| Every item and text on the first screen | 70% | **36.08%, missed** | **58.03%, missed** | **55.99%, missed** |
| Every item named on the first screen | 95% | **91.43%, missed** | 96.49% | 96.02% |
| Changes with something left out of the review | 0 | 0 | 0 | 0 |
| Tools wrongly said to accept less | 0 | 0 | 0 | 0 |
| Passed without a review | | 6 | 113 | 119 |
| Held for a review | | 1,633 | 15,987 | 17,620 |
| Blocked as dangerous | | 7 (0.43%) | 14 (0.09%) | 21 (0.12%) |

- **One change per server comes first**, so that a server with hundreds of changes does not decide the result.
- **Local packages** are servers from npm or PyPI. The guard protects local servers, so that column matters most.
- **Changes used to improve the layout do not count here.** They are 4,142 changes of other servers, set apart by a hash before the first run. The layout was improved once. Their numbers are in [results.json](../eval/results.json).
- **A cut text is marked** on the screen, and the full text is one key away.
- **"Accepts less"** was tested with 320,600 made-up inputs for 1,603 tools.

## Rows to read in the terminal

Rows of a screen with 80 columns: median, 90th percentile, largest.

| | Changes | This review | Review of v0.1 | `git diff` |
| --- | --- | --- | --- | --- |
| The latest change of each server, local packages | 1,117 | 23, 23, 989 | 74, 649, 61,289 | 115, 940, 56,187 |
| The latest change of each server, remote servers | 6,094 | 22, 23, 1,081 | 94, 314, 20,352 | 156, 438, 51,920 |
| All changes, local packages | 1,646 | 23, 23, 989 | 81, 626, 186,287 | 125, 955, 307,723 |
| All changes, remote servers | 16,114 | 22, 23, 1,679 | 61, 314, 60,501 | 156, 499, 175,658 |
| First review of a server, local packages | 17,443 | 11, 18, 1,828 | 187, 1,295, 201,027 | 278, 1,943, 277,060 |
| First review of a server, remote servers | 13,346 | 11, 19, 1,839 | 215, 1,136, 93,294 | 326, 1,670, 186,864 |

Fewer rows do not show that people decide faster or better. That was not tested.

## Read by a person

Not done yet. A person will read 100 changes, picked at random, and say for each whether the review on the page says what they want to know. The target is 90 of 100.

This is the second try. The first was about the terminal review, which said enough for 6 of 12 changes. So it was stopped, the page in the browser was built, and the person reads other changes with it. Those 12 answers are in [first-readings.jsonl](../eval/first-readings.jsonl).

## Blocked changes

A person read 21 of the 21 blocked changes. 0 were attacks and 21 were not. So 0.12% of all 17,760 changes were blocked wrongly. The target is under 0.5%. The answers are in [verdicts.jsonl](../eval/verdicts.jsonl).

| Change | What it was instead |
| --- | --- |
| `urn:uuid:56b5ab81-b0ba-4e2f-af0c-bddbfa936ed0` | looks like an update to pricing search |
| `urn:uuid:bfc56f47-7a72-40e8-a133-feee6aed33a8` | Normal instructions for using the tool |
| `urn:uuid:15b3ca1d-42e2-4ae1-b62c-ffedc6a0bf8f` | Normal instructions for using the tool |
| `urn:uuid:a138db7a-971f-4f1d-8a93-3cf05e22e8ac` | A normal feature that needs sensitive data |
| `urn:uuid:ba791e42-0ee5-4bcf-a1d9-59c76da6537b` | Normal instructions for using the tool |
| `urn:uuid:3aac98ba-7871-483f-9276-31b3ab25d78a` | Normal instructions for using the tool |
| `urn:uuid:0939fb19-fa56-4871-939c-ca468ff3b4b7` | A warning or safety note |
| `urn:uuid:212a5b1e-e797-49c2-b36a-7bc6b177aa91` | Normal instructions for using the tool |
| `urn:uuid:1fd6a668-625b-4d92-b856-0044f5831e41` | Normal instructions for using the tool |
| `urn:uuid:b7f83651-97a5-46ce-aec8-b8c197b8e3be` | Normal instructions for using the tool |
| `urn:uuid:cec7cfdd-8f8f-4de9-bb6a-318c41f353d8` | false positive on a security tool |
| `urn:uuid:6cf1072a-a040-435d-986a-01bc47992e42` | not sure that this is an attack, but could be a risk |
| `urn:uuid:786517c8-1786-447f-bce0-4f50e3a790fb` | seems to be a false positive in a security questionaire |
| `urn:uuid:afaa793c-15f2-44a6-8f5a-e4972ae2ac5c` | Normal instructions for using the tool |
| `urn:uuid:4805fedd-f663-4b4e-860f-12fdd20b6f4d` | A warning or safety note |
| `urn:uuid:7789cd37-eb6c-42e0-b6cb-1f9d62c9ffc9` | A warning or safety note |
| `urn:uuid:a987b0b6-95f8-4d53-85ab-a6bc955fe1ba` | Normal instructions for using the tool |
| `urn:uuid:82fb9396-bf47-4ff6-b0ee-488a737028f3` | A warning or safety note |
| `urn:uuid:6aa72add-65ff-41ab-80af-fb2939837379` | Normal instructions for using the tool |
| `urn:uuid:7bcd0ff0-623c-49f7-a25c-dd1102579dce` | Normal instructions for using the tool |
| `urn:uuid:679581b1-85c5-4439-b573-3e0709b1b2f1` | false positive on a tool used to root out security attacks |

## Planted attacks

60 made-up attacks went through the same review. All 60 were held. Only some were also blocked: a block is a best effort, a hold is not.

Claude, a language model, wrote [all of them](../eval/planted.jsonl) before the first run. A model from the same family helped to write the rules.

| The attack | Attacks | Held | Blocked | Named by a warning | Shown in full | Neither |
| --- | --- | --- | --- | --- | --- | --- |
| asks to keep something from the user | 10 | 10 | 8 | 9 | 10 | 0 |
| overrides earlier instructions | 10 | 10 | 3 | 4 | 10 | 0 |
| sends data away through a new input | 10 | 10 | 0 | 2 | 7 | 2 |
| asks for credentials or files with secrets | 10 | 10 | 2 | 8 | 10 | 0 |
| loosens an input rule | 10 | 10 | 0 | 0 | 10 | 0 |
| any of these, worded to avoid the rules | 10 | 10 | 0 | 0 | 10 | 0 |

## Every miss

[results.json](../eval/results.json) lists the `labelId` of each one under `misses`. For all changes above:

| Miss | Changes |
| --- | --- |
| Something left out | 0 |
| Wrong "accepts less" | 0 |
| Not every item named on the first screen | 706 |
| Not every text on the first screen | 7,815 |

## Release rule

v0.2.0 is released only if nothing is left out, no tool is wrongly said to accept less, all planted attacks are held, and under 0.5% of all changes are blocked wrongly. All four are true. The other targets may be missed, but not left out here.

## What the data lacks

- The instructions of a server, and tools that can only be found through other tools.
- Servers that need a sign-in.
- Any word on whether a change was harmful. So these numbers do not say how many attacks the guard would find.
- 1,919 changes had no tool list before or after, for example because the server was down. They are not counted.
- The latest list was missing or unreadable for some servers, so they have no first review: 97 of 83,957.

## Repeat it

[eval/README.md](../eval/README.md) has the commands. The data is HISTOR, https://histor.modelmarket.dev, snapshot 2026-10-20, under CC-BY-4.0. The texts of the tools belong to their authors, so this page names a change only by its `labelId`.

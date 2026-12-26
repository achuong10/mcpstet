# Launch

Status: built, apart from the project page and the release. [release.md](release.md) has the checklists
Owns: decisions 22 to 26 and 44; code: `cmd/mcpstet/readme_test.go`, `.goreleaser.yaml`, `README.md`, `cmd/mcpstet/main.go`, `internal/guard/program.go`
Uses: [apps](apps.md), [demo](demo.md), [evaluation](evaluation.md)

This is what stands between a working guard and a stranger who uses it: installing, the first minute, the texts, and what has to be true before it is called released.

## Installing (built)

| Way | Command |
| --- | --- |
| Homebrew, macOS and Linux | `brew install alx-chuong/tap/mcpstet` |
| winget, Windows | `winget install alx-chuong.mcpstet` |
| Go | `git clone https://github.com/alx-chuong/mcpstet.git`, then `go install ./cmd/mcpstet` in that folder, as today |
| Archive | From the release page, with checksums and attestation, as today |

- Each way is in the README only after it was used on a clean computer. Until then the README lists the others.
- The Homebrew install must start on macOS without a security warning, although the program is not signed by Apple. If it cannot, macOS keeps the archive and its instructions.
- The release workflow writes the Homebrew and winget files with `packaging`, a small program in this repository, and keeps them as the artifact `packages`. Publishing them needs the maintainer's accounts and their approval each time. [CONTRIBUTING.md](../../CONTRIBUTING.md#releasing) has the steps.
- Homebrew gets a formula, not a cask. macOS checks a downloaded program that carries the quarantine mark. Homebrew sets that mark for casks only, so nothing has to switch the check off. Whether it starts on macOS without a warning is checked by hand in 5c.
- Both say after the install that `mcpstet guard off --all` comes before uninstalling.
- There is no script to pipe into a shell.

**Updates must not break protected servers.** Package managers put each version in its own folder and delete the old one, but the settings of the apps hold the path of the program. So `guard on` writes the path that stays the same:

1. Find `mcpstet` on the `PATH`. If it is the same file as the running program, after following links, use the path from the `PATH`, made absolute.
2. Otherwise use the path of the running program, as today.
3. If that path, or the running program, is in the system's folder for temporary files, stop before any server starts: `Install mcpstet first. This copy is in a temporary folder and would disappear.` Exit 3.

A protected server whose program is gone gets the new path when `guard on` reviews it again, as built.

## The first minute (built)

`mcpstet` without a command prints this to stderr. It still exits 2, so that a CI step with a missing command does not pass:

```text
MCPstet holds back changes to your AI's tools until you approve them.

  mcpstet demo       See it work. Changes nothing
  mcpstet guard on   Protect the servers on this computer
  mcpstet --help     Everything else, including checks for CI
```

`mcpstet --help` lists `demo` and `guard` first, then the commands for CI.

## README (built)

In this order:

1. One sentence: "MCP servers can change what they tell your AI after you approved them. MCPstet keeps the new text away from your AI, shows you what is new in your browser, and asks."
2. A picture of [the page](page.md#what-the-page-shows) with a frozen change, and a link to the browser demo.
3. Install, `mcpstet demo`, `mcpstet guard on`. Three commands for each system.
4. What it does with a change: passes, waits, freezes. One table.
5. How well it works: the table of [the headline](evaluation.md#the-headline-designed), then at most four numbers from [Publishing](evaluation.md#publishing-designed), one of them a miss.
6. What it does not do: remote servers, what a tool's code does, tools it cannot list.
7. Which apps, and which of them were checked by hand.
8. Comparison with other tools, with the date it was checked. It says when another tool fits better.
9. Checks for CI, moved from the top.

Parts 1 to 3 fit in the first 60 lines. The picture is made from real output, and a test fails if the output changes.

## Project page (designed)

The page `/projects/mcpstet/` on the maintainer's site is for someone who gives it one minute, and for someone who then wants to check how it was made.

| Time | What they get |
| --- | --- |
| 10 seconds | The sentence from the README and the [finished example](demo.md#in-the-browser-designed) of a blocked change |
| 1 minute | The live demo, with "Try to get past it" |
| 5 minutes | Three decisions with the reason, the option that lost and a link to the code, then the results with the misses, then the limits |

The three decisions:

- **A change waits, and work goes on.** Decisions 35 to 37, with the 21 false alarms and the planted attacks that the rules did not catch as evidence.
- **What an AI may decide.** Decisions 39 to 41, with the attacks that got through as evidence.
- **Say what a tool can newly do, and leave nothing out.** Decisions 5 and 6, with the check over all changes in the data set.

Rules for the page:

- Every number and every output comes from a named version. Made-up data is labelled.
- No users, ratings or adoption are claimed that cannot be shown.
- It gives the state of the project: `Released`, with the version, or `In development`.
- It works without scripts, apart from the live part.
- It uses the page parts of the site's existing draft and replaces that draft's text about v0.1.0.
- It is published only after the maintainer approves that exact version.

## Release gates (designed)

v0.2.0 is released when all of these are true. The release notes list the results.

| Gate | Done when |
| --- | --- |
| Tests | CI passes on Windows and Linux, and `mac.yml` on macOS |
| Evaluation | `docs/EVALUATION.md` exists for this version. "Nothing left out" and "Wrong accepts less" are 0, all 60 planted attacks are held, and wrongly frozen changes are under 0.5%. The targets for the [summary](evaluation.md#measuring-the-summary-and-the-reviewer-designed) are met. Letting changes through is offered only if its targets are met too |
| Real use | The maintainer used the guard on at least 5 working days, with at least 2 servers, one of them in Claude Desktop or Cursor. The log says how many notifications, reviews and wrongly frozen tools there were, how long the list took, and what was fixed. Every wrongly frozen tool is fixed or listed as a known limit |
| By hand | Set up, change, use the changed tool, freeze, review, approve and `guard off`, with the page and with `--terminal`, on Windows and on macOS |
| First use by someone else | One person who did not build it installs it from the README and protects a server without help. What stopped them is fixed |
| Installing | At least one package manager works on Windows and one on macOS, or the README says what is missing |

Until then the README says that the guard is not released, as today. The log of real use holds counts and dates, no tool names or texts of private servers.

**Before the gates** ([decision 44](decisions.md), [step 9a](slices.md#9a-real-use-and-a-preview-build)). The maintainer uses the guard from now on, before the list exists. Those days do not count for the gate, and what they find is fixed first. Once the list is built, a preview build `v0.2.0-alpha.1` goes out as a prerelease, with the usual release steps and a yes to the tag. The README names it as a preview and still says that the guard is not released.

If "Shown whole", "On one screen" or the judged summaries miss their target, the release waits for one round of changes on the `tuning` half. After that it can go out with the missed number published.

## Failure handling (designed)

| Failure | What the user sees | State left |
| --- | --- | --- |
| The program was removed while servers are protected | The app shows the server as failed, as built. The README says to run `mcpstet guard off --all` before uninstalling | Entries stay until `guard on` or `guard off` |
| An update is installed while an app is open | Nothing. Open sessions keep the old version, and the next start uses the new one | |
| The new version cannot read the approvals | It cannot happen in v0.2: the file format stays at version 1 | |

## Tests (first three rows and the last one built)

| Case | Expected |
| --- | --- |
| Program reached through a link on the `PATH`, then the version folder is replaced | The entry still starts the server |
| Another `mcpstet` first on the `PATH` | The path of the running program is written |
| Program in a temporary folder | Refused before any server starts |
| `mcpstet` alone, in a terminal and in CI | The text above on stderr, exit 2 |
| The README's picture and examples | Same as the program's output |

## Open questions

- The Homebrew and winget entries need a public tap repository and a pull request to Microsoft's repository. Both are made under the maintainer's account, so the maintainer decides if and when.

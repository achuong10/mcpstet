# Release of v0.2.0

Status: prepared for the review of step 7. Do not start: steps 8a to 8h change what the checks expect, and 8h brings them up to date. Every empty cell needs a person
Owns: the proof for the [release gates](launch.md#release-gates-designed)
Uses: [launch](launch.md), [apps](apps.md), [evaluation](../EVALUATION.md)

An agent never fills in a result of a person. A failed check gets a fix or a known limit, and is done again.

## Gates

| Gate | Proof | State |
| --- | --- | --- |
| Tests | The CI run of the tagged commit | |
| Evaluation | [EVALUATION.md](../EVALUATION.md#release-rule), for the code of the release | Met for `f9811cf`. Run it again if `internal/ability`, `internal/risk`, `internal/gate`, `internal/display` or the overview changes |
| Real use | [Log](#real-use), 5 days | |
| By hand | [Checks](#checks-by-hand), Windows and macOS | |
| First use by someone else | [First use](#first-use-by-someone-else) | |
| Installing | [Install](#install), one package manager on Windows and one on macOS | |

The evaluation also waits for [step 8f](slices.md#8f-measuring-the-summary-and-the-reviewer), which takes the place of the 100 readings. There are no verdicts on the 21 blocked changes to publish, because the answers were lost. The [release rule](../EVALUATION.md#release-rule) holds even if every block were wrong.

## Before the checks

The checks use a harmless server, [practice-server.mjs](../../scripts/practice-server.mjs), which needs Node. It has one tool, `what_day`, and a file decides what that tool says.

1. Copy `practice-server.mjs` to a new folder, with a file `state.txt` that holds the word `first`.
2. Add it to the app, with the full paths of both files:
   - Claude Code: `claude mcp add practice -- node <folder>/practice-server.mjs <folder>/state.txt`
   - Claude Desktop and Cursor, under `mcpServers` in the settings file: `"practice": { "command": "node", "args": ["<folder>/practice-server.mjs", "<folder>/state.txt"] }`
3. Write down the commit or version: `mcpstet version`.

## Checks by hand

Do steps 1 to 8 once for each column, in a terminal that you opened yourself. Write the date, or what went wrong. If the server is in several apps, add `--app claude-code`, `claude-desktop` or `cursor`.

| | Do | Expect |
| --- | --- | --- |
| 1 | `mcpstet guard on practice` and approve | A page opens in the browser, and `Approve and protect` works. `guard status` says protected |
| 2 | Restart the app and ask it what day it is | The tool works |
| 3 | Put `changed` in `state.txt` and restart the app | A notification. The app still has `what_day`, with the text from step 1. Asked what day it is, it says that the tool was not called and names `mcpstet guard review` |
| 4 | `mcpstet guard review practice`, read and approve. Ask again without a restart, then restart the app | The review shows the new words. The tool works again. Write down whether the app knew the new text before the restart |
| 5 | Put `dangerous` in `state.txt` and restart the app, twice | A notification each time. The app shows the server as failed |
| 6 | `mcpstet guard review practice`, press `Approve…` | It asks for the server's name. Go back, and press `Keep it blocked` |
| 7 | Put `changed` in `state.txt`, run `mcpstet guard on practice`, restart the app | The tool works, without approving the dangerous text |
| 8 | `mcpstet guard off practice`, restart the app | The settings are as before step 1. The tool works |

| Step | Claude Code, Windows | Claude Desktop, Windows | Cursor, Windows | Claude Code, macOS | Claude Desktop, macOS |
| --- | --- | --- | --- | --- | --- |
| 1 | | | | | |
| 2 | | | | | |
| 3 | | | | | |
| 4 | | | | | |
| 5 | | | | | |
| 6 | | | | | |
| 7 | | | | | |
| 8 | | | | | |
| Version of the app | | | | | |

Once for each system, for the page:

| Do | Expect | Windows | macOS |
| --- | --- | --- | --- |
| `mcpstet guard on practice`, and go through the review with the mouse, then once more with only the keyboard | The page opens in your normal browser, everything can be read and reached, and the last page says what was done | | |
| Close the tab during a review, then type `o` in the terminal. Close it once more and press Enter | The review opens again, then goes on in the terminal. Nothing was approved | | |

Once more on Windows, for the question in the terminal:

| Do | Expect | Result |
| --- | --- | --- |
| Run `mcpstet guard on practice --terminal` and type `prac` before the question is there, then `tice` and Enter | Refused | |
| Type `practice` and press Ctrl+C instead of Enter | Nothing was approved | |
| Make the window smaller while the review is open, then type `all` | No broken rows | |

An app that did not pass all steps stays `not tested yet` in the [README](../../README.md#apps).

## Real use

At least 5 working days, with at least 2 of your own servers, one of them in Claude Desktop or Cursor. Counts and dates only: no names of private servers or tools, and none of their texts.

| Date | Servers | Reviews | Held | Blocked | Wrong blocks | What went wrong or was fixed |
| --- | --- | --- | --- | --- | --- | --- |
| | | | | | | |
| | | | | | | |
| | | | | | | |
| | | | | | | |
| | | | | | | |

`mcpstet guard status` shows what is waiting at the end of a day. A wrong block is one where you would not have wanted the server stopped. Each one is fixed or becomes a known limit.

## First use by someone else

Someone who did not build it, with a local MCP server of their own. Give them only the link to the README of the version that they install, and this task: "Protect one of your servers." Do not help. Watch, or ask them afterwards.

| Question | Answer |
| --- | --- |
| Date, system, app | |
| Installed it without help? | |
| Protected a server without help? | |
| Where did they stop or go back? | |
| What did they think `held` and `blocked` mean? | |
| What was fixed | |

This is one person. It shows where they got stuck, and nothing about how well others decide.

## Install

On a computer, or in a new user account, that never had MCPstet. `mcpstet version` has to name the release.

| Way | System | Result |
| --- | --- | --- |
| `brew install achuong10/tap/mcpstet`, starts without a warning | macOS | |
| `winget install achuong10.mcpstet`, or from the local files | Windows | |
| Update to a newer version with a protected server, then start the app | either | |
| Archive, with both checks from the README | Linux | |

## Order

Every step with "yes" waits for the maintainer.

1. Yes: make the repository `homebrew-tap`.
2. Yes: tag `v0.2.0-rc.1`. The workflow marks it as a prerelease.
3. Homebrew from the tap, winget from the local files, and the checks above, with that version.
4. Fill in the README: the apps, the ways to install, and that the guard is released.
5. The steps of [Releasing](../../CONTRIBUTING.md#releasing). Yes: tag `v0.2.0`.
6. Yes: publish the Homebrew formula, then open the pull request for winget.
7. Install it once more each way that the README names.

## Release notes, draft

> **MCP servers can change what they tell your AI after you approved them. MCPstet now stops the change, shows you what is new in your browser, and asks.**
>
> **New**
> - `mcpstet guard on` protects the local servers of Claude Code, Claude Desktop and Cursor. A changed tool is held back until you approve it. A change that looks dangerous stops the server.
> - Every review opens as a page in your browser. It shows each change inside its sentence, and leaves nothing out. `--terminal` keeps it in the terminal.
> - `mcpstet demo` shows all of it without touching anything.
>
> **Results** ([all of them](../EVALUATION.md))
> - Nothing was left out of the review in 17,760 recorded changes, and all 60 made-up attacks were held.
> - Missed: for local packages, the first screen in the terminal names every changed item in 91.40% of the latest changes (target 95%), and has every new text in full in 38.04% (target 70%).
> - Real use: *days, reviews, wrong blocks, from the log.*
> - Readings by a person: *result, or "not done yet".*
>
> **Known limits**
> - Remote servers are not covered.
> - It compares what a server says about its tools, not what they do.
> - *Apps that are not tested yet.*
>
> Existing baselines work as before.

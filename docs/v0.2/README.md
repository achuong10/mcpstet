# MCPstet v0.2 | Design

Status: designed. [Modules](#modules) says what is built
Code: `cmd/mcpstet`, `internal/ability`, `internal/agent`, `internal/clients`, `internal/demo`, `internal/display`, `internal/gate`, `internal/guard`, `internal/page`, `internal/words`, `eval`

An MCP server can change what it tells your AI after you approved it. Version 0.2 stops the change, says on one screen what the tool can newly do, and asks you. It makes the [guard](../DESIGN-GUARD.md) ready for people who have never seen it: a review you can finish, setup that finds your apps, a demo that needs no setup, and published measurements.

The guard decided what is held and what is blocked. Since 2026-12-23, [quiet](quiet.md) changes that: a changed tool keeps working as approved, and only a dangerous change interrupts.

## Problems this design solves

| Problem today | Answer | Module |
| --- | --- | --- |
| The first review of Chrome DevTools MCP is 854 lines for 33 tools. Nobody reads that, so people approve blindly | One screen, riskiest first, with every tool one number away | [review](review.md) |
| `guard on` finds Claude Code only, and fails if Claude Code was never started | It finds three apps and skips the ones that are missing | [apps](apps.md) |
| Several other tools hold changed definitions too. Nothing shows that this review is better | Results on 23,821 recorded real changes, with the misses | [evaluation](evaluation.md) |
| Reviews are too long to finish, and every one of 21 blocks was a false alarm | A short summary with the details behind clicks, one list for everything that waits, and one notification for what looks dangerous | [quiet](quiet.md) |
| Fixed rules cannot say what a new wording means | An AI reviewer that can do nothing but answer in codes, and tools for the user's own agent | [reviewer](reviewer.md) |
| Nothing tells a person about a new tool, and a review does not help to say whether a change was expected | The tools for the user's agent come first, and the summary gives the version that the server says | [reviewer](reviewer.md), [quiet](quiet.md) |
| Approving means leaving the app | The app asks whether to open the review, and the page opens after a yes | [asking](asking.md) |
| 27 of the 60 made-up attacks got `Nothing unusual found` and `Approve it when you like`, and the summary did not show their words | The summary shows new words when they are few, and says what the rules could not check | [calm](calm.md) |
| A server's code can change while its tools say the same, and the guard only warns | New releases wait 14 days, except for security fixes | [checked](checked.md) |
| Every new tool waits until a person has read it, and few people will read every update | An AI check decides about new and changed tools, and a person only about what it stops | [checked](checked.md) |
| The value is clear only to people who know MCP well | A demo that shows a server changing, in a browser or with one command | [demo](demo.md) |
| The guard is unreleased and needs Go to build. The README starts with CI and export files | Package managers, a new README and a project page | [launch](launch.md) |

## Not in v0.2

- **Remote servers.** They need sign-in, token storage and network code. They get their own design.
- **A Code Mode layer, App screens, Codex and prompts or resources.** [DESIGN-GUARD.md](../DESIGN-GUARD.md#layers-on-top) says when they follow.
- **Rules shared by an organization.** One person first ([decision 43](decisions.md)). The settings are files that an organization could manage later.
- **An app for approving, or a page that keeps running.** Decision 27 adds a page that is open only during a review.

## Assumptions

- People run at most a few dozen local servers, and most changes touch a few tools. [Evaluation](evaluation.md) measures the second part.
- Claude Desktop does not fill in `${NAME}` in its settings. Its documentation shows an unexpanded one as a fault, but does not say so outright.
- Cursor's documentation now redirects to Grok Build (checked 2026-12-22), which still reads `~/.cursor/mcp.json` and `.cursor/mcp.json`. The two are one app here, called `Cursor`.
- The checking code runs in a browser. `catalog`, `diff`, `risk`, `gate`, `display` and `baseline` all compile for `js/wasm` with Go 1.27.5. A test program with `gate` and `display` was 5.6 MB, or 1.5 MB with gzip (measured 2026-12-22). It was not run in a browser.

## How to cite

"review: Commands at the prompt" names a section of a module. "Decision 5" is a decision of this design, and "guard decision 5" is one in [DESIGN-GUARD.md](../DESIGN-GUARD.md#decisions).

## Modules

| Module | What it holds | Status |
| --- | --- | --- |
| [review.md](review.md) | What a change makes possible, the one-screen review, and approving | built |
| [page.md](page.md) | The review as a page in the browser | built |
| [quiet.md](quiet.md) | What waits, what is frozen, the summary and the list | built |
| [reviewer.md](reviewer.md) | The AI reviewer, what it may let through, and tools for agents | designed. Built: the AI check's opinion and the tools for agents. That the check lets through is built but not offered |
| [asking.md](asking.md) | A question in the app that opens the review | designed |
| [calm.md](calm.md) | What the summary shows when no rule matched | built |
| [checked.md](checked.md) | New releases that wait, and an AI check in place of routine reading | designed; the wait and the check's opinion are built |
| [apps.md](apps.md) | Finding and protecting servers in Claude Code, Claude Desktop and Cursor | built, not tried by hand yet |
| [evaluation.md](evaluation.md) | Measuring the review on real changes, and publishing the result | built and [published](../EVALUATION.md). The headline, and measuring the summary and the reviewer, are designed |
| [demo.md](demo.md) | `mcpstet demo` and the browser demo | built, except the page of the browser demo |
| [launch.md](launch.md) | Installing, first run, README, project page and release gates | built, apart from the project page and the release |
| [release.md](release.md) | Checklists, log and notes for the release | prepared |
| [decisions.md](decisions.md) | Numbered decisions and their reasons | |
| [changes.md](changes.md) | Approved changes to this design | |
| [slices.md](slices.md) | The build steps, in order, and what is done | |

## Edits to other files at approval

Made on 2026-12-22. They only point here, because nothing is built yet. Each text there changes when its part is built.

- `docs/DESIGN-GUARD.md`: Reviewing, step 2, points to [review](review.md). Finding and changing client settings, Interfaces and the `Not checked` line point to [apps](apps.md). Guard decision 11 is marked as extended by decision 2 here.
- `docs/DESIGN.md`: Writing and confirmation, its paging, and the summary in Display rules point to [review](review.md) for `snapshot` and `approve`. A name without Enter at the end of input no longer approves. The command contract gains `demo`.
- `CONTRIBUTING.md`: names this folder as a design source and `eval` as a separate Go module.

Made on 2026-12-23 for [quiet](quiet.md) and [reviewer](reviewer.md), also only as pointers. Step 8a has changed the texts of the guard itself, and the ones after it change the rest.

- `docs/DESIGN-GUARD.md`: What happens to each change, Layers on top, and guard decisions 3, 4, 6, 10 and 29.

Made on 2026-12-23 for [change 27](changes.md):

- `docs/DESIGN-GUARD.md`: Layers on top no longer lists locking package versions as later work.

Made on 2026-12-24 for [asking](asking.md), only as pointers. Step 9d changes [the texts themselves](asking.md#decisions).

- `docs/DESIGN-GUARD.md`: guard decision 7.

Made on 2026-12-24 for [checked](checked.md), only as pointers. Steps 9e, 9g, 8e and 8h change the texts themselves, also the README's promise.

- `docs/DESIGN-GUARD.md`: What happens to each change, and guard decision 4.
- `reviewer.md`, `quiet.md` and `evaluation.md`: what the check may decide, and its targets.

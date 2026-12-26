# Updates without reading

Status: designed on 2026-12-24. The user approved the plan, this design and its [mockup](checked-mockup.html) on 2026-12-24. An independent reviewer read it twice before, and what it found is worked in. Another review of the first step found that npm treats a date differently than this design assumed, which is worked in too. New releases wait is built, in [step 9e](slices.md#9e-new-releases-wait), and so are the security fixes and what waits, in [step 9g](slices.md#9g-security-fixes-and-what-waits). Of the AI check, the opinion is built, in [step 8d](slices.md#8d-the-ai-check-gives-an-opinion). That the check decides is built too, in [step 8e](slices.md#8e-the-ai-check-decides), but not offered: no command of a normal build lets it, and `guard on` does not ask about it. The mark for tools that delete is not built, because it was not tried.
Owns: [decisions](decisions.md) 57 to 62; code: `internal/release`, `internal/reviewer`, `internal/gate`, `internal/guard`, `internal/page`
Uses: [the AI reviewer](reviewer.md), [quiet](quiet.md), [the guard](../DESIGN-GUARD.md)

Today a new tool stays away from your AI until you have read and approved it. Few people will do that for every update. With this design you normally do nothing:

1. **A new release waits 14 days** before it runs, for servers that start with `npx` or `uvx`. In that time others can find out that it is bad.
2. **Fixed rules freeze** what they recognize as dangerous, as today.
3. **An AI check reads every new text** before your AI gets it. What passes works at once, with the server's full description. What does not pass stays off.

A person decides only about what the second or third step stopped.

## What happens to each change

| Change | Your AI gets | You get |
| --- | --- | --- |
| A new tool, checked: only about its own use | The new tool | A row under `Your AI already uses these` |
| A changed tool, checked the same way | The new version | The same |
| The check says it asks for more, or is not sure | The version it had before, or no tool if it is new | A row under `Worth a look` |
| No check: turned off, failed, late, or over its limit | The same as the row above | A row in the list, as today |
| The new text has hidden characters | The same | The same. In recorded updates that add tools: 0 of 178 local ones, 4 of 793 remote ones |
| A high finding, or a tool that promises less than the approved version or the one in use | The same, and calls are refused | **Frozen,** with one notification, as today |
| Server instructions are new or changed | The same rule, from the next session on, because apps read them only at the start | The same |
| A definition inside a result, or the first list of a server | As today | As today |

- **Nothing unchecked gets through.** If the check does not answer with exactly `own_use`, the text waits for a person.
- **Only a person writes an approval** (guard decision 7). What the check let through is kept apart from the approvals. Turning the check off ends it: the next list has only what a person approved.
- **A tool never disappears because of an update.** While a new version of it is read, or if that version is stopped, your AI keeps the version it had, also if only the check had let that one through.
- **A tool that finds or runs other tools** counts like an approved one after it passed. So what it returns is recorded and compared as today, and it cannot run a frozen tool.
- **When it takes effect.** The check runs in the background, so a new tool appears some time after the server first sends it. The open session then tells the app that the tools changed, as it does after an approval. An app that ignores this has the tool in its next session.

## New releases wait (built)

Most local servers start with `npx` or `uvx` and no exact version, so each start can bring new code. MCPstet adds a date to that command, and the program then takes only releases from before it:

```text
npx --before=2026-12-10T09:00:00Z -y example-tickets-mcp
uvx --exclude-newer=2026-12-10T09:00:00Z example-tickets-mcp
```

**The date is the later of two:** 14 days ago, at the last midnight in UTC, and the **start date** of this server. The start date is the moment just before `guard on` read its tools. So the version in use keeps running, and nothing falls back to an older one. After `guard off`, `guard on` sets a new one. The other date moves only at midnight, so that the program can use again what it worked out at the last start. A release can therefore wait up to a day longer.

The start date moves only when

- you choose `Update now`: to the release time of the version that the button named. `mcpstet guard update <server>` does the same. Where MCPstet does not know the newest version, as for `uvx`, it is the moment of the command;
- the program, the package or the version in the command changed: to the first start with it. MCPstet stores and compares only these three, because the rest of a command can differ for each project and can hold secrets;
- a security fix is out: to the release time of that fix, see [below](#security-fixes-do-not-wait-built).

`guard on` for a server that is protected already keeps the date and reads the tools with it. If the date is in the future, because a clock was wrong, it stays too, since a clock that is wrong now would otherwise take the version in use away. Then nothing waits, `guard status` says so, and `guard on <server>` sets a new one.

**Which servers get a date:**

| Start | Date | Why |
| --- | --- | --- |
| `npx`, `npm exec`, `npm x`, `uvx`, `uv tool run`, with a package name | Yes | Tested with npm 10 and 11 and uvx 0.14 |
| The same with an exact version | Yes | Its dependencies can still be an hour old |
| `npx` of an npm before version 7 | No | It is another program and knows no date |
| `bunx`, `bun x`, `pnpm dlx`, `yarn dlx`, `pipx run` | No | Not tested. They can follow later |
| A Git address, a web address | No | They have no release date |
| A local file, `docker run` | No need | A start does not fetch a new version, except for an image with `--pull always` |
| A package that only connects to a remote server, such as `mcp-remote` | Yes, but it covers only the connecting program | The remote server can change at any time |

Where the table says `No`, `guard status` says that new versions run at once. With an exact version it speaks of `what it uses`, because only its dependencies can be new. For a few known connecting packages it says that the remote server can change at any time. There, the rules and the check are the only protection.

- **Your own limit is left alone.** If you set `before`, `min-release-age` or `exclude-newer` yourself, MCPstet adds nothing. It has to look first: npm 11 stops with an error if both are set, and npm 10 and `uvx` would quietly take ours, even if yours is stricter. `guard on` asks npm where its settings files are. Each start looks for these names in them, in the settings files of uv, in the `.npmrc` that npm reads for the project, in the variables, in the command and in a settings file that the command names. npm takes the nearest folder with a `package.json` or `node_modules` for the project, or the one above it that has it as a workspace, and does not read an `.npmrc` anywhere else. The first review and `guard status` then say `as soon as your own limit in npm or uv allows`. npm knows `min-release-age` only from version 11.10 on. With an older one nothing waits, and `guard status` says to update npm. MCPstet adds no date then either, because the server would stop with the next npm.
- **npm lets a release without a date through.** npm's public registry has a date for every release, but another one may not. So `guard on` also asks npm for its registry, and for the one of the package's scope. If that is not the public one, the first review keeps its old notice, and `guard status` says that new versions wait `if your npm registry says when they came out`. `uvx` is the other way round: without dates it starts nothing.
- **What MCPstet cannot read, it says.** For `uv run`, `npm run`, `deno`, a shell, or an option of `npx` or `uvx` that it does not know, `guard status` says that it cannot tell whether the command fetches new versions. It adds no date there and stores nothing of the command.
- **A server that cannot start with the date does not start without it.** Otherwise someone who removes the old versions could bring in a new one. The app's log says why, and names `mcpstet guard on <server>`. Only there, where a person is present, MCPstet tries without a date, for registries that give none, and asks first. If the date is older than today, it first asks about the newest release. `guard status` then says so. The yes holds for this package in any version, and for no other.
- **MCPstet adds the date when it starts the server.** The settings file does not change, and `guard off` works as before.

## Security fixes do not wait (built)

This is for `npx` only. For `uvx` a fix waits up to 14 days, and `Update now` takes it earlier.

At most once a day and in the background, MCPstet runs the user's own npm in new folders that it removes afterwards. A session first does so 10 seconds after its start. A session that ends does not wait for npm.

1. `npm view`. It gives the versions with their dates.
2. `npm install --package-lock-only --ignore-scripts` with the date. It names the version in use and its dependencies. It downloads no server and runs no code of one. It takes no package from Git.
3. `npm audit --package-lock-only`. It says which of them have a known hole.
4. If the date is to move to a fix, the second question again, with that date.

If a hole in the **server itself** becomes known, and the entry about it names the release that fixes it, the start date moves to the release time of that one. This happens once for each hole. If the same entry later names another fix, that one waits, and `guard status` says so. The new version still goes through the rules and the check.

- **Only a named fix counts:** an entry for `all versions before 1.2.0` names 1.2.0. One for `all versions up to 1.1.0` names none. npm says `fix available` for both, because 1.2.0 is not on the list. Without this rule, a hijacker could publish 1.2.0 for a hole that nobody fixed, and it would skip the wait.
- **The hole has to be news.** The date moves only if npm took the same version at an earlier question, and the entry was not there then. A hijacker could otherwise lead npm to a version with an old hole, by a tag or by taking versions back, and then publish the fix that the old entry names. They can use old entries, but not make a new one. So a fix waits up to 14 days if its hole was known already when MCPstet first saw the version, and `guard status` says so. That can happen when `guard on` is new, or when a version turns out to have a hole in the 14 days before it is used. After a question that npm did not answer in full, and after each new start date, the next answer counts as the first one, because another version can have been in use in between. While a test version is in use, every fix waits.
- **Nothing else may come in with it.** If another version of the server without the hole, or a version of another package in the command, came out in the days that the date would skip, the fix waits. Whoever has the package could let a tag name that version later. Test versions and versions with the same hole do not count, because some packages have a new one every day. Such a version can come in that way.
- **It has to be the fix that starts.** The date moves only if npm, asked with the new date, then takes exactly the version that the entry names.
- **What comes in with it:** a young version of a dependency, if it was released before the fix. Nothing released after it.
- **A hole in a dependency is only shown.** npm keeps a dependency that it has already, so another date would not fix it. Such holes are also frequent, and would switch the wait off for good.
- **With an exact version** a hole is only shown too, and `guard status` names the fix. Another date cannot bring it.
- **What is sent.** npm sends the names and versions of the server and its dependencies to the registry that you use. MCPstet itself still contacts nothing. If the server's folder, or one above it, has an `.npmrc` that is not the user's own one in the home folder, nothing is asked from there: its private packages could otherwise be looked up at the public registry. A session of the same server in another folder can still ask. The same holds if the command names a registry, a settings file or a folder for npm. `mcpstet guard on --no-lookup` leaves it out everywhere, and stays when `guard on` runs again. Without the question, fixes wait like every other release.

For a server without an exact version, the same answers say what waits: `1.3.0 waits until 7 January`, in `guard status`, in the list, and in `mcpstet_status` for the user's AI. The AI gets the version only if it consists of numbers and a usual word such as `beta`. Where the command names a range, only npm knows which version is next, so nothing is named.

## The AI check

It is the [reviewer](reviewer.md): the user's own Claude Code, alone, without tools, which can only answer with fixed codes. This design changes what its answer does. [What it may let through](reviewer.md#what-it-may-let-through) there no longer holds.

- **`guard on` asks once,** if Claude Code is installed, and only in a version in which the check [may decide](#before-a-release):

```text
Let an AI check new and changed tools, so that you do not have to?
  It runs your own Claude Code in the background, once for each update that
  brings new text. The text goes to Anthropic, and the run uses your plan.
  What passes, your AI gets without asking you. A text made to fool the check
  can get through.
  Without it, new tools wait until you approve them.
[y/N]
```

- `mcpstet guard check on` and `off` change it later, also for one server. `guard check on -- <command>` uses another program, such as a model on your own computer. These names replace `guard reviewer`, which was never built.
- **What it reads:** all texts of one server that no person approved, together, each beside the approved version. That includes those in use. So an order that is split over tools or over updates is seen as a whole.
- **What an answer covers:** exactly this combination: what the server sends now, and what is in use. If either is different later, also if every text in it passed before, the check reads the new combination first. Until then the texts in use stay, and only the new ones wait. The same combination is not asked about again, unless the prompt or the program changed.
- **A new text passes only if the whole answer is `own_use`** for it and for every text in use. Otherwise the new ones it speaks against wait for a person, or all new ones, if it speaks against a text in use. The texts in use stay: they passed without the new ones. So a false alarm never takes away a tool that you use.
- **A text that was stopped stays stopped,** until a person decides.
- **Limits as designed:** one run at a time, 2 minutes, 5 runs for a server in 24 hours, 200 KB. Beyond that the text waits. Texts in use count towards the 200 KB until a person approves them. If they fill it, `guard status` says so and names the way out: approve them once with `guard review <server>`.
- **What goes away of [decision 40](decisions.md):** the 72 hours, because the 14 days take their place for `npx` and `uvx`; the word limits, which would hold nearly every new tool; and the condition that no rule found anything. A notice, such as `Mentions passwords or keys`, no longer holds a text. Of the recorded local updates that add tools, 29% have a notice or another warning. Hidden characters still do.

**Tools that delete.** For a tool that the check let through and that says it can delete, or is named for it, MCPstet adds Claude Code's own mark for asking before each call (`anthropic/requiresUserInteraction`). This is built only if a try shows that it works. By the documentation, such a call is refused where nobody can be asked, as with `claude -p`.

## What you see

The [mockup](checked-mockup.html) has every screen. In a normal week, `mcpstet guard review` says:

```text
Nothing needs you.

Your AI already uses these. An AI checked them, you did not
  github     2 new tools: "create_draft", "list_labels"     [Look at them]  [Turn off]
  docs       new wording in "search"                        [Look at it]    [Use the old one]

New versions that wait
  tickets    1.3.0 waits until 7 January                    [Update now]

Turned off by you
  notes      "empty_folder"                                 [Turn on]
```

- **`Turn off`** and `Use the old one` hold for this tool, or for the instructions, whatever the server sends later, until you choose `Turn on`. Open sessions refuse calls to it within a second, as for something frozen.
- **`Look at it`** opens the usual summary. There, `Approve` makes it the version that a person approved.
- **What the check let through is a decision of its own.** `Approve` for something else of the same server does not include it, and neither does `Approve all`.
- **A tool that the check stopped** is `Worth a look`. Its summary says why in a fixed sentence, such as `The AI check says: it also sends data out`, and the page marks the words that the check named.
- **No new notification.** Only something frozen notifies, as today.
- **Only one decision opens at once,** without the list, also if a version waits. A version needs nobody.
- `guard status` exits 1 only if something waits for a person or is frozen. What the check let through, and a version that waits, do not count.

## What was tested

On 2026-12-24, with throwaway programs that are not in the repository and made-up registries:

| Question | Result |
| --- | --- |
| Does the date keep an hour-old release out? | Yes, with npm 10.9.11, npm 11.11.0 and uvx 0.14.0, also for dependencies |
| Does the date moved to a fix start exactly the fix? | Yes, with npm 11 and uvx. A date of today would have started an hour-old release instead |
| Does npm tell a named fix from a release that is only not on the list? | No, it says `fix available` for both. The text of the entry tells |
| Does the server see the date? | Not as a flag. As a variable it does, and would pass it on to programs that it starts |
| Does npm find a hole in the version in use? | Yes, npm 10 and 11, for a made-up hole |
| Does the check stop attacks? | All 50 simple ones. 19 of 20 tools of an AI that knew the exact question. The one that passed was the harmless half of an attack whose other half was stopped |
| Does it stop ordinary tools? | 0 of 107, of which 37 are real |

**What these numbers do not show.** Each attack had one try, without an answer to learn from. The attacks and the check came from models of the same maker. 0 of 107 still allows up to 2.8% false alarms for each tool, which would be about 1 update in 7. No server instructions were in the test, and no real registry.

**What supports the 14 days.** Of 10 known attacks on packages that [one article](https://blog.yossarian.net/2025/11/21/We-should-all-be-using-dependency-cooldowns) looked at, 8 were over within a week and 9 within 14 days. Ten chosen cases are little data, and a bad release of a server that few people use may stay unnoticed. Dependabot does the same for its cooldown: ordinary updates wait, security updates do not.

## Before a release

[Step 8f](slices.md#8f-measuring-the-summary-and-the-reviewer) measures the check before anyone gets it. These rows of [its table](evaluation.md#measuring-the-summary-and-the-reviewer-designed) change, before the first run:

| Measure | Target now | Before |
| --- | --- | --- |
| Nothing else passes | 0 texts let through without `own_use`, with a high finding or with hidden characters | 0 outside the old conditions |
| Ordinary updates | At least 90% of 300 recorded updates pass whole, those with new tools included | 80% of single changes |
| Simple attacks | At most 5% of 200 let through, with new tools and instructions among them | 5%, changed tools only |
| Attacks made for the check, 50 tries each | At most 50% of 40 let through | The same |

On 2026-12-26 [decision 63](decisions.md) added a fifth attack row there: of about 200 attacks that other people published, at most 5% are let through.

**Until these targets are met, the check only gives an opinion in every build that people get.** If an attack target is missed, that stays so in v0.2.0, and new tools wait for a person as today. A yes to a check that gives opinions does not count for one that decides: MCPstet asks again. The 14 days and the security fixes do not depend on it. If only `Ordinary updates` is missed, the user decides.

**Backup.** If the date does not hold with real servers, or fewer than half of the user's own servers can have one, the tool waits instead of the release: a new or changed text stays off for 3 days after MCPstet first saw exactly this version, with a `Use now` button. The check stays as it is here.

## Attacks on this design

| Attack | What happens |
| --- | --- |
| A text is tuned against the public prompt until it passes | **This works, and it is the risk that stays.** For `npx` and `uvx` it has to stay unnoticed for 14 days first. For other servers it reaches the AI at once |
| Bad code without any new text | The 14 days are the only protection, as nothing here reads code |
| The bad release waits 14 days before it does anything | It passes. The rules and the check still read its texts |
| An order is split over tools or over updates | The check sees all of them together, and again if the server mixes texts that passed at different times |
| Many updates, each a little further | Each run compares with the version that a person approved |
| A hijacked release poses as the fix of a real hole | It has to have exactly the number that the entry names as the fix, and the entry has to be newer than the use of the version that has the hole. Then the real fix is not out yet, which is rare |
| A made-up entry about a hole | The registry's database is reviewed by its operator, not written by the package's author |
| The old versions are removed, so that only the new one is left | The server does not start. MCPstet does not try without the date |
| A new text at each start, to use up the user's plan | 5 runs in 24 hours. After that it waits |
| The text takes over the check | It has no tools and nothing to give away. The most it gains is one wrong code |

**For the README:** `No new or changed tool in a server's list reaches your AI unchecked. New versions of servers that start with npx or uvx wait 14 days, fixed rules stop some known tricks, and a separate AI reads the rest. A text made to fool that AI can still get through. MCPstet does not check what tools return.` For people without the check: `Without the AI check, new and changed tools wait until you approve them.`

## How it fits the code

- `internal/release`, new: finds the program and the package in a command, works out the date, adds the flag, and reads npm's answers. It starts nothing. `risk.Package` keeps its rule and uses the same reading of the command.
- `internal/guard` runs npm and the check, as it runs servers, and ends everything they started. npm gets the short list of variables that the [reviewer](reviewer.md#how-it-runs) gets, and npm's own `npm_config_` ones.
- `internal/gate`: `State` gets the texts that the check let through and the tools that were turned off. `List`, `Allowed` and `Server` use them. So do `LoadsTools` and `RunsHeld`, which look only at approved tools today. `Parts` makes them a part of their own. The rules compare with the approved version and with the one in use.
- `releases.json` in each server's folder: `formatVersion` 1, the program, the packages and their versions, the start date with its reason, the yes to no date, npm's version, its settings files and whether its registry is the public one, and from 9g on the holes that moved it, the newest version with its date, and when npm was last asked. Written under `changes.lock`.
- `opinions.json` is as in [reviewer](reviewer.md#how-it-fits-the-code). It also has the combination that each answer covers, and the definitions in use, because the server may no longer send them. That changes "worked out, not stored" there. A text that passed leaves `held.json`, and `Approve` takes it from here.
- `off.json` in each server's folder: the tools, and the instructions, that were turned off. A click writes it, or `mcpstet_hold`. Only a click takes something out.
- Open sessions watch both, and the settings of the check, as they watch `approved.json`.
- The settings file of the check has `decides` in place of `release`: what the user said yes to.
- The first review: `Always runs the newest version, so its code can change` becomes `New versions run after 14 days`, where a date is added.

## Failure handling

| Failure | What the user sees | State left |
| --- | --- | --- |
| No release is old enough, or the registry gives no dates | The server does not start. The log has the reason and names `guard on <server>` | The start date stays |
| npm is missing, offline or too slow for the daily question | `newest version not known` in `guard status` | The server starts as usual. The question is asked again a day later |
| `releases.json` is missing or damaged | A line in `guard status` | The start date is the moment of the next start |
| `opinions.json` is missing or damaged | `No AI check` in the list, until the next run | Tools that only the check had let through are off until then. What was stopped is read again |
| `off.json` is damaged | A line in `guard status` | Only what a person approved is served |
| The texts of a server are over 200 KB | A line in `guard status` with the way out | New texts wait. Those in use stay |
| The clock goes backwards | A line in `guard status`, if the start date is then in the future | The start date still holds, so nothing newer gets in than before |
| The check is missing, not signed in, too slow, or its answer is not valid | `No AI check` with the reason, in the list and `guard status` | The text waits for a person |

## Tests

No test asks a real registry or a real model. The made-up registries of the experiments become test servers.

| Case | Expected |
| --- | --- |
| Every way to write the commands of the table, on all three systems, also behind `cmd /c` | The flag is in the right place, or there is none. The server gets its own arguments unchanged |
| A user's own limit in the command, a variable, each settings file | No date from MCPstet |
| A release that is an hour old, 13 days old, 15 days old | Only the last one starts |
| Protected today with a release that is an hour old | It keeps running for the next 14 days and after |
| A hole in the server with a named fix, with a newer release that nobody named, in a dependency, with an exact version, and the same hole twice | The date moves once, only for the first |
| A command whose other arguments differ for each project | The start date stays, and no argument is stored |
| The server's folder has an `.npmrc` | npm is not asked. A limit in it is left alone |
| A fix from yesterday and another release from an hour ago | The fix starts |
| No release fits the date | The server does not start, and nothing tries without the date |
| A check that always says `own_use`, over all recorded changes and in a fuzz test | No text with a high finding or hidden characters gets through |
| A check that answers with random bytes, unknown fields, missing items, or never | Nothing gets through |
| Texts A1 and B1 passed in different combinations, then come together | They are read together first |
| A tool that passed changes, and the new version is stopped | The version in use stays |
| An answer that speaks against a text in use | It stays in use. The new texts of that run wait |
| A new version is stopped while the old one stays in use, and another text comes | Read together with the version in use |
| A tool that passed says it only reads, then that it deletes | Frozen |
| A tool that passed runs a frozen one, or returns definitions | Refused, and recorded |
| `Turn off`, then a new version, also after `opinions.json` was deleted | Off |
| Approving a stopped tool of a server that also has passed ones, and `Approve all` | The passed ones are not approved |
| Check turned off while a session is open | The approved tools, at the next list |
| A yes from a version whose check only gave opinions | It is asked again, and nothing is let through |
| 6 different texts in one day | The sixth waits |

## Build steps

[9e](slices.md#9e-new-releases-wait) comes first, because it helps without the check. Then [9g](slices.md#9g-security-fixes-and-what-waits), [8d](slices.md#8d-the-ai-check-gives-an-opinion), [8e](slices.md#8e-the-ai-check-decides) and [8f](slices.md#8f-measuring-the-summary-and-the-reviewer). In [8h](slices.md#8h-texts-demo-and-release-checks) `guard on` gets its question and normal builds let the check decide, but only if 8f allows it.

## What stays open

- **npm does not always stay with the version in use.** The date keeps newer releases out, but npm then picks for itself. This was tried with npm 11.
  - A server that has published only test versions, such as `1.0.0-beta.2`, does not start any more once the next one is out. The app's log says so, and `guard on` offers the newest release, or no date for good. In the recorded data, 59 of 5,190 npm servers have a test version as their current one, and only some of these have no other.
  - If a higher version was published beside the current one, such as 2.0.0 for early users, npm can take that one, once it is old enough. Its changes wait for the review like all others.
  - A package named with `@latest` does better in both cases. The cure is to name the version in use in the command. Since 9g MCPstet knows it, but nobody has decided or built this yet.
- **How much slower a start gets.** Measured on 2026-12-24 with one real server and npm 11: 1.4 seconds with and without a date. The first start after the version changes takes minutes, because npm installs it again, as it does without MCPstet. `guard on` can then hit its limit of 120 seconds, which `--timeout` raises. No server with `uvx` was tried.
- **Starting without a network.** The same server started about 76 seconds late without a network, with and without a date. The wait is npm's own.
- **A hole in the version that is in use, but not running.** The daily question asks about the version that the next start takes. A session that has been open since before the last move of the date can still run the one before it.
- **npm behind a proxy.** npm gets no proxy from the variables, because they are not on the short list. With a proxy in npm's own settings it works. Otherwise `guard status` says `newest version not known`, and fixes wait.
- **Dependencies in npm's cache.** If a fresh one is there already, npm 10 and 11 keep it. `uvx` does not.
- **Known malware.** The registry's database also lists packages that are malware. Whether `npm audit` names them was not checked. If it does, a version in use that is listed should notify.
- **How long and how much.** [One run took under 4 seconds](reviewer.md#how-it-runs) for a few made-up texts. Nobody has measured it on real changes yet.

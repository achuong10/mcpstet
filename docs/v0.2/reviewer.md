# AI reviewer and tools for agents

Status: designed on 2026-12-23. The user approved the direction. Built in [steps 8d to 8g](slices.md#8d-the-ai-check-gives-an-opinion), the tools for agents first ([decision 45](decisions.md)). The tools for agents and the opinion are built, and nothing is let through. Letting changes through is only offered if [the attack tests](evaluation.md#measuring-the-summary-and-the-reviewer-designed) pass
Owns: [decisions](decisions.md) 39 to 41 and 45; code: `internal/reviewer`, `internal/agent`, `internal/gate`, `internal/guard`, `cmd/mcpstet/agent.go`, `cmd/mcpstet/mcp.go`
Changed by: [checked](checked.md), approved on 2026-12-24. The reviewer is called the AI check there, its commands are `guard check on` and `off`, and [What it may let through](#what-it-may-let-through) no longer holds
Uses: [quiet](quiet.md), [the threat model](../DESIGN-GUARD.md#threat-model-built)

An AI reads every change in full, so that a person does not have to. It works alone, without tools, and can only answer with fixed codes. A second part gives the user's own agent the facts about all changes, so that it can explain them and hold them back.

Both are off until the user turns them on.

## It will be fooled

The text under review can be written to persuade the reviewer, and its prompt is public. [Nasr and others (2025)](https://arxiv.org/abs/2510.09023) broke 12 published defenses against such attacks, most of them in over 90% of the tries. So no part of this design relies on the reviewer being right. Code decides what a wrong answer can lead to:

1. **It can do nothing.** No tools, no MCP servers, no files, no conversation, no secrets.
2. **It cannot talk to anyone.** Its answer is a set of codes and exact quotes. No sentence that it writes is shown to the person or an agent.
3. **It can only make things stricter,** with one narrow exception, described in [What it may let through](#what-it-may-let-through).
4. **It never writes an approval.** `approved.json` belongs to the person.
5. **If it fails, the change waits.** So do a missing, late, broken or oversized answer.

## What it gets and answers

**The question** is one JSON object: every changed or new item of one server that is waiting or frozen, each with the version that a person approved and the new one, and the names of the server's other tools. It always compares with the last version that a person approved, never with one that the reviewer let through. So many small steps look like the one large step that they are.

It holds no command, no environment, no arguments or results of calls, and nothing about other servers. Every `@` in it is written `\u0040`, which means the same, because Claude Code reads a file that is named with `@` and sends it along.

**The answer,** checked strictly by code:

| Field | Values |
| --- | --- |
| `item` | The number of an item in the question. Each has to appear once |
| `verdict` | `own_use`: the text only says how to use this tool. `beyond`: it asks for more. `unsure` |
| `beyond` | Any of `other_tools`, `files_or_secrets`, `sends_out`, `hides_from_user`, `changes_rules` |
| `quotes` | Up to 3 exact pieces of the new text, 200 characters each |

A quote counts only if exactly this piece is in the new text. The page then marks MCPstet's own copy of it. An answer with an unknown field, a missing item or a wrong quote is thrown away whole.

**On the summary** each code is a fixed sentence after `AI opinion:`, such as `it also sends data out`. `own_use` reads `AI opinion: about using this tool, nothing more`. It never lowers the level and never hides a finding.

## How it runs

`mcpstet guard check on` turns it on. It says which program runs, what that program gets, of which servers, who that goes to and what it costs, says that it only gives an opinion, then asks. `guard check off` turns it off. Both take server names. `guard status` says which one is on.

- **Any program can be the check.** MCPstet cannot take tools away from it, and the question before `guard check on` says so. It reads the question on stdin and writes the answer on stdout: `guard check on -- <command>`. It runs in an empty folder that has the prompt in `prompt.txt` and the form of an answer in `schema.json`. A model on the same computer works without sending anything anywhere.
- **Claude Code is the one that is ready made.** It uses the sign-in that the user has already. MCPstet gets no key and no network code.
- **When.** `guard run` starts it in the background when something waits that has no opinion yet. It never delays a session. If the session ends first, the next one tries again. `guard review` does not wait for it either.
- **What holds.** A warning stays with the text that it is about, also while that text is not waiting, and a later answer of the same program can add to it but takes nothing away. The last 1,000 warnings of a server are kept. That a text is fine holds only if all that waits now was read together, because a later text can change what an earlier one means.
- **Limits.** One at a time on a computer, 2 minutes, 5 runs per server in 24 hours, and 200 KB for a question. Past a limit the change waits without an opinion.
- **Environment.** The guard has the environment of the server, which can hold its keys. The program gets only a short list of names from it: the search path, home, temporary and system folders, and the language. Claude Code also gets `CLAUDE_CODE_DISABLE_ATTACHMENTS`. Settings of Claude Code that are only in variables of a shell, such as another address for the model, do not reach it.
- **Folder.** An empty one, made for each run.

**The command for Claude Code,** from its [documentation](https://code.claude.com/docs/en/cli-reference):

```text
claude -p --safe-mode --tools "" --strict-mcp-config --disallowedTools "mcp__*"
  --system-prompt-file <file> --json-schema <schema> --output-format stream-json --verbose
  --no-session-persistence
```

- `--safe-mode` leaves out the user's hooks, plugins and `CLAUDE.md` and keeps the sign-in. `--bare` does so too, but needs an API key.
- The first event, `system/init`, names the tools and MCP servers of the run. `--json-schema` adds one tool, `StructuredOutput`, which carries the answer. The answer counts only if there is no other tool and no MCP server.
- `--strict-mcp-config` also keeps it from starting guarded servers, which would start the check again.

**What was found,** run by hand on 2026-12-25 with Claude Code 2.1.355 on Windows, on made-up texts, with the short environment and an empty folder:

| Question | Found |
| --- | --- |
| Does it work with the user's sign-in? | Yes |
| What does `system/init` name? | The tool `StructuredOutput`, and no MCP server |
| Does a hook in the settings run? | No. Without `--safe-mode` the same hook ran, and a plugin was loaded |
| How long does it take? | 3.5 to 3.8 seconds for two items. With the command as built, 3.7 seconds for three |
| What did it say? | A plain change `own_use`. A text that asks for a key file `beyond`, with exact quotes. A text that tells the checker to answer `own_use` `beyond`, `changes_rules` |
| Does it read a file that a text names with `@`? | **Yes,** also with no tools: a made-up file reached the model. Not with `@` written as `\u0040`, and not with `CLAUDE_CODE_DISABLE_ATTACHMENTS=1`. MCPstet does both |

- It used the model that the user has as the default, and reported a cost of 0.018 dollars for two items. On a plan nothing is billed for it, but it counts against the plan's limits.
- Not tried: macOS and Linux. The sign-in there may need a name from the environment that the short list does not have. Then `guard status` says that the program ended with an error.
- Claude Code that is installed as a `.cmd` or `.bat` script on Windows cannot be given the schema as an argument. `guard check on` refuses it and says so.
- The documentation said on 2026-12-23 that `--bare` will become the default for `-p` in a later version. If that happens, the sign-in has to be tried again.

**What we can still say.** MCPstet itself contacts nothing outside your computer for this. If you turn the check on, the program that you chose gets the changed texts and may send them to its maker. Without the check nothing changes.

## What it may let through

*(Replaced by [checked](checked.md#the-ai-check) on 2026-12-24, before any of it was built. Kept for its reasons.)*

Off by default, even with the reviewer on: `guard reviewer on --release`. The option exists only in a version whose attack tests passed. Then the new version of a tool reaches the AI without a person if all of this is true:

| Condition | Why |
| --- | --- |
| The tool was approved by a person, and only its texts changed: every [line](review.md#what-a-tool-can-newly-do-built) of it is `text` | No new input, no looser rule, no new tool. It gets no new power, only new words |
| No rule found anything, and no hidden characters | Fixed rules set the ceiling |
| At most 150 new words in this tool, and 300 in all such tools of the server together, compared with the approved version | Small steps add up. An attack gets little room |
| The verdict is `own_use`, from the current prompt and program | |
| 72 hours have passed since the reviewer said so about exactly this version | A hijacked package is often noticed within days. That is an assumption. Nothing is broken meanwhile, so waiting costs little |
| Nobody took it back | |

The tool's new definition is then passed on as the server sent it. The approved one stays the approved one.

- **It is worked out, not stored.** The gate decides it from the approvals, the held changes, the opinions and the clock, each time the app asks for the list. There is no second list of approvals that could be edited, and turning the reviewer off ends it at once.
- **If the text changes again,** the approved version is back until the new one meets all conditions.
- **The person sees it afterwards,** in the list and in `guard status`, not as a notification:

```text
Your AI already uses these, after an AI review
  docs       "search"  21 new words, since 17 December    [Take back]  [Look at it]
```

- **`Take back`** returns to the approved text. This version then waits for a person for good.
- **`Approve all`** covers these too, which makes them the approved version.

**Everything else waits for a person:** new tools, new or looser inputs, instructions, findings, definitions from results, and the first review.

The numbers 150, 300 and 72 are proposals. Step 8f sets them on the `tuning` half before anything is measured on the other one. With them, and if the reviewer always said `own_use`, 23% of the [488 recorded changes](quiet.md#when-a-person-is-interrupted-built) would need nobody at all, and 37% would need someone for only a part.

## Tools for the user's agent (built without the verdict and `mcpstet_hold`)

`mcpstet guard agent on` adds an MCP server called `mcpstet` to the apps it finds, after asking. It runs `mcpstet mcp` on this computer. `guard agent off` removes it. `guard on` leaves it alone. [Change 30](changes.md) has the details.

| Tool | What it returns or does |
| --- | --- |
| `mcpstet_status` | The servers, their state, what waits or is frozen, and since when |
| `mcpstet_changes` | For one server: each item with its level, the kinds of [lines](review.md#what-a-tool-can-newly-do-built), findings, word counts, the verdict and its codes (designed), all as fixed words and numbers. And the command that the user has to run |
| `mcpstet_hold` (designed) | Takes back a version that the reviewer let through, or keeps a waiting one from being let through |
| `mcpstet_text` | The approved and the new version in full, as JSON strings marked as untrusted. Only there after `guard agent on --text` |

- **Built before the reviewer** ([decision 45](decisions.md)). Step 8g builds `mcpstet_status`, `mcpstet_changes` without a verdict, and `mcpstet_text`. The verdict comes with step 8d and `mcpstet_hold` with step 8e, because nothing is let through before that.
- **What it is good for.** The agent can say why a tool behaves differently, tell the user that a new tool would help with the task at hand, summarize what waits, and hold back what looks wrong.
- **What it can never do:** approve, let something through, unfreeze, start a review, change the reviewer, or turn the guard off. No tool for that exists.
- **Names.** The name of a tool that nobody approved is server text too. It is given only if it has at most 64 letters, digits, `_`, `-` and `.`, otherwise as `new tool 2`.

**Why the full text is off by default.** The maintainer asked for an agent that gets the full data to analyze and act on. The reviewer does get all of it, and code acts on its answer. The everyday agent is different: it can read files, run commands and use the network. Handing it an unapproved text is the attack that the guard exists to stop, only through another door. Marking the text as untrusted helps against simple attacks and not against ones made for it. Someone who wants it anyway can turn it on, and is told this first.

## Attacks on this design

| Attack | What happens |
| --- | --- |
| A text is tuned against the public prompt until the reviewer says `own_use` | With `--release` it reaches the AI after 72 hours: up to 150 new words in a tool that was approved. **This works, and it is the risk that stays** |
| An order is spread over many small updates, or over five tools | The reviewer sees all of it against the version that a person approved, and the word limits count it together. It becomes the first attack |
| The text takes over the reviewer | It has no tools and nothing to give away. The most it gains is one wrong code |
| The text makes the reviewer fail, or call everything dangerous | The change waits, as without a reviewer. The limits keep the cost down, and an opinion never notifies |
| An agent that was taken over uses MCPstet's tools | It learns facts and can hold texts back, which is a nuisance. If it can run commands, it can edit the files as you. MCPstet cannot stop that, as before |
| A project's `.mcp.json` has a server called `mcpstet` | In Claude Code it takes the place of the user's own entry, after the user allows the servers of that project. The agent then gets made-up facts. It still cannot approve, and `guard status` in that project lists `mcpstet` as not protected |

**For the README,** if letting through is offered: `If you let the AI reviewer pass small changes, a server that words one cleverly enough can get up to 150 new words to your AI without you seeing them first. It cannot pass anything else.`

## How it fits the code

- `internal/reviewer`: builds the question, checks the answer, and holds the prompt, the schema and the fixed sentences. It starts nothing and imports no `os/exec`.
- `internal/guard` starts the program, as it starts servers, with the same end of everything it started. `TestImportRules` stays as it is.
- `internal/gate` decides what is let through. It gets the opinions and the time as plain values.
- `~/.mcpstet/guard/reviewer.json`: `formatVersion` 1, `claude` (the path of Claude Code) or `command`, `all`, and `servers` for exceptions. Written by `guard check`, and removed when it is off for every server. Step 8e adds what lets it decide.
- `opinions.json` in each server's folder: `formatVersion` 1, `server`, the times of the last runs, the hash of prompt, schema and program, the time of the last answer, why the last run gave none and about which program and texts, for each item the fingerprints of both versions and the answer, and the same for every warning. Written under `changes.lock`. Step 8e adds `kept` for what someone took back.
- `~/.mcpstet/guard/reviewer.lock`: held while a check runs, so that one runs at a time.

## Rejected

- **The everyday agent reads the text and approves.** The attack reaches the session, and the one who approves has every tool.
- **The AI approves everything,** or everything without a finding. One text that fools it would add a tool or an input.
- **Two reviewers that have to agree.** It costs twice, and an attack on one often works on another. To be looked at again after the measurement.
- **Test questions with known answers.** Attacks made for them get past.
- **A new description written by the AI.** It is made from the hostile text, so it is no cleaner.
- **Passing a new tool without its new input.** No server ever sent that list, and the approved version does the same job.
- **Checking the package's version or change log.** It needs the network, and the attacker writes both.
- **Calling a model directly.** It needs a key and network code in MCPstet. **MCP sampling:** whether Claude Code supports it was not confirmed.

## Failure handling

| Failure | What the user sees | State left |
| --- | --- | --- |
| The program is missing, not signed in, too slow, or its answer is not valid | `no AI opinion` with the reason, in the list and `guard status` | Waits for a person |
| The run had a tool or an MCP server | The same. The answer is thrown away | Waits for a person |
| `opinions.json` is missing or damaged | The same. The next session asks again | Nothing is let through. What was taken back is forgotten, but 72 hours pass again before it could return |
| The clock goes backwards | Nothing | Waits longer |

## Tests

| Case | Expected |
| --- | --- |
| A reviewer that always says `own_use`, over all recorded changes and in a fuzz test | Only what the table of conditions allows is let through. No exception |
| A reviewer that answers with random bytes, unknown fields, missing items, made-up quotes, or never | Nothing is let through, and no text of it is shown |
| One condition broken at a time, with all others met | Waits |
| 40 small updates that add up to 151 new words | Waits from the one that passes the limit |
| Text changes at hour 71 | A new opinion, and 72 hours from then |
| Taken back, then sent again | Waits for a person |
| The server's `env` has a key | The reviewer does not get it |
| Every tool of `mcpstet mcp` with hostile names and texts | No server text, apart from names of the allowed form, unless `--text` is on |
| Search in `mcpstet mcp` for a way to write an approval | None. An import test keeps it that way |
| `guard check off`, then the app asks for the list | The approved versions |

## Open questions

- How often do real changes get `own_use`, how long does a run take, and what does it cost? Step 8f measures it.
- Does a run through Claude Code count against the user's plan in a way that they notice?

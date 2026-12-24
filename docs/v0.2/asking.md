# Asking inside the app

Status: designed on 2026-12-24, revised the same day after an adversarial review, approved by the user on 2026-12-24. Nothing of it is built yet. To be built in [step 9d](slices.md#9d-asking-inside-the-app-build)
Owns: [decisions](decisions.md) 48 and 49; code: `internal/agent`, `internal/guard`, `cmd/mcpstet`, `internal/page`
Uses: [the tools for the user's agent](reviewer.md#tools-for-the-users-agent-built-without-the-verdict-and-mcpstet_hold), [the review page](page.md), [experiment 13](../DESIGN-GUARD.md#experiments)

Today a person has to leave the app, open a terminal and run `mcpstet guard review`. With this, the agent can ask for the review. The app shows one question, and a yes opens the review page in the browser. The question never approves anything.

```text
You    What is waiting in MCPstet? Let me look at it.
App    mcpstet asks: Changes wait for your decision. Open the review in your
       browser? Nothing is approved before you decide there.   [Yes] [No]
       -> the review page opens, and you decide there as today
```

It is part of `mcpstet guard agent on`, which is off until the user turns it on.

## Why the question never approves

- **A yes does not prove that a person said it.** MCP does not ask for that. In Claude Code a hook can say yes without showing anything, and can turn a No into a yes. A hook that accepts every question for convenience would then approve every change.
- **The agent picks the moment and writes the text around the question.** Both can come from an attack in something that it read.
- **The question has no room for the change.** `Nothing unusual found` is not a promise: the rules had no finding for 37 of 60 made-up attacks. Seeing the change is what protects.
- It would save one click.

A yes that nobody gave opens a page and approves nothing. It becomes dangerous only together with an agent that can press buttons in the browser. [Attacks](#attacks-on-this-design) has that case.

## The tool

`mcpstet_review` has no inputs. Its description says that it asks the user to open the review, that only the user can decide there, and that it is for when the user wants to decide. It is marked as not read-only and not destructive.

| Situation | What the tool does |
| --- | --- |
| Nothing waits | Says so, without a question |
| The app did not say that it can show forms, or there is no screen, as with SSH | Gives the command for the terminal, without a question |
| A question or a review from this session is open | Says so, without a question |
| The last question was less than 5 minutes ago, whatever the answer | Gives the command, without a question |
| **Yes** | Opens the review. Once the page is there, it says: `The review is open in the user's browser. Only the user can decide there.` |
| **No, or closed** | Says that nothing was opened, and gives the command |

- **The question** has only fixed words. It has no number, no name, no text of a server and nothing from the agent. So does everything that the tool answers, apart from the command.
- **A form without fields, not a link.** The Code tab of Claude Desktop cancelled every link without showing it. The link to a review also holds its key, which the app would then see, and MCP forbids links that are already signed in.
- **The link is never told** to the app or the agent, neither in an answer nor in a log.
- **A question ends** with its answer, when the app cancels the call, or when the app closes. If the call was cancelled, MCPstet cancels the question too, and an answer after that does nothing.
- **Something waits** if a stored server has held changes. Every stored server counts, as in `guard review`, and not only those in the settings of the apps.
- An app that says `elicitation` with nothing in it can show forms, by the MCP rules.
- `mcpstet mcp` keeps its MCP versions, up to 2025-11-25. Forms with a field worked with it in both apps. **A form without fields was tried only with 2026-07-28,** so 9d tries that first. If it is not shown, the form gets one field with the choices `Open the review` and `Not now`.

**Other apps.** Cursor and the chat of Claude Desktop were not tried. There, the question appears if the app can show it. Otherwise the agent gives the command, as today.

## The review that it opens

**Which process.** `mcpstet mcp` still cannot write anything. After a yes it starts its own program once more, as `mcpstet guard review --from-app`, always with these words. That process opens the browser, serves the page and writes the approval, with the code of today. The proxy, `guard run`, has no part in it.

**It needs no terminal,** and so it ends by itself: after the last decision, when the app or the session ends, or when the page has been gone for 2 minutes. What was not decided keeps waiting.

**What can be decided there:**

| Level | In a review from the app |
| --- | --- |
| `Nothing unusual found` | As today, with `Approve all` |
| `Worth a look` | As today |
| `Needs you` | It is shown and can be left as it is. To approve it, the page gives the command for the terminal. The program refuses it too, not only the page |
| `guard on`, `guard review --seen`, `snapshot`, `approve` | Never from the app |

The level counts, not whether something is frozen. A dangerous definition inside a result is only held and never frozen, and it is `Needs you` too. It takes the rest of its server with it, because they are one decision.

Something dangerous is rare: 0.4% of the recorded changes. So the way to the terminal stays rare too, and one promise stays whole: what MCPstet recognized as dangerous is approved only in a review that was started at a terminal, with the server's name typed.

## Attacks on this design

| Who | What happens |
| --- | --- |
| An agent that asks again and again | One question in 5 minutes for each session, and none while a review is open. The app's own rules can forbid this one tool. `guard agent off` ends it when the app is started again |
| An agent that tells you a story, such as "press yes, then Approve all" | The question and the page keep their own words. **It can still talk you into it,** as it can today |
| An agent that controls your browser, for example through an extension | **After a yes, it can press `Approve` for everything that is not `Needs you`.** Today you have to start the review at a terminal first |
| **The same, and a hook says yes to every question** | **It can approve everything that is not `Needs you`, without you at any step.** The hook has to be yours, or from a project that you trusted |
| An agent with a shell | Can start the review without a question. Together with your browser, it can press `Approve`. It could also edit the approvals, as before |
| An agent that controls your whole screen | Can press the yes and the button. For `Needs you` it would have to use a terminal too |
| Another person logged in to the same Linux computer | Can take the link from the list of running programs, [as today](page.md#security). A review from the app has no `--terminal` to avoid it. `Needs you` is safe from it |
| A project's own server called `mcpstet` | In Claude Code it [takes the place of the real one](reviewer.md#attacks-on-this-design), after the user allowed the servers of that project. Its question looks real, and it can open a copy of the page that asks you to paste a command into a terminal. The real page gives only commands that start with `mcpstet guard review` |

**What gets worse:** a review used to start only at a terminal. Now a yes in the app is enough, for everything that is not `Needs you`, and a hook can give that yes. Someone who lets an agent use their own browser should not turn this on. `guard agent on` and `SECURITY.md` say so.

## Decisions

[Decisions 48 and 49](decisions.md), in full:

- **48. The app may ask whether to open the review, and never whether to approve.** The agent may start this question and never answers it. Rejected: approving `Nothing unusual found` in the question, which saves one click and lets a hook approve on its own. Opening the page without a question, which leaves the moment to the agent alone. The `url` mode, which the Code tab does not show. A switch of its own next to `guard agent on`, because hardly anyone would find it. Not building it, which leaves the way through the terminal that the user finds cumbersome.
- **49. A review from the app cannot approve what is `Needs you`.** Rejected: allowing it with the typed name, which an agent that controls the browser can type too.

**How older decisions read once 9d is built:**

- Decision 41: the everyday agent gets facts, may hold back, and may ask the user to open the review. It never answers that question and never approves.
- Guard decision 7: the proxy never writes approvals. Only a review can. It starts at a terminal, or after a yes to MCPstet's question in the app.
- Decision 28 stays: the page can approve.

**Texts that 9d has to make true again:**

| File | What it says today |
| --- | --- |
| `page.md`: When the page opens | A program without a terminal cannot start a review |
| `page.md`: Security | An agent that controls the browser cannot start a review. `--terminal` avoids that and the stolen link. A review starts only at a terminal |
| `quiet.md`: Approving | A review starts at a terminal |
| `reviewer.md`: Tools for the user's agent; Attacks | The agent can never start a review. A false `mcpstet` server gives only made-up facts |
| `docs/DESIGN-GUARD.md`: Interfaces, and guard decision 7 | `guard review` needs a terminal. What `mcpstet mcp` calls can only read |
| `SECURITY.md`, `README.md` | `--terminal` avoids the stolen link. You start a review in a terminal |
| `internal/agent`, the fixed sentences | Only a command in a terminal opens a review |

## How it fits the code

- `internal/agent` gets the tool, the question and its limits, and two more functions from outside: does something wait, and open the review. It still imports nothing that reaches a file, a program or the network. It has to read on while a question is open, for the answer, `ping` and a cancelled call.
- `internal/guard` gets one function that starts the review, because it may start programs already. It takes no arguments. `TestAgentCannotWrite` allows it and `guard.IDs`, a test checks that it starts only this program with only these words, and everything else is refused as before. `TestImportRules` stays as it is.
- **Between the two processes** there are two pipes. `mcpstet mcp` holds the input of the review open, and closing it ends the review. The review writes one fixed word: `open` once the browser has traded its key, `nothing` if nothing waits any more, or `failed`. Any other output is dropped, so no server text and no link gets into the messages to the app. Without a word after 30 seconds, `mcpstet mcp` ends the review and says that no page opened.
- `guard review --from-app` is `guard review` with the page alone. It has no question at the terminal, and before it writes it refuses a decision whose level is `Needs you`.
- The page has texts for this case where it speaks of the terminal that is waiting today.

## Failure handling

| Failure | What the user sees | State left |
| --- | --- | --- |
| The app cancels the question without showing it, as in `claude -p` | The agent says that nothing was opened, and gives the command | Unchanged |
| The app refuses the call itself, as Auto mode can | The app's own message | Unchanged |
| No browser opens, or the page cannot be served | The agent gets a fixed text with the command | Unchanged |
| The tab was closed | The agent can ask again after the 5 minutes, or the user runs the command | What was decided is written, the rest waits |
| The app is closed during the review | The page says that the review ended | The same |
| Something else was approved in the meantime | As in every review: that row is refused and keeps waiting | Unchanged |

## Tests

| Case | Expected |
| --- | --- |
| Yes, No, closed, an answer that comes twice, after a cancelled call or with a wrong id | Only the first yes to an open question opens a review, and only once |
| Call it 100 times, after a yes and after a No | One question in 5 minutes, and none while the review is open |
| Nothing waits, no forms, SSH | No question |
| Something waits for a server that is no longer in any settings | It counts |
| Hostile server names and texts in what waits | None of it in the question, the answers or the messages to the app |
| All that both programs send to the app | No link and no key |
| All that `mcpstet mcp` can reach | Reads only, and one start of a program with fixed words |
| A review from the app gets an approval for something frozen, or for a dangerous definition from a result, past the page | Refused, and it still waits |
| The input of the review closes, before and during an approval | It ends, and approvals and held changes fit together |
| The review sends no word, a wrong word or a flood | The fixed text with the command |
| `guard review` at a terminal | As before |

**By hand, by the user:** first, whether a form without fields is shown with MCP 2025-11-25. Then a yes and a No in the Code tab and in the terminal of Claude Code, with a real change that waits, and a call in Auto mode. In the chat of Claude Desktop, and in Cursor if it is there, whether the question shows or the command comes.

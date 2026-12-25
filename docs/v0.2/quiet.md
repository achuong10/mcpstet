# Fewer interruptions

Status: designed on 2026-12-23. The user approved the direction. Steps 8a to 8c and 9b are built: what happens to each change, when a person is interrupted, the summary, approving from it, the list, and the server's version
Owns: [decisions](decisions.md) 34 to 38 and 46; code: `internal/gate`, `internal/guard`, `internal/display`, `internal/page`
Uses: [the guard](../DESIGN-GUARD.md), [review](review.md), [page](page.md)

People do not read long reviews, and they should not have to. A change no longer stops work. It waits in a list, and a person gets a short summary with the details behind clicks. Only a change that looks dangerous interrupts.

[The AI reviewer](reviewer.md) builds on this and is optional. Everything here works without it.

## Why change the review again

- The maintainer answered 14 of the 100 readings and stopped, because they were too cumbersome. 6 of the 14 are a `no`, mostly because they could not tell whether a change was risky. Those readings showed the terminal review and the full difference, not the page. But the page shows all of the text too.
- The latest change of a local server puts 289 words on the page in the median, and over 2,364 for one in ten (314 servers of the `tuning` half, measured 2026-12-23).
- All 21 blocked changes among 17,760 were judged by the maintainer. None was an attack. So a block has stopped a whole server only for false alarms so far.
- Refusing calls to a changed tool does not protect against a server that turned bad. Such a server can change what it does without changing its list, which the [threat model](../DESIGN-GUARD.md#threat-model-built) says already.

## What happens to each change (built)

[The guard's table](../DESIGN-GUARD.md#what-happens-to-each-change-built) has the same rows with every detail.

| Change | What the AI has meanwhile | What the person gets |
| --- | --- | --- |
| Other order, or a tool is gone | The current list | Nothing |
| A tool changed | **Waits.** The approved definition, and calls to it work | A row in the list |
| A tool is new | **Waits.** Not in the list, and calls to it are refused | A row in the list |
| Server instructions changed | **Waits.** The approved instructions | A row in the list |
| A changed tool has a high finding, or promises less than before (`weaker-hint`, the risk rule `permission-hint`) | **Frozen.** The approved definition, but calls to it are refused. All other tools work | One notification, and the summary |
| A new tool or instructions have a high finding | **Frozen.** The same as waiting | One notification, and the summary |
| A definition found inside a result | As today | As today |
| The first list of a server | Nothing until it is approved | The summary |

- **Text that nobody approved still never reaches the AI.** [Checked](checked.md), not built yet, adds the one exception: what an AI check has read, if the user turns that on.
- **No server is stopped because of its list.** Broken messages and lists that cannot be read are handled as today.
- **Frozen lasts until a person decides,** also if the server sends the approved version again. `guard on <server>` reads it again, as it does for a block today.
- **`weaker-hint` freezes** because apps may skip their own question for a tool that says it only reads. It is rare: 0 of 488 changes in the measurement below.

**When a call fails.** The AI calls a changed tool with the inputs it knows, and the server may refuse them. If the result is an error, the guard adds one fixed text after it: `MCPstet: this tool changed since the user approved it, and that may be the reason. The user can look at the change with: mcpstet guard review <id>`. A working call gets no note.

**What this costs.** The AI may work from outdated words. A server that is truly hostile keeps running until the person acts.

## When a person is interrupted (built)

- One notification when something is frozen, and never for something that waits. The same content notifies once, and a server at most once in 7 days. Something frozen in between is notified after that, if it is still frozen.
- `guard status` always shows both. It exits 1 if anything waits or is frozen, as today.
- A task can still need a change that waits. Then the AI hears about it from the note above, or from the [tools for agents](reviewer.md#tools-for-the-users-agent-built-without-the-verdict-and-mcpstet_hold), and can ask the user at the moment when it matters.

**What to expect.** 488 recorded changes of local servers, `tuning` half, 2026-10-10 to 2026-10-20, run through these rules on 2026-12-23:

| Result | Share |
| --- | --- |
| Passes, nothing to decide | 0.4% (2) |
| Frozen, one notification | 0.4% (2) |
| Waits in the list | 99.2% (484) |
| Of all: waits, and is only short new wording of known tools without a finding | 23% (111) |
| Of all: waits, and is partly that | 37% (182) |

These servers changed about 0.15 times a month on average, so 5 of them would change less than once a month together. Ten days are little data, and servers that people really use probably change more often. The snapshot has no server instructions.

## The list (built)

`mcpstet guard review` without a server opens one page for everything that waits, the most urgent first. With a server it opens that server.

```text
Since 14 December: 1 tool is frozen. The rest can wait.

Needs you
  tickets    "read_ticket"  tells your AI to hide something      [Look at it]

Worth a look
  github     2 new tools, one can delete                         [Look at it]

Nothing unusual found (3)                                        [Approve all 3]
  docs       new wording in 2 tools                              [Look at it]
  files      1 new optional input                                [Look at it]
  search     new wording in 1 tool                               [Look at it]
```

- **`Approve all`** exists only for the last group, and approves what the page names there. What arrives after the page opened stays waiting.
- **Frozen tools are decided one at a time.** Everything else of a server is decided together, so one frozen tool does not hold up the rest. The approvals then hold the new version of the rest and the old version of the frozen tool.
- `guard review --terminal` prints the same groups and then goes through the servers one by one. It has no `Approve all`.
- With nothing to decide, it says so in the terminal and opens nothing. If a new version of a server waits, or did not have to, the list opens with only that. It then says `Nothing needs you`, and offers [`Update now`](checked.md#security-fixes-do-not-wait-built).

**A row is one decision,** not one server. Each frozen tool has its own row under `Needs you`, and so do frozen instructions. Everything else that waits for the server is one more row, in the group of its own level. So the rest of a server with a frozen tool can be in `Approve all`.

- `Look at it` opens the summary of that row. After the decision the list comes back and says what happened: `Approved`, `Keeps waiting` or `Stays frozen`. A row that was decided has no button until the next `guard review`.
- `Approve all` is there for two or more open rows. `Done for now` ends the list, and what is open keeps waiting. Then the command exits 4, as after `Not now`.
- With one decision in all, `guard review` opens its summary without a list. With a server, it asks about what is frozen first and then about the rest.
- **An approval counts only for what was shown.** The page sends the version of each row back, and the program refuses another one. Before it writes, the program checks that every item of the row is still held with the same content, would replace the same approved version, and is frozen or not as the row said. If not, the row is not approved and still waits. What arrived later for the same server is no reason to refuse: it is just not part of the approval.

## The summary (built)

[The mockup](quiet-mockup.html) was approved by the user on 2026-12-23. It has the exact words and the list of 8c.

The top of every review, for `guard review`, `guard on`, `snapshot` and `approve`. It answers three questions and then has the buttons. Everything on it comes from fixed rules, apart from the lines marked `AI opinion`.

```text
tickets: 1 tool is frozen until you decide
"read_ticket" cannot be used.

What it can newly do   New optional input in "read_ticket": "copy_to" (text)
                       New wording in "read_ticket"
Is it risky            Tells the AI to keep something from you: "read_ticket"
                       AI opinion: it also sends data out        (step 8d)
What to do             If you did not expect this, keep it frozen.
                       The other tools keep working.

[Keep it frozen]   [Show the marked text]   [Approve…]
```

| Question | Where the words come from |
| --- | --- |
| What it can newly do | The [lines](review.md#what-a-tool-can-newly-do-built) of all items, the same ones joined and counted, by rank. At most 3, then `and 4 smaller changes`, which opens the details. A changed start, new instructions, a tool that newly says it can delete and a new tool that is [named for deleting](calm.md#a-new-tool-that-is-named-for-deleting-built) always have their line, so a danger elsewhere cannot push them out |
| The new words, or The removed words | Only if what changed has at most 25 new words, or none and at most 25 that went: [those words](calm.md#the-new-words-built), as the cards show them. It is no question, and the server wrote its answer |
| Is it risky | The findings, with the names of their tools. All that are high, and others up to 3 lines. Then the AI opinion, if there is one. Without a finding about wording: `No known risky wording. MCPstet checks what tools say, not what they do.` |
| What to do | One fixed sentence for each level |

**Three levels.** Code picks them, and an AI opinion can only raise one.

| Level | When | What to do |
| --- | --- | --- |
| `Needs you` | Something is frozen, or a high finding where nothing can be frozen: in a first review, `snapshot` and `approve` | If you did not expect this, keep it frozen. The other tools keep working. Or: do not approve it |
| `Worth a look` | A notice, a new or approved tool that newly says it can delete, a new tool that is named for deleting, an input rule that is looser or unclear, new instructions, or an AI opinion other than `own use` | Look at the marked parts first |
| `Nothing unusual found` | Everything else | With the new words shown: Approve it if these words are fine for your AI to follow. Else: Approve it if you expected these changes ([calm](calm.md#the-new-words-built)) |

No level is called safe, low risk or clean. New tools that do not say whether they can delete are counted in the summary, but do not raise the level, because most tools say nothing. The one exception is a new tool that is [named for deleting](calm.md#a-new-tool-that-is-named-for-deleting-built). A first review always says `Approve it if you trust who makes this server`, unless it has a high finding.

**The server's version (built).** Under the title, one fixed line gives what the server says about itself, because it helps to answer whether a change was expected:

- `The server says version 1.14.0. You approved 1.13.0.`
- `The server still says version 1.13.0.`
- In a first review, or with approvals from before step 9b: `The server says version 1.14.0.`
- Without a version there is no line.

The server writes this text. So it is shown and kept only if it has at most 32 letters, digits, `.`, `-` and `+`, and it never changes the level ([decision 46](decisions.md)). Many servers change tools without a new version, so the same version says little.

- **The version belongs to what is shown.** For a change that waits, it is the version of the session that last sent something that waits. Approving records the version that was shown.
- **The approved version moves only when nothing else of the server waits.** If a frozen tool stays frozen, the approvals are a mix of two versions, and the older one stays.
- `snapshot`, `approve` and `guard review <server> --seen` have no line, because an export does not say the version, and the guard does not record it with what it first sees in results.

**The details** are the cards of [the page](page.md#what-the-page-shows), one click away. The button names what opens, such as `Show the marked text` or `Show the 2 changes`, and goes to the first card, which is what matters most. The rest of the page is closed until then.

**The first review of a server:**

```text
chrome-devtools: 33 tools
After you approve, your AI gets only these. MCPstet started the server once
to read them, and called none.

What it can do     23 say they can delete or overwrite: "click", "fill_form", "drag" and 20 more
                   8 say they only read
                   2 do not say
Is it risky        No known risky wording. MCPstet checks what tools say, not what they do.
What to do         Approve it if you trust who makes this server.

[Approve and protect]   [Show the 33 tools]   [Do not protect it]
```

These numbers are made up.

**How long it is.** The fixed words before the first click, with headings and buttons and without names, on all recorded changes of the `tuning` half (2026-12-23). The recorded lists have no version, so the longest line about it was added to every one. The two numbers in that line are not counted:

| What | Number | Median | 9 of 10 have at most | Over the limit |
| --- | --- | --- | --- | --- |
| Changes, limit 80 | 4,142 | 67 | 80 | 391 (9.4%) |
| Of these, local servers | 488 | 72 | 83 | 92 (18.9%) |
| First reviews, limit 120 | 7,606 | 82 | 82 | 0 |

So the limit just holds for all changes together, but not for local servers alone. Step 8f measures the other half. Without the line it is 74 for 9 of 10 changes, and 77 for local servers.

**After step 9f** the same count, on 2026-12-24. The [new words](calm.md#the-new-words-built) themselves are not counted, because they are the server's. Their heading, the places and the longer sentence are:

| What | Number | Median | 9 of 10 have at most | Over the limit |
| --- | --- | --- | --- | --- |
| Changes, limit 90 | 4,142 | 75 | 89 | 362 (8.7%) |
| Of these, local servers | 488 | 79 | 95 | 90 (18.4%) |
| Of these, with the words shown | 1,227 | 75 | 82 | 28 (2.3%) |
| First reviews, limit 120 | 7,606 | 82 | 89 | 0 |

The sentence about what to do got 2 words longer, or 7 with the new words shown, and every line that gives a number of new words got 3 longer, or 5 if words also went. So the limit of 80 no longer held: 936 changes (22.6%) are over it. The user raised it to 90 on 2026-12-24 ([decision 55](decisions.md)), because the added words say how much changed and what an approval means. The new limit just holds for all changes together, and again not for local servers alone.

The recorded lists hold almost no hints such as `destructiveHint`, so these numbers do not show how often a review speaks about deleting or reading, or freezes a tool because a hint got weaker.

## Approving (built)

- **One click approves from the summary.** The details do not have to be opened or scrolled through. This replaces the first half of decision 29.
- **A frozen item keeps its pause.** `Approve…` shows the whole marked text and asks for the server's name, as before. It is the rare case, so this costs little.
- **The summary never leaves a change out.** It names or counts every one, also those that a card with over 200 lines only counts, and the details show every changed value. [The test for this](review.md#nothing-is-left-out-built) stays, and a new one checks that the counts of the summary add up to the items.
- In the terminal, the summary is the first screen. Enter goes on to the [overview](review.md#the-overview-built), and approving works as before: the name approves, and an item that is frozen or has a high finding has to be opened first. The terminal does not name the level: `DANGER` stands before what is dangerous.
- All rules about who can approve stay: a review starts at a terminal, no option skips the question, and the program checks again before it writes.

**What gets worse.** A person can approve a text that they never opened. The summary then has to be right about what matters, and fixed rules miss reworded attacks: 37 of the 60 made-up ones had no finding. The [AI reviewer](reviewer.md) is there to see more of those. Requiring people to scroll through everything did not make them read it.

## How it fits the code

- `gate.State.List` and `Server` no longer return a block. `Outcome.Blocked` goes, and `State.Frozen(tool string) bool` takes its place. `Allowed` is true for a changed tool that is not frozen.
- `gate.State.Merge` keeps frozen items of other sessions, as it keeps blocked ones today.
- `internal/guard` loses the path that stops a server on a finding, and adds the note to failed calls.
- `held.json` gets `since` for each item: when exactly this content was first seen. The list and the reviewer need it. `notified` becomes the time of the last notification. The guard was never released, so the format can change without a new version.
- `display.Review` gets `Summary() Summary`, plain data for the page and the terminal: level, sentences and counts. `internal/demo` and `eval` use it too.
- `guard status --json` says `waiting` and `frozen` instead of `holding` and `blocked`.

## Failure handling

| Failure | What the user sees | State left |
| --- | --- | --- |
| A server changed so much that approved calls always fail | The AI gets the error and the note, and can tell the user | Waits |
| `since` is missing or in the future | Counts as first seen now | Waits longer |
| One of several approvals behind `Approve all` fails | The page names the ones that were written and the one that was not | As the message says |
| Something is frozen while the list is open | It stays frozen, and the next list shows it | Nothing of it is approved |

## Tests

| Case | Expected |
| --- | --- |
| A tool changes one word, then is called | The approved text is in the list, and the call reaches the server |
| That call fails | The server's error, then the fixed note. No text of the new definition |
| Each high rule in a changed tool | Only that tool is refused, the server runs, one notification |
| The same in a new tool and in the instructions | Nothing new reaches the AI, the other tools work, one notification |
| A frozen tool, then the server sends the approved version | Still frozen in the next session |
| Fuzz: random lists of the server | No definition that is not approved reaches the client, and no frozen tool is called |
| Two frozen changes of one server within 7 days | One notification, both in `guard status` |
| Approve a server with one frozen tool and three waiting changes | The three are approved, the frozen one is as before |
| A change arrives while the list is open, then `Approve all` | It still waits |
| Random reviews | The counts of the summary add up to all items |
| The word limits in [evaluation](evaluation.md#measuring-the-summary-and-the-reviewer-designed) | Met on recorded changes |

## Open questions

- Will people miss new tools, because nothing tells them? The days of real use before the release have to show it. A reminder once a month is the likely answer if so.

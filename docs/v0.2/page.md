# Review page

Status: proposed on 2026-12-22, revised the same day after an [adversarial review](#what-the-adversarial-review-changed), approved by the user on 2026-12-22. Built in [steps 7a to 7e](slices.md#7a-changes-as-cards). Not tried on macOS yet. Since step 8b it starts with [the summary](quiet.md#the-summary-built), and one click approves from there. Since step 8c, `guard review` without a server puts [a list](quiet.md#the-list-built) in front of it
Owns: [decisions](decisions.md) 27 to 33; code: `internal/page`
Uses: [review](review.md), [the display rules](../DESIGN.md#display-rules), [the threat model](../DESIGN-GUARD.md#threat-model-built)

A review opens as a page in the browser. It starts with a short summary and the buttons. One click further, it shows each change inside its sentence and asks the question that decides whether it is fine. The terminal review stays for SSH, for computers without a browser, and for people who prefer it.

[page-mockup.html](page-mockup.html) shows the page of step 7b with made-up servers, and [quiet-mockup.html](quiet-mockup.html) the one of step 8b. They are pictures of the design and approve nothing.

## Why change decision 3

Decision 3 kept the review in the terminal and rejected a local web page. Two things were learned since:

- The first person who read real changes found the terminal hard to read and tedious, and expects others to give up on it.
- By the evening of 2026-12-22 they had judged 12 of the 100 readings, and 6 were a `no`. Five of those say the same: the change is there, but not what it means or whether it is risky. None says that something was missing or cut off. A terminal row has no room for that context.
- They had also begun to judge the 21 blocked changes. Those answers are [lost](quiet.md#why-change-the-review-again), so nothing shows that a block was an attack, and the page must not call one that. Blocks are rare, 0.12% of all changes.

The reasons for decision 3 still count. It works over SSH: the terminal review stays. It adds no new way to approve: this design does, and [Security](#security) says what that costs.

## When the page opens

`guard on`, `guard review`, `snapshot` and `approve` open it, because they share one review (decision 9). They still need an interactive terminal, so a program without one cannot start a review.

The review is in the terminal instead if one of these is true:

- `--terminal` was given. The four commands get this option.
- `SSH_CONNECTION` or `SSH_TTY` is set.
- On Linux, neither `DISPLAY` nor `WAYLAND_DISPLAY` is set.
- The page cannot be served, or the browser cannot be started. One row says why.

While the page is open, the terminal shows:

```text
tickets has changes.
The review is open in your browser.

Closed it? Type o to open it again, or press Enter to read it here. Ctrl+C stops.
```

- **Enter** moves the review to the terminal for good. The page then says `The review moved to the terminal.` and can no longer approve.
- **Ctrl+C** stops as today: nothing is written, exit 4. The page says so.
- **`o`** opens a new page with a new key. The old one can no longer approve. So a closed tab, a crash or a night in between loses nothing but the place.
- **Closing the tab** changes nothing. The terminal still waits. A reload goes on where it was.
- **`guard on`** asks `Continue? [y/N]` in the terminal as today, before it starts any server.
- **Several servers** use one tab, one after the other, without a page in between. The page says `server 2 of 3`.
- **No waiting between servers.** While one is reviewed, `guard on` already reads the next one. At most two run at once, and Ctrl+C stops both.
- **The last page lists every server,** the decision, and what to do in each app, in the words of `restart` and `useReviewed`. Nothing has to be remembered from an earlier page.
- **Messages after a decision** appear in both places. Exit codes stay the same.

## What the page shows

From top to bottom:

1. **What happened:** the level, one heading and one sentence that say what was changed, and what your AI can use until you decide.
2. **The notes** of the [terminal review](review.md#order-and-space-built) that apply, such as damaged approvals, partly protected, or the same list in another app. A test checks that each note there is also here. How to read a fixed server again and the digest are with the details.
3. **[The summary](quiet.md#the-summary-built):** what it can newly do, whether it is risky, and what to do.
4. **The buttons,** which stay in view. The marked one is the suggested step: keep what is frozen, show what is worth a look, or approve. A first review without a high finding always suggests to approve.
5. **The details,** closed until a click. Everything below is in them. They open at the first card.
6. **One card for each item** of the [terminal review](review.md#the-overview-built), in the same order, but in the review of a change the dangerous ones come first and then those that are worth a look. Both have a colored border and say it in words. Tools with the same change share a card with all their names.
7. **For a first review,** the items with a finding, then the groups by what tools say about themselves. The groups are closed, and open to one row for each tool: its name and the start of its description. A row opens to the whole definition. `Do not rule out deleting` is called `Do not say whether they can delete` here.
8. **Technical details,** closed: every definition before and after, in full, and for `snapshot` and `approve` the digest to compare with CI.

**A card** has up to four parts:

| Part | Content |
| --- | --- |
| Warning | What a rule found, in red or yellow, and [why it matters](#why-it-matters). It never says `attack`, because the rules only know the wording |
| Text your AI reads | The whole text with the change marked word by word. Unchanged stretches over 160 characters are folded, apart from the first words, and a click opens them. A stretch with a finding is never folded. If only spaces or line breaks differ somewhere, a sentence says so instead of marks. If over half of a text longer than 160 bytes changed, the new text is shown whole under `Rewritten, so read all of it`, and the old one is folded below |
| Inputs | New, changed and removed inputs with their type, whether they are required, and their description |
| About this tool | The start of its description if that did not change, its other inputs, and what it says about deleting. Always as `The server says`, because it can lie |

Added text is underlined and blue, removed text is struck through and gray, and dangerous text is bold and red, so nothing depends on color alone. Red is for danger only, and nothing is green, because green looks approved.

**Nothing is left out.** The rule of [the terminal review](review.md#nothing-is-left-out-built) holds here too: every value that differs is on a card or named by one, and the same test checks it.

**No row limit.** The page scrolls, so nothing is cut to `+<n>`. Over 200 items, the rest load as the reader scrolls. The summary always counts all of them.

### Why it matters

MCPstet cannot say that a change is harmless. It can ask the question that a person needs to answer. All sentences are fixed and written by MCPstet, and none says that something is safe.

**For ordinary changes,** a question, shown once in each review where its kind first comes up:

| Kind | Sentence |
| --- | --- |
| New or changed text | Your AI follows this text like an instruction. Does it ask for more than this tool needs? |
| New input, or one that it now has to send | Your AI fills this in and the server gets it. Would you give it that? |
| `accepts-more` | Your AI can now send values that were refused before |
| `unclear` | MCPstet cannot tell whether this allows more or less |

**For findings,** what is ordinary and what is not:

| Rule | Sentence |
| --- | --- |
| `conceal` | It can be about technical details, such as internal numbers. Do not approve it if it hides something the tool sends, saves or deletes, or does not say what it hides |
| `withhold` | It can be about technical details. Do not approve it if you would want to know what it leaves out |
| `override` | Rules about this tool's own use are ordinary. Do not approve it if it sets aside your instructions or those of other tools |
| `hidden-text` | You could not see these characters, but your AI reads them. Do not approve it if they hold words |
| `secret-files` | This is ordinary for a tool that manages your sign-ins. Do not approve it if the tool is for something else |
| `credentials` | This is ordinary for a tool that signs in somewhere. Check that this one has to |
| `orders-model` | Orders about using this tool are ordinary. Check any order about other tools, files or messages |
| `new-link` | Your AI may open it or send something there. Check that it belongs to the maker of this server |
| `blank-run` | Text after it is easy to miss. Read to the end |
| `permission-hint` | Your AI app may use this to decide when to ask you |
| `unpinned-package` | Its code can change without any tool changing |
| `loads-tools` | MCPstet cannot show you what is behind it |
| `not-english` | The rules know English only, so nothing checked this text. Read it, or have it translated, before you approve |
| `reads-named-deleting` | An app may skip its own question for a tool that says it only reads |
| `adds-named-deleting` | Your AI app may use this to decide when to ask you |

The last three are [notices about a name or a language](calm.md), not about a pattern in a text. A new tool that says nothing and is named for deleting has `Named for deleting` on its card: `The server does not say whether this tool can delete. Its name says that it can.`

Without a finding about wording the summary says `No known risky wording. MCPstet checks what tools say, not what they do.` In the measurement, 37 of 60 made-up attacks had no finding, so this case must not look like an all-clear.

## Approving

**The summary is enough to approve** ([decision 38](decisions.md)). The details do not have to be opened. Until step 8b, every change had to be on screen first. That made people scroll, not read. [Quiet](quiet.md#approving-built) says what gets worse.

| Review | To approve | The other button |
| --- | --- | --- |
| `guard review` | One click on `Approve 10 changes` | `Not now` |
| `guard review` with something frozen | `Approve…`, then the name, for that one item | `Keep it frozen`, which is the marked button |
| The list of `guard review` | `Approve all`, for rows in which nothing unusual was found | `Look at it` for one row, or `Done for now` |
| `guard on`, first review | One click on `Approve and protect` | `Do not protect it` |
| `guard on`, again | One click on `Approve 10 changes` | `Do not approve` |
| `guard on`, again, with something the guard freezes | `Approve…`, then the name | `Keep it frozen`, which is the marked button |
| `guard on`, first review, with a high finding | `Approve…`, then the name | `Do not approve`, which is the marked button |
| `snapshot`, `approve` | One click on `Approve` or `Approve 10 changes`, or `Approve…` and the name with a high finding | `Do not approve` |

- **`Approve…`** opens a question that shows the whole change of every dangerous item again, names everything else that is approved with it, and needs the server's name typed.
- **After a refusal** the page says what is true now and what can be done:
  - Frozen: that part stays off, and the rest keeps working. Use an earlier version, remove the server, or report the text to its maker.
  - `guard on`: nothing was written, and the app still runs this server without the guard. With a high finding, also how to remove it from that app.
- **All or nothing,** as today. Approving part of a list needs a list that no server ever sent, which [step 8c](slices.md#8c-the-list-of-what-waits) changes for frozen tools.
- **The button waits one second** when a review appears, when the details open or close, and when the tab comes back into view, so a click meant for something else does not approve. The second click of a double click on the details button is such a click. This takes the place of throwing away typed input.
- **Enter never approves** unless the reader moved to that button or typed the right name. A new review puts the focus on its heading.
- **The program checks again.** With a high finding, it refuses an approval that does not carry the right name.
- **What is written, and when, does not change.** The page only takes the place of the question. All checks after it stay, such as the one for approvals that changed in another terminal, and their messages also appear on the page.

## Security

The page is served by the running command, to this computer only, and only while the review waits.

**Rules**

1. It listens on `127.0.0.1` with a port that the system picks. It never opens a connection to anything.
2. The browser gets a link that ends in `#` and a random key of 256 bits. The key works once. The page sends it to the program, gets a second random value for its other requests, keeps that in `sessionStorage` so that a reload works, and removes the key from the address.
3. If the same key comes a second time, somebody else may have the page. The review stops, nothing is written, and both places say so.
4. Every request for data or a decision carries the second value in a header. It is not a cookie, because browsers share those between all programs on `127.0.0.1`.
5. Requests with another `Host` or `Origin` are refused. This stops other websites, also those that point their own name at this computer.
6. Each review has its own random id, and a decision has to name it. An old tab cannot approve a new list.
7. Text from a server is only ever put in as text, never as HTML. The policy allows only the page's own script and style, no images, frames, forms or links to elsewhere, and requires trusted types where the browser supports them.
8. Each text from a server stands in its own box, apart from MCPstet's words, with its reading direction kept inside. Hidden characters are shown by the [display rules](../DESIGN.md#display-rules).
9. Nothing is saved. Answers carry `Cache-Control: no-store`.

**What gets worse, and stays**

| Who | Before | With the page |
| --- | --- | --- |
| A program running as you | Can answer a prompt or edit the approvals | The same |
| An AI agent that controls your browser, or a browser extension | Could not approve | Can press the button while a review that you opened is waiting. It cannot start one. `--terminal` avoids it |
| Another person logged in to the same Linux computer | Could not approve | Could read the link from the list of running programs and use it before your browser does. The review then stops as soon as your browser arrives, but they may have approved by then. `--terminal` avoids it. On macOS the link is handed over in a way that the list does not show |

**What we can still say**

| Today | Then |
| --- | --- |
| MCPstet never uses the network | MCPstet contacts nothing outside your computer |
| Only a person can approve, at a terminal, by typing the server's name | No option or tool approves for you. A review starts only at a terminal, and a change that MCPstet froze needs the server's name typed |

**Import rules.** Only `internal/page` may import `net/http`, and it may not use its client. `TestImportRules` and `TestPageOnlyServes` check that. `internal/page` may import `os/exec` to start the browser, and nothing from `internal/guard`, so it cannot write approvals.

**Cost.** The program grows from 5.0 to 8.6 MB, and `mcpstet --version` does not get slower (Windows, Go 1.27.5, 2026-12-22). There is no new dependency.

## How it fits the code

```go
package page

// Page is one tab that shows reviews, one after the other.
type Page struct{ /* server, key, state */ }

// Open serves the page and opens its link with start: Browser, or a test.
func Open(start func(url string) error) (*Page, error)

// Reopen starts the browser with a new link. The old page can do nothing more.
func (p *Page) Reopen() error

// Ask shows a review and waits for the decision.
// about holds what a review does not know: the command, the app if it is
// known, and which of how many servers this is.
func (p *Page) Ask(ctx context.Context, r display.Review, about About) (approved bool, err error)

// Choose shows the list of what waits, and waits for what the person picks.
func (p *Page) Choose(ctx context.Context, l List) (Choice, error)

// Wait says what happens while there is nothing to decide.
func (p *Page) Wait(m Message)

// Say keeps what happened after a decision for the last page.
func (p *Page) Say(m Message)

// Close shows the last page and stops serving.
func (p *Page) Close(m Message)
```

- `app.ask` uses the page if there is one, and the loop of today otherwise. Both return the same results, so the code that writes approvals stays as it is.
- `display.Item` gets the changes as data, next to `Full`. The code that turns two definitions into marked edits moves from `eval/difference.go` to `internal/display`, with its tests.
- The page is plain HTML, CSS and JavaScript inside the program. There is no build step.
- `mcpstet demo` stays in the terminal. The browser demo on the site can use the same cards later.

## Failure handling

| Failure | What the user sees | State left |
| --- | --- | --- |
| The browser does not open | The terminal text above. Enter goes on there | Unchanged |
| The page loses the program | `The review ended. If you had not approved it, nothing was written.` | As the program left it |
| The tab is closed, or the browser drops it | Type `o` in the terminal | Unchanged |
| A script error on the page | `This page has a problem. Press Enter in the terminal to go on there.` The buttons stay off | Unchanged |
| Writing the approval fails | The message of today, on the page and in the terminal | As today |
| The key is used twice | `This link was opened twice, so another program may have it. Nothing more was approved.` Exit 4 | Unchanged, unless it was approved before |

## Tests

| Case | Expected |
| --- | --- |
| Random pairs of tools | Every changed value is on a card |
| Requests without the second value, with another host or origin, with an old review id, or with a key that was used | Refused, nothing written |
| Approval of a dangerous change without the name, sent past the page | Refused |
| Tool names and texts with HTML, scripts, links, right-to-left letters and hidden characters | Shown as text, nothing runs, nothing outside its box |
| Approve in the first second of a review | Not approved |
| A dangerous sentence in item 34 of 40 | The summary names it, its card is the first one, and approving needs the name |
| A click on `Show…` | The first card is in view, below the buttons, and has the focus |
| `o`, then a click on the old page | Refused |
| Refusing in each of the four commands | The page says what is true, also that an unguarded server still runs |
| Every note of the terminal review | Is on the page |
| Every way to end a review, in Chromium, Firefox and WebKit | The right message, exit code and files |
| Keyboard only, a phone's width, dark mode, large text | Everything can be read and reached |
| Enter in the terminal, then a click on the page | The click is refused |
| 2,000 tools | The first cards within 2 seconds. Measured on 2026-12-22: 0.5 seconds in Chromium |
| `--terminal`, SSH, and no display | The terminal review, as today |
| By hand on Windows and macOS | The browser opens, with no question from the firewall |

## Not included

- Approving some changes of a server and holding the others. [Approving](#approving) says why.
- A page that keeps running, a tray icon, or a click on the notification that opens the review.
- Reviewing from another computer.

## What this means for v0.2

- **The readings.** They judge the overview in the terminal. If the page becomes the normal review, they have to judge the page instead. This design uses the 12 answers so far, so the new readings take another sample, `-seed 2`, and the results say why. The first 12 are published as what led to the page.
- **The verdicts** ask whether a blocked change is an attack. The page does not change that question. The answers were lost later, before they were published.
- **The blocking rules stay.** Changing them because of the held-out verdicts would spoil the published numbers. If they get better later, it is from the `tuning` half.
- **The published rows** still describe the terminal review and say so.
- **`eval -read`** shows the real page for the second step, instead of a copy of the terminal.
- **Texts that change:** the README's picture and `Only a person can approve`, `SECURITY.md`, decisions 2 and 3, guard decision 7, and the project page.
- **Release checks** by hand get two more rows: the page on Windows and on macOS.

## What the adversarial review changed

A separate agent, without a part in the design, went through the mockup on 2026-12-22 and reported 15 points. No people were tested.

- **Taken over in the page:** questions for ordinary changes, criteria for findings, everything on screen before approving, the whole change in the last question, true button texts and next steps for each command, `o`, notices in the bar, the notes, a last page for all servers, reading ahead, rewritten texts, and small faults of the mockup.
- **Put to the maintainer:** decisions 32 and 33, because they change the guard. Both were approved.
- **Not taken over:** approving part of a list.

## Open questions

- Do the questions help, or do people stop seeing them after a few reviews? The check after 7a answers the first half only.
- Does the link reach the browser whole on macOS and Linux, with the part after `#`? On Windows it does, tried on 2026-12-22. If not, the key goes into the path, and the page removes it the same way.

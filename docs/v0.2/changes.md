# Changes

Each line records one approved change. Lines are never rewritten; a correction is a new line.

- Change 1, 2026-12-22: initial design, approved by the user on 2026-12-22, including the decisions marked as assumed.
- Change 2, 2026-12-22: `apps` reads the settings of Claude Desktop on Windows from `%LOCALAPPDATA%\Claude-Data` first and skips folders that the app left. Found by step 2a. Approved by the user on 2026-12-22.
- Change 3, 2026-12-22: small gaps in internal types or wording that a build step finds are settled in that step, closest to this design, and recorded here. Anything that changes behavior, safety, data or a promise to users is still asked first. Approved by the user on 2026-12-22.
- Change 4, 2026-12-22: `ability.Line` gets `Names`, `Lead` and `Rest`, so that a screen can escape and cut the untrusted parts on their own and fill a row with earlier words. Approved by the user on 2026-12-22.
- Change 5, 2026-12-22: small gaps settled while building 1a, under change 3:
  - A missing value in a difference is written `none`, and a schema as the value of `additionalProperties` as `a schema`. An input inside another one is named `a.b`, and the items of a list `a[]`.
  - A change where the new value is not valid either, by the same test as in condition 5, is `unclear`, not looser or stricter.
  - An `enum` is valid if it has at least one value and no value twice. `1` and `1.0` are the same value.
  - Condition 4 also holds for a `$schema` inside the schema that changed or above it.
  - A text change that only moves blanks says `only blank text changed`.
  - `required` for a property that is new is said in its `new-input` line, without `must-send`.
- Change 6, 2026-12-22: small gaps settled while building 1b, under change 3:
  - `Item` keeps the names of its tools as they came from the server in `Names`, and what a new tool says about itself in `Hint`. `Title` holds only MCPstet's own name for an item, so escaping happens in one place. `Review` gets `Color`.
  - An item shows its findings before its lines, as in the examples. Findings of one tool with the same meaning are one line that ends in `in <n> places`.
  - The heading leaves out counts of zero. Without items above the groups it says `All <n> tools:`.
  - A name with right-to-left letters is counted in `+<n>` in a row with several names. `list` shows it.
  - `+<n>` after an excerpt counts the blank right before it too, as in the example with `+14`.
  - The last column of the terminal stays empty, because some consoles start a new row once it is used.
  - A first review whose export lacks the server's answer keeps the note of today: `Instructions: not in the export, so they will not be checked`.
  - `all` has a last stop too, or the overview would push the end off the screen. A stop with more items after it says `Press Enter to go on.`
  - At a page prompt, Enter and `more` go on. Anything else goes back to the question and does not count as opened.
  - After `list` comes the question without the overview, which would push the names off the screen.
  - With several unopened dangerous items the refusal says `Open [1] [5] first. They have dangerous findings.`
- Change 7, 2026-12-22: small gaps settled while building 1c, under change 3:
  - The note for a blocked server names the server: `mcpstet guard on <server>`. Without a name, `guard on` leaves out servers that are protected already, so the designed text led to `Nothing to do`.
  - The heading counts tools from results on their own: `tickets: 2 the same; 1 changed, 1 new in its results`.
  - In `guard on`, a changed tool that loads others gets its notice also if it did so before. One that did not change is no item, so only the note `Partly protected` names it.
  - `Note` gets `Tools`, and `Item` gets `Via` and `Behind`, so that names from a server are quoted and cut in one place.
  - How the server starts shows the command as the settings have it, with references such as `${KEY}` as they are. In full it says which environment variables are gone, new or have another value, never the value.
  - What a review can hold is one type, `display.Subject`. `internal/demo` can use it without `internal/guard`.
  - The blank rows of an overview are also left out if the tallest title would not fit else.

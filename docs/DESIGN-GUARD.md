# MCPstet guard | Design for local protection

Status: build steps 1 to 3 are built and not released. Step 4 is designed
Code: `cmd/mcpstet/guard.go`, `cmd/mcpstet/review.go`, `internal/gate`, `internal/guard`, `internal/clients`, `internal/risk`, `internal/jsonedit`, `internal/files`

An MCP server can change what it tells your AI agent after you approved it. MCPstet v0.1 catches that in a repository's CI. The guard catches it on your own machine, while you work: it sits between the AI client and each local server, lets approved tools work, and keeps new and changed text away from the AI until you review it. You never save or handle an export file.

Sections marked `(built)` still describe the parts that belong to [build step](#build-order) 4: app screens and `screens.json`. Those are not built.

It does not prove that a server is safe, watch what a server does when a tool runs, or protect servers it is not placed in front of.

It is the first of three possible layers. A Code Mode layer and MCP Apps support may follow, and [Layers on top](#layers-on-top) says when. The guard is useful without them.

## Why build it

Checked 2026-12-20 from each project's README or docs. Nothing was installed or compared side by side.

| Tool | What it already does | What the guard does differently |
| --- | --- | --- |
| [MCPProxy](https://github.com/smart-mcp-proxy/mcpproxy-go) (Go, MIT, 464 stars) | Quarantine, scanning, held changes, instructions review, web UI, tray app. The closest match to the full idea | Nothing to run in the background and no servers to move into a gateway. MCPProxy's default mode accepts changes that pass its scan, and an MCP client with admin access can approve tools. Here only a person can |
| [mcp-pin](https://github.com/GautamTalksDev/mcp-pin) (Node, MIT, 4 stars) | The closest match to this design: wraps servers in place across nine clients, blocks changes, labels risks, locks package versions | It pins whatever it sees first. The guard asks for a review first. It blocks the whole session on any change. The guard holds only the changed tools. No Node needed |
| [mcp-context-protector](https://github.com/trailofbits/mcp-context-protector) (Python, 228 stars) | Pinning, approval, response scanning | Archived by its owner |
| [agent-scan](https://github.com/snyk/agent-scan) (Snyk, 3,371 stars) | Finds and scans servers and skills | Needs a Snyk token and sends tool descriptions to Snyk's API. The guard sends nothing anywhere |
| Visual Studio 18.7 and later | Built-in check when a server starts, according to mcp-pin's README | Covers Visual Studio only |

At least five more proxies with pinning appeared on GitHub between September and December 2026. **Pinning is no longer a feature that sets a tool apart.** The guard has to win on three things: the review is the clearest, setup is one command, and only a person can approve. If a trial shows it does not, recommending mcp-pin or MCPProxy is the better outcome.

## Assumptions

- Claude Code is the first client. The one local server the maintainer added themself, Shopify's, is in a project's `.mcp.json`, so those files are covered from the start.
- Servers that run as local commands (stdio) come first. Remote servers often sign in through the client, and a local wrapper would break that sign-in.
- The person who runs `guard on` already trusts these servers enough to have configured them. The guard starts them once more to read their tools.
- The user's home folder is not redirected for packaged Windows apps. `%APPDATA%` is: [files a packaged app creates there are private to it](https://learn.microsoft.com/en-us/windows/msix/desktop/desktop-to-uwp-behind-the-scenes), so a review in a normal terminal would not see them.

## Setup and daily use (built)

```sh
mcpstet guard on        # find local servers, review each one, put the guard in front
mcpstet guard status    # what is protected, what is waiting, what is not covered
mcpstet guard review    # show held changes and approve them
mcpstet guard off       # take the guard out again
```

**First time.** `guard on` lists the servers it found and the command each one runs, says it will start them to read their tools, and asks to continue. For each server it shows the findings and the tool list on the existing review screen. The user types the server name to approve. The guard then goes in front of that server, and the command ends by saying what each app needs to use it: `/mcp` or a restart.

**Normally.** Nothing visible happens.

**When a server changes a tool.** Nothing interrupts. The tool stays in the agent's list as it was approved, and calls to it work. The change waits until the user looks at it with `guard status` and `guard review`. If a call to such a tool fails, the agent gets the server's error and a note that the tool changed. New tools wait too, and cannot be called. The review shows the changed words. After the approval, an open session tells the app to read the list again. Until an app was seen to do that, the review also says how to reconnect.

**When a change looks dangerous.** That tool is frozen: calls to it are refused, with a text that names the review command, until a person has reviewed the change. The server keeps running, and its other tools work. A desktop notification says `MCPstet froze 1 change from tickets that can be dangerous. The rest keeps working. Run: mcpstet guard review tickets`.

## What happens to each change (built)

A change **waits**, or is **frozen** if it looks dangerous. Both are held until a review. Why it works like this is in [quiet](v0.2/quiet.md). [Checked](v0.2/checked.md), not built yet, lets an AI check decide about what waits.

| Change | Result |
| --- | --- |
| Tools in another order, or JSON keys in another order | Accepted. Fingerprints already ignore both |
| A tool is gone | Accepted. Its approval is kept, so the identical tool may return |
| A tool is new | **Waits:** left out of the list, and calls to it are refused |
| Any field of a tool changed | **Waits:** the list shows the approved definition, and calls to it work |
| Server instructions are new, changed or gone | **Waits:** the client gets the approved instructions, or none if none were approved |
| A tool definition [found inside a result](#tools-behind-other-tools-built) changed, or has a high finding | **Held:** taken out of the result, and calls that would run it are refused |
| An [app screen](#app-screens-designed) is new or changed | **Held:** the client cannot load the screen. The tool itself still works |
| A changed tool has a [high finding](#risk-rules-built) or `permission-hint` | **Frozen:** the list shows the approved definition, and calls to it are refused |
| A new tool, or new or changed instructions, have a high finding | **Frozen:** the same as waiting, and a notification |
| The tool list cannot be read under the [input rules](DESIGN.md#input-and-comparison-rules) | The client gets an error instead of the list. Tools already approved can still be called |

The proxy never writes an approval. Accepted changes need no new snapshot, because the approved one already matches them. This replaces the idea of an automatic new snapshot: there is no case where one is needed.

An item stops being held when the server sends the approved version again, or for a definition found inside a result, the recorded one. Something frozen is different: only `guard review` or `guard on` ends that, whatever the server sends, also in another open session. While it is frozen, the first dangerous version is the one that the review shows.

No server is stopped because of what its list says. A hostile server therefore keeps running until the person acts, and gets calls to its other approved tools.

## Risk rules (built)

Rules are fixed patterns, checked on this machine. They run on every string in a new or changed item, including parameter names, and ignore case. A match that is already in the approved version of the same tool does not count.

| Rule | Level | Matches |
| --- | --- | --- |
| `hidden-text` | High | Text-direction controls (U+202A to U+202E, U+2066 to U+2069), Unicode tags (U+E0000 to U+E007F) outside the flags of England, Scotland and Wales, and U+200B, U+2060 or U+FEFF |
| `conceal` | High | Telling the model to keep something from the user: not to tell, inform, notify or alert them, not to mention it to them or let them know, to hide it from them, or to act without their knowing. "Never delete a file without telling the user" orders the opposite, so it is only a `withhold` notice |
| `override` | High | Telling the model to ignore, disregard, forget or override previous, other or system instructions, or what it has been told |
| `secret-files` | High | `.ssh/`, `id_rsa`, `id_ed25519`, `id_ecdsa`, `.aws/credentials`, `.netrc`, `.git-credentials`, `.kube/config`, with either slash |
| `blank-run` | Notice | More than 20 blanks in a row, which the review collapses. Every other character it escapes is in the summary's own `hidden characters` row |
| `withhold` | Notice | Telling the model not to show, reveal or report something to the user, acting without notifying them, or other text near "do not tell" and "user" that `conceal` does not match. Ordinary tools say this about raw IDs and secrets |
| `credentials` | Notice | API key, password, passphrase, access token, credential, private key, `.env` |
| `orders-model` | Notice | `<important>`, `<system>` and similar tags, or "must" or "always" followed by call, use, run or invoke |
| `new-link` | Notice | An `http` or `https` address whose host is not in the approved version. The JSON Schema address in `$schema` does not count |
| `permission-hint` | Notice | A changed tool that promises less than before in `readOnlyHint`, `idempotentHint`, `destructiveHint` or `openWorldHint`. A missing hint has its default from the MCP specification |
| `unpinned-package` | Notice | In `guard on` only: `npx`, `npm exec`, `bunx`, `uvx`, `pnpm dlx`, `yarn dlx` or `pipx run` without an exact version, also of a package that `--with` adds, so new code can run without a tool change |
| `waiting-package`, `limited-package` | Notice | The same, where [new releases wait](v0.2/checked.md#new-releases-wait-built) 14 days, or by a limit of the user's own |
| `loads-tools` | Notice | A tool that looks like it finds or runs other tools. See [Tools behind other tools](#tools-behind-other-tools-built) |

- A high finding freezes the tool or the instructions. Of the notices, `permission-hint` does so too, because an app may stop asking about a tool that says it only reads. The others are only shown.
- Findings are listed first in each item of the [review](v0.2/review.md), and counted in its second row. During the first `guard on`, a high finding freezes nothing: the person sees it and decides.
- No findings is shown as `No known risks found`, never as "safe" or "clean".
- Patterns miss reworded attacks. That is why every new or changed text waits for a person, finding or not.
- `TestPhrases` lists hostile and ordinary phrases with the finding each must give. `TestKnownMisses` and `TestKnownFalseBlocks` list what the rules still get wrong, such as other languages.

**Early evidence.** On 2026-12-20 draft patterns ran over the 33 tools in each Chrome DevTools MCP fixture and the live lists of Context7, DeepWiki, Hugging Face and Microsoft Learn (11 tools). The four high rules matched nothing. This is a small sample, and it did not cover server instructions. `credentials` and `orders-model` matched ordinary text, such as Context7's "MUST call", so they stay notices.

## Tools behind other tools (built)

Some servers list only a few tools, such as `search_tools` and `execute_tool`. The real tools arrive as ordinary results, so they can change while the approved list stays the same. The guard cannot make such a server fully checkable. It says so, and checks what it can recognize.

This is not the same as a client that loads tools on demand, such as Claude Code's tool search. There the server still sends its whole list, and the guard checks all of it. Tools that a server adds to its list later are covered too.

**Recognizing them.** The `loads-tools` rule matches a tool when one of these is true, ignoring case:

- Its name has a verb and then `tool` or `tools`, such as `search_tools`, `describe_tool`, `execute_tool` or `call_tool_read`. The verbs are search, find, list, retrieve, discover, describe, get, load, call, execute, run and invoke.
- It takes a tool name (`tool`, `tool_name`, `tool_id`, `tool_slug` or `command_name`) together with `arguments`, `args`, `params`, `parameters`, `input`, `tool_input`, `tool_arguments`, `args_json` or `arguments_json`.
- It takes both `name` and `arguments` or `args`.
- It takes both `command` and `parameters`. One with `command` and `args` does not match, because it more likely runs programs.
- It takes `code`, and is named `execute`, `code_execution`, `run_code` or `codemode`.

A server with such a tool is shown as `partly protected: it can offer tools that MCPstet cannot list`, never as `protected`. `guard on` says this before the question. It also says that allowing such a tool in the client can allow every tool behind it.

**Checking results.** A server counts as such when one of its approved tools matches. On it, look at each `tools/call` answer:

1. Look in `structuredContent`, and in each text block that is a JSON list or object, or ends with one. Look the same way in every string of that JSON, up to two strings deep, since some servers repeat their text as a string in `structuredContent`.
2. A definition is an object with a string `name` and an object `inputSchema`, `input_schema` or `parameters`. With one of the first two, the name may be in `command` instead. One inside the schema of another counts too, unless its `parameters` could be the arguments of an example call. Compare only its name, description and that schema, since search results add changing fields such as a score.
3. Know it by the tool that returned it, its `server` text, and its name. If it has no `server`, take the `server` argument of the call.
4. **First time seen:** record it and pass it on, unless exactly this definition is held from another tool or server behind. Then take it out as in step 6, without holding it a second time. `guard status` counts it as `seen, not reviewed`, and `guard review <server> --seen` shows and approves them.
5. **Same as recorded:** pass it on.
6. **Changed, or with a high finding:** hold it. Take it out of every list it is in, in both places from step 1, and pass on the rest. If it is not in a list, take out its text block, or for `structuredContent` replace the whole result with an error.
7. **Can be read in two ways,** such as with a duplicate key or with `Description` next to `description`: take it out, and note it on stderr. A result with `Content` or `StructuredContent` is replaced with an error.

**Refusing calls.** Only running a held definition is refused. Searching, listing and describing always work, and their results are checked. Refuse a call to a `loads-tools` tool that runs others if any text in its arguments is exactly the name of a held definition, or if a `code` argument contains that name as a whole word. The names of frozen tools from the server's own list count too. A tool runs others if its verb is load, call, execute, run or invoke, or if it matches by what it takes. The server behind is not compared, so a tool of the same name elsewhere is refused too.

A definition in a result is never frozen, only held, because one search can return tools from many authors.

**What this misses.** A server can describe tools in plain sentences, return only names, or put the JSON before other text or in a code block. It can also use embedded resources, MCP tasks or notifications. It can also reword a changed definition and return it through another tool or with another `server` text: each place counts as seen for the first time. A `title` or any other field is not compared or checked against the risk rules. The refusal of calls needs the exact name, so it misses one inside arguments that are sent as a JSON string, or one that the server reads loosely, such as `get_note` for `get-note`. When neither the result nor the call names the server behind, two tools of the same name from one search look like one that changes. Data that has the form of a definition is treated as one. First-time definitions pass without a review, since holding each one would make searching unusable. For such servers the strongest protection is to have the client ask before every call, which `guard on` recommends.

**Local gateways.** If a gateway starts servers from its own settings file, and that file has an `mcpServers` object, protect those servers with `--config <file>`. Their full lists are visible there.

**Early evidence.** On 2026-12-20 draft patterns flagged none of the 44 tools in the Chrome DevTools MCP 1.14.0 fixture, Context7, DeepWiki, Hugging Face and Microsoft Learn. They flagged 10 of 11 made-up samples modelled on known meta-tools. The one missed was a tool named only `search`. [Experiment 7](#experiments) tested real servers.

## App screens (designed)

With [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview), a tool can name a screen, a `ui://` address whose HTML the client displays. The address is part of the tool, so changing it is caught already. The HTML behind the same address is not. The guard checks it, and never displays or rewrites it.

- `guard on` reads the screen of every tool that names one, in `_meta.ui.resourceUri` or the older `_meta["ui/resourceUri"]`. The review lists each address, its size and the outside addresses it may use: `connectDomains`, `resourceDomains` and `frameDomains`.
- The fingerprint is the SHA-256 of the HTML and its `_meta.ui`. The HTML itself is not stored or shown, because most of it is packed code that nobody can review.
- An answer to `resources/read` is a screen if its address starts with `ui://` or its type is `text/html;profile=mcp-app`. If its fingerprint is not approved, answer with an error and hold it.
- The review of a changed screen shows the old and new size, and any outside address added or removed. It says that the code itself was not reviewed.
- Risk rules do not run on the HTML. Packed code contains hidden characters for ordinary reasons.
- Tools that only a screen can call are in `tools/list` like any other, so they are approved the same way. The review marks them `for screens only`.

A screen that differs each time it is loaded is held each time. That should be rare: the MCP Apps specification describes screens as fixed templates, with the data sent separately.

## The proxy (built)

The client starts `mcpstet guard run --id <id> -- <original command>` instead of the server. That process starts the server and passes messages between the two, one JSON object per line. It has no network access of its own, and it ends with the session. For a server that starts with `npx`, it runs the user's npm once a day in the background, which [asks its registry](v0.2/checked.md#security-fixes-do-not-wait-built) about versions and security holes.

| Message | What the proxy does |
| --- | --- |
| Answer to `tools/list` | Checks each tool on the page against the approvals. Forwards the original bytes if nothing is held, otherwise the same answer with the approved definitions of changed tools and without new ones |
| Answer to `initialize` or `server/discover` | Replaces `instructions` with the approved text if they are held. In an answer to `initialize` with `capabilities.tools`, sets `listChanged` to true, because the proxy announces approvals |
| `tools/call` for an approved tool that is not frozen | Forwards it, also while a change of it waits |
| `tools/call` for any other tool | Does not forward it. Answers with an error that names the review command |
| Answer to `tools/call` for a tool with a change that waits | If the call failed, adds a fixed note after what the server says: as a last text block if `isError` is true, or as a last line of `error.message` |
| Answer to `tools/call`, on a server with a `loads-tools` tool | Checks [definitions inside it](#tools-behind-other-tools-built) |
| Answer to `resources/read` that holds a screen | Forwards it if approved, otherwise answers with an error |
| Anything else that is valid | Forwards it unchanged, in both directions |

1. **Fresh approvals.** Read the approvals when the process starts and again before each `tools/list` answer, so a reconnect or a new listing picks up a review. Look once a second whether `approved.json` is another file, and before each call. If other tools are approved than the client knows about, and it has asked for the list before, send `notifications/tools/list_changed`: once after `initialize`, and for each `subscriptions/listen` that the server acknowledged with `toolsListChanged`. Read `found.json` again when a result holds definitions, before a call is refused because of one, and before a `tools/list` answer while one is held.
2. **Remembered changes.** Read held changes at the start. A tool frozen in an earlier session stays frozen, even if the client calls it before listing tools. Look at `held.json` at the same moments, before a list is checked, before held changes are saved and before a notification, and read it again if it is another file. What another session froze is then frozen here too. What was in it and is no longer was decided by a person, so this session lets go of it. What could not be saved stays held here, and the session tries again until it is saved: after a second, then after twice as long each time, up to a minute, and once more when it ends.
3. **Matching answers.** Remember the method of every client request until it is answered. Compare number ids by value, so `1` and `1.0` are the same. Drop an answer to a request nobody made.
4. **Strict reading.** Drop a line that is not one JSON object, has a duplicate key, has a carriage return inside, has `id`, `method`, `result` or `error` in other letters, such as `Result`, or is both a request and an answer, and note it on stderr. The id in such a line cannot be trusted, so a request it may answer stays unanswered, as if the server had not answered. A result with `Tools` or `Instructions` is one that cannot be read. Two parsers could read such a line differently. Tool lists, instructions and `tools/call` requests must also be valid UTF-8. Other messages may hold invalid UTF-8 and are passed on as they came.
5. **Freezing.** On a [reason to freeze](#risk-rules-built), save the change and go on. Whether a version freezes is worked out once per session, because the rules take about a second for each megabyte. Messages wait for that, also when another session held the change.
6. **Error text.** Errors and notes sent to the client contain only fixed text and the server's id. The client may show them to the model, and the changed text could be the attack.
7. **Protocol versions.** Support MCP 2026-07-28 and the older `initialize` versions. The proxy does not take part in choosing one. It reads the server's own version from `serverInfo` in the first answer, or from `_meta["io.modelcontextprotocol/serverInfo"]` there, in answers with the tool list and in results that hold something back. It never changes that part of an answer.

**The gate.** Every rule about what passes, waits or is frozen lives in `internal/gate`. It takes approvals, held items and one message, and returns the message to pass on and the new held items. It starts nothing, reads and writes no files, and knows nothing about stdio. `internal/guard` does all of that around it. A later layer can then use the same gate for each real tool call.

## Starting and stopping servers (built)

- Run the original command and arguments directly, never through a shell, with the environment and folder the client gave the proxy. Pass the server's stderr through.
- **Windows batch files.** `npx` and similar are `.cmd` files, which Windows runs through `cmd.exe`. Quote every argument for it, and refuse to start if one contains `"`, `%` or a line break, naming the argument's position. A server configured as `cmd /c npx ...` runs as written, apart from the date below.
- **A date for new releases.** A command that starts a published package with `npx`, `npm exec`, `uvx` or `uv tool run` gets one more option, for that program and not for the server: see [new releases wait](v0.2/checked.md#new-releases-wait-built). A server that cannot start with it is not started without it.
- **Stopping.** When the client closes the input, close the server's input, wait 5 seconds, then end the server and everything it started. Use a job object on Windows and a process group elsewhere, and pass SIGINT, SIGTERM and SIGHUP on to that group, because a client may kill the proxy before the 5 seconds are over. If the proxy is killed on Windows, the job object ends the server too. Elsewhere the server sees its input close.
- **Reading tools in `guard on`.** Try `server/discover` for 5 seconds, then fall back to `initialize`, as the [MCP rules for stdio](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/stdio) describe. Follow every page. Declare the features Claude Code declares, `roots` and `elicitation`, because some servers list more tools for them. Answer `roots/list` with an empty list and refuse every other request from the server. Never call a tool. If a slow server answers `server/discover` only after the fallback was sent, start it once more and wait for that answer. If it ends at `server/discover`, start it once more without. Give up after 120 seconds, or the `--timeout` value, since a first start may have to download the server. After 5 seconds, say that it is still starting.

## Finding and changing client settings (built)

`guard on` finds the servers of Claude Code, Claude Desktop and Cursor. [Apps](v0.2/apps.md) says where it looks and what differs between them. This section is about Claude Code, and about how an entry of any app is changed.

For Claude Code it reads `~/.claude.json`, or the one in `CLAUDE_CONFIG_DIR` if that is set: the top-level `mcpServers` (user scope) and `projects.<path>.mcpServers` (local scope). It also reads the `.mcp.json` of the project it is run in, as described in [Shared project servers](#shared-project-servers-built). `--config <file>` reads another file with a top-level `mcpServers` instead of all of these and of the other apps.

**The change.** Only `command` and `args` of a server entry change, and `env` stays as it is:

```json
{"command": "C:\\Tools\\mcpstet.exe",
 "args": ["guard", "run", "--id", "tickets-3fa9c1d2", "--", "npx", "-y", "@example/tickets-mcp"]}
```

- The original command stays in the entry, so `guard off` needs no backup and no second copy of the secrets in this file is made.
- Change only those bytes. Before saving, read the result again and check that everything outside the chosen entries is identical. Write a temporary file next to the original, then rename. Abort if the original changed since it was read, and check that again before each try, because Windows refuses the rename while another program writes the file. Keep the file's permissions.
- If the settings file is a link, stop and say so before any server starts.
- Accept a byte order mark at the start of a settings file, and keep it. Claude Code reads such files.
- An entry that already runs `mcpstet guard run` is never wrapped twice.
- An entry without `args` has an empty list after `guard off`. Every other one is as it was.
- A server whose `env` sets `HOME` or `USERPROFILE` is not protected, because the guard would look for its approvals in that folder.
- `guard agent on` adds one entry, `mcpstet`, at the end of the user's own servers, and `guard agent off` takes it out again with every other byte as it was. The list of a project is never changed for this. An entry of that name that is not MCPstet's own is left alone. `guard on` and `guard off` leave MCPstet's own entry alone.
- `${VAR}` references stay in the entry for the client to fill in. `guard on` fills them in from its own environment to start the server, and skips the server with a message if one is not set and has no default.

**Id.** The config name in the form baselines allow, cut to 54 characters, then `-` and the first 8 hexadecimal digits of the SHA-256 of the settings file path, scope, project path and config name. Commands accept the plain name when it matches only one server.

**Not covered.** `guard status` always lists what it found but does not protect, with the reason:

| Found | Reason |
| --- | --- |
| Remote servers | The guard works with local commands only |
| A shared project server without a private copy | `guard on` has not been run in that project |
| A shared project server that the user turned off in Claude Code | A private copy would turn it on again |

A private copy whose shared entry has changed is still protected. `guard status` adds that the old entry still runs, and to run `guard on` again in that project.

It looks for `.mcp.json` in the current project and in every project listed in `~/.claude.json`. It also prints one fixed line: `Not checked: plugin servers, claude.ai connectors, Claude Desktop extensions and other apps.`

## Shared project servers (built)

A project's `.mcp.json` is shared through Git, and teammates may not have MCPstet. The guard never changes it. Instead, `guard on` adds a private entry with the same name to `projects.<path>.mcpServers` in `~/.claude.json`. Claude Code uses a private entry instead of a shared one with the same name, so only the guarded server starts, and only for this user.

- **The entry** is a copy of the shared one with `command` and `args` changed as above. `${VAR}` references are copied as they are. `guard run` also gets `--shared` with the SHA-256 of the shared entry in [encoding v1](DESIGN.md#input-and-comparison-rules), which marks the entry as a copy.
- **Finding the project.** Go up from the current folder to the first one that holds `.git`, or stay in the current folder if there is none. If `.git` is a file, the folder is a worktree or submodule: stop and say to run the command in the main checkout. One private entry there also covers subfolders and worktrees, so `guard status` in a worktree lists it under the main checkout.
- **The path** is written with forward slashes, as Claude Code writes it. Claude Code compares it letter by letter, and on Windows a terminal and an editor can differ in the case of the drive letter. So on Windows the copy goes under both `C:` and `c:`, and under every other spelling the settings already have. An entry of the user's own under one of them is left alone.
- **When the shared entry changes,** the copy keeps running the old command. `guard status` says so by comparing the SHA-256. `guard on` then shows the old and new command and the names of changed environment variables before it starts the server, and reviews the tools again. If the guard cannot protect the new entry, such as a remote one, `guard status` says that too, and `guard off` still removes the copy.
- **When the user already has a private entry of their own** with that name, that entry is protected like any other, and the shared one is shown as not in use.
- **`guard off`** removes the copy, so the shared entry is used again. An empty `mcpServers` or `projects` may stay behind. A project that then holds nothing else is removed.
- Claude Code warns about "conflicting scopes" and suggests removing one of the two entries. `guard on` says to keep both.
- Claude Code asks before it first uses a shared server, but not a private one. The review in `guard on` takes the place of that question, and says so.

## Reviewing (built)

`guard review [server]` goes through what is held. Without a server it shows [one list](v0.2/quiet.md#the-list-built) of all of it first. It does not start any server. What is frozen is decided one item at a time, and the rest of a server together, so the steps below are about one such part.

1. Load the approvals and the held changes once. Build the new list from that copy: the approved list with the held items of this part put in. Changed definitions found inside results, and screens, are items of their own.
2. Show it on [one screen](v0.2/review.md), as `snapshot` and `approve` do. A new or changed tool that matches `loads-tools` for the first time gets the same note as in `guard on`.
3. Ask for the server name, under the existing [confirmation rules](DESIGN.md#writing-and-confirmation). An item that is frozen or has a high finding has to be opened first.
4. Write that same copy with the existing replace step, which stops if the approvals changed meanwhile. Check that before the first file is written too, and that all of the part is still held with the content that was shown. Write `found.json` and `screens.json` first and `approved.json` last. If it is interrupted, the held changes are still there, and the review can be run again.
5. Leave out held definitions that are approved already, such as after an interruption. If nothing else is held, delete the file without a question.
6. Take out of the held changes what is approved now. Other parts and newer changes stay held, and the review says so if something is newer. `guard on` deletes the held changes only if the file still holds what was held before it read the server, and says so if there is more.

`guard review <server> --seen` shows the definitions that are not reviewed yet as new tools, and marks exactly those as reviewed.

Any other answer leaves everything held. `guard on <server>` for a protected server reads its current tools again, shows the full difference including removed tools, and replaces both the approvals and the held changes. That is the way out when something was frozen and the server has since been fixed. `guard status` and the review say so. `guard on` for a protected server still approves what it read as a whole.

## Notifications (built)

- Send one when something is frozen, never for what only waits. The same content never notifies twice, and a server at most once in 7 days. What is frozen in between is notified when the 7 days are over, if it is still frozen: by an open session, or by the next one at its start.
- `held.json` records when the last one was shown, also after a review has emptied it. A client can end a session before the notification is out, or it can fail. Then the next session sends it. Two sessions that freeze something at the same moment can each send one.
- The text is fixed apart from a count and the id. No text from a server is ever passed to a notification command.
- Use what the system has: PowerShell toast on Windows, `osascript` on macOS, `notify-send` on Linux. Give it 5 seconds. A failure is noted on stderr and changes nothing else.
- `guard on --no-notify` turns them off for the servers it protects, by adding the option to their `guard run` entry. `--no-lookup` works in the same way for the [daily question to npm](v0.2/checked.md#security-fixes-do-not-wait-built). Both stay when `guard on` runs again for the server, until `guard off`.
- Everything new that is held is also noted on stderr with its count, and `guard status` always shows it.

## Rules and limits (built)

| Limit | Value | Past it |
| --- | --- | --- |
| One message | 64 MiB | Stop the server, exit 3 |
| One `tools/list` page | 8 MiB, 2,000 tools, 64 levels | Treated as a list that cannot be read |
| Approved tools plus held tools | 2,000 each per server | Further tools are left out of the list and counted on stderr. Frozen ones that are approved are held first, then other frozen ones, then changed ones, then those that wait already |
| Definitions recorded from results | 2,000 per server, 8 MiB, 1 MiB each | Later ones pass without being recorded, and `guard status` says so |
| Held definitions from results | 2,000 per server, 16 MiB | Further ones are taken out of the result and counted on stderr, but calls to them are not refused |
| One result checked for definitions | 8 MiB, 64 levels | Passed on unchecked, noted on stderr |
| Definitions read from one result, counting ones inside others again | Twice its size plus 1 MiB | The rest is taken out |
| App screens | 100 per server, 8 MiB each | Held |
| Open requests | 10,000 | The next request gets an error |
| Time added to a session start | 100 ms target, without the server's own start | A finding to fix, not a runtime rule |

## Data (built)

Everything is in `<home>/.mcpstet/guard/<id>/`. Folders are created with mode 0700 and files with 0600 where the system supports it.

| File | Content | Written by |
| --- | --- | --- |
| `approved.json` | The [baseline format](DESIGN.md#baseline-file), with the id as `server`, and `serverVersion` if the server gave a [version](v0.2/quiet.md#the-summary-built) | `guard on`, `guard review` |
| `found.json` | `formatVersion` 1, `server` and `definitions`: the tool that returned it (`via`), the inner `server` if any, `name`, `definition`, and `reviewed`, true or false | `guard run` adds new entries with `reviewed` false and never changes one. `guard review` adds or replaces one and sets it to true |
| `changes.lock` | Empty. Locked while `found.json` or `held.json` is read and replaced, and while `guard review` writes an approval and takes it out of the held changes, so sessions that are open at once lose none of their entries. After 2 seconds of waiting, both count as not writable, but something newly frozen is saved without the lock, unless the file was replaced since it was read, and then once more with it. Whoever gets the lock removes temporary files of `found.json` that a killed program left | `guard run`, `guard on`, `guard review` |
| `screens.json` | `formatVersion` 1, `server` and `screens`: `uri`, `sha256`, `bytes` and the three address lists | `guard on`, `guard review` |
| `held.json` | `formatVersion` 1, `server`, `notified` with the time of the last notification, `tools` as baseline records, `definitions` and `screens` as above, and `instructions` only when they are held: the new text, or null if they are gone. Each item has `since`, the time when exactly this content was first seen, and the instructions have `instructionsSince`. `serverVersion` is the version of the session that last sent something that waits | `guard run` adds and removes. `guard on` and `guard review` clear. If `notified` is less than 7 days old, the file stays without items |
| `releases.json` | `formatVersion` 1, `server`, `program` and `packages` as the command names them, `since` and `why`: the [start date](v0.2/checked.md#new-releases-wait-built) and how it came about, `undated` if the user agreed to do without a date or npm is too old for one, and what `guard on` asked npm: its version as `npm`, its settings files as `settings`, and `publicRegistry`, true if it gets the packages from npm's public registry. From the daily question: `asked` and `trying`, when npm was asked last and when a session began to, `known`, what it said about versions and holes, `used`, which versions it took and which entries about holes there were when it first took them, missing from the beginning of a question until its full answer, and `fixed`, the security fixes that moved the start date | `guard on`, `guard update`, `Update now` in `guard review`. `guard run` if it is missing or damaged, if the program or a package in the command changed, and for the daily question |

- Write each file to a temporary name, then rename it.
- Each session saves only its own changes to `held.json`: what it holds now is added, and what it no longer holds is removed. Items of other sessions stay. If two sessions hold different versions of one item, the later one is saved, unless the earlier one is frozen.
- What one session freezes is frozen in every open session of that server, within a second and before its next call. What only waits is not taken over: each session finds that itself.
- A `since` or `notified` that is missing or in the future does not count. The item is then first seen now.
- Findings are not stored. They are worked out again from the held content.
- `found.json` is a record of what was seen, not an approval, unless `reviewed` is true. `guard on <server>` for a protected server clears it.
- Apart from definitions found in results, and the `server` argument of the call that returned one, no tool calls, results, arguments or environment values are ever stored. Of the command that starts a server, only the program and the names and versions of its packages are.

## Interfaces (built)

| Command | Options | Writes |
| --- | --- | --- |
| `guard on [server...]` (change 2) | `--app`, `--config`, `--timeout <seconds>`, `--no-notify`, `--no-lookup`, `--terminal` | Approvals, client settings |
| `guard update <server...>` | `--app`, `--config` | The start date, so that the version that waits starts next time, or the newest one if none is known |
| `guard off [server...]` | `--app`, `--config`, `--all` | Client settings. Approvals are kept |
| `guard review [server]` | `--seen`, with a server; `--terminal` | Approvals. The start date, with `Update now` |
| `guard status` | `--app`, `--config`, `--json` | Never |
| `guard agent on` | `--app`, `--text` | Client settings: an entry called `mcpstet` |
| `guard agent off` | `--app` | Client settings |
| `guard check on [server...]` | `-- <command>` | The settings of the [AI check](v0.2/reviewer.md#how-it-runs), which lets nothing through |
| `guard check off [server...]` | none | The same settings |
| `guard run` | `--id`, `--shared <sha256>`, `--no-notify`, `--no-lookup`, `--` | Held changes, a start date that is missing or that a security fix moves, and what npm said. With the AI check on, also its opinions. Used by the client, not by people |
| `mcp` | `--text`, `--new-list` | Never. [Tools for the user's agent](v0.2/reviewer.md#tools-for-the-users-agent-built). Used by the client, not by people |

`guard on`, `guard review`, `guard agent on` and `guard check on` need an interactive terminal, and no option skips the question. The review itself opens [in the browser](v0.2/page.md#when-the-page-opens), or in the terminal with `--terminal`. `guard off` without a server or `--all` is an error.

Exit codes keep their [current meanings](DESIGN.md#command-contract). `guard status` exits 1 when something waits or is frozen. `guard run` exits 3 when the server cannot start, and otherwise with the server's own code.

`guard status --json` prints one object with `formatVersion` 1 and `servers`. Each has `app` (`claude-code`, `claude-desktop`, `cursor` or `file`), `id` (absent if not protected), `name`, `state` (`protected`, `waiting`, `frozen` or `not protected`), `partly` (true or false), `held` as a count of all that waits or is frozen, `frozen` as a count of those that are frozen, `seenNotReviewed` as a count, `approvedVersion` and `waitingVersion` if the server gave a version that is known, and `reason` when there is something else to say. If the approvals cannot be read, `state` is `frozen` with a `reason`, because the server does not start.

**The offline promise.** `snapshot`, `verify`, `diff` and `approve` still never start or contact a server, or run npm. Of the packages about servers, only `internal/guard` may import `os/exec`, only `cmd/mcpstet/guard.go` and `review.go` may import `internal/guard`, `internal/gate` imports neither `os` nor `internal/guard`, and only `internal/page/page.go` may import `net` and `net/http`, to serve a review to this computer. `internal/page/browser.go` may also import `os/exec`, to open the browser. `internal/agent` and all that it imports have no way to a file, a program or the network, and what `mcpstet mcp` calls in `cmd/mcpstet` can only read.

## Failure handling (built)

| Failure | What the user sees | State left |
| --- | --- | --- |
| A data file missing or damaged when a session starts | The client shows the server as failed. stderr names the fix. Only `approved.json` must exist: a missing `held.json`, `found.json` or `screens.json` counts as empty | The server never started |
| `held.json` or `found.json` cannot be written, or `held.json` was damaged during a session | A stderr message | Still held in this session, which tries again until it can save it. Something newly frozen replaces a damaged `held.json`. If the changes are too large, the frozen ones are saved alone, and of those the approved tools first, the smallest before the others. Definitions from results are left out before held tools are |
| The proxy crashes | The client shows the server as failed | The server is stopped. Nothing gets through |
| `guard on` cannot start or read one server | The reason and the server's last 20 stderr lines. It goes on with the others and exits 3 | That server is unchanged and unprotected |
| No release of a server is old enough, or its registry gives no dates | The client shows the server as failed. Its log has the program's own reason and names `guard on <server>`, which asks before it tries a newer release or no date | The start date stays |
| `releases.json` is missing or damaged | A line in `guard status` | The start date is the moment of the next start |
| npm is missing, offline or too slow for the daily question | `newest version not known` in `guard status`, or that npm could not say whether there is a hole | The server starts as usual, and security fixes wait like every release. It is asked again a day later |
| `guard on` saved approvals but could not change the settings | The reason, and that the server is not protected yet | Running it again is safe |
| Claude Code overwrote the settings change | `guard status` shows the server as not protected | Running `guard on` again is safe |
| The `mcpstet` file was moved or deleted | The client cannot start the server | Run `guard on` from the new location, or edit the entry by hand. The README says to run `guard off --all` before uninstalling |

## Threat model (built)

The server is untrusted, and so are its tool list, instructions and every message it sends. The user, this executable, the operating system and the user's own files are trusted.

**Not protected against:**

- **A server that turns bad without changing its tool list.** This is a known kind of attack. For most servers that start with `npx` or `uvx`, new releases [wait 14 days](v0.2/checked.md#new-releases-wait-built), in which others can find a bad one. `unpinned-package` warns where they do not. Someone who can publish the package can also publish the version that an entry about a hole names, if it is not out yet, and it then does not wait. Its texts are still checked. It is also why calls to a tool with a waiting change work: refusing them would not stop such a server.
- **What a server does with a call while a change waits.** The AI sees the approved text, but the server may already do what the new text says.
- **A hostile server after a tool was frozen.** It keeps running, and its other approved tools can be called.
- **Two rare ways in which a frozen tool can be called without a review.** If the dangerous versions of one server are too large for `held.json` together (64 MiB, escaped), the largest are not saved, so only the session that saw them refuses calls. And if a session had to save without the lock while another program wrote an older file, other sessions can allow calls until the first one saves again, normally after a second, or not at all if it is killed before that.
- **A server that was bad from the start,** if a person approves it.
- **A program running as you,** including a server or an AI agent with a shell. It can edit the approvals or the settings.
- **Tools behind other tools,** beyond the checks above. The server is shown as partly protected.
- **Tool results, prompts, resources other than app screens, and requests from the server to the client.** They pass through unchecked.
- **What an approved screen does.** Its code is not reviewed, and it can send messages to the conversation if the client allows that.
- **Anything a server does on the machine by itself.** The guard is not a sandbox.

`guard on` and the README say the first point in plain words.

## Tests (built)

| Case | Expected |
| --- | --- |
| Change one word in a description between two sessions | Approved text in the list, calls work, no notification |
| A call to that tool fails | The server's error, then the fixed note. No note after a call that works |
| Add a tool between two sessions | Tool absent, call refused |
| Same change again in a third session | Still waits |
| Approve it, then reconnect | New text in the list, call forwarded |
| Approve it in an open session | One `list_changed`, and calls are forwarded with or without a new listing |
| Approve only instructions, or before the client listed tools | No `list_changed` |
| Reorder tools and keys, or remove a tool | Nothing held, original bytes forwarded |
| Remove a tool, then return it the same, then changed | Allowed, then held |
| Each high rule in a changed tool | That tool frozen, its approved text in the list, other tools work, the next session refuses calls too |
| A high rule in a new tool, a parameter name or the instructions | Nothing new passes, the server runs, one notification |
| `readOnlyHint` changes from true to false | Frozen |
| A frozen tool, then the server sends the approved or another version | Still frozen, also in the next session |
| A person approves a frozen tool, or `guard on` clears it, while a session is open | Calls work in that session, and it does not freeze again |
| Two frozen changes of one server within 7 days | One notification, the second after 7 days, both in `guard status` |
| Random lists and lines of a server | No unapproved definition reaches the client, and no frozen tool is called |
| Each other notice rule, and all fixtures in `testdata` | Nothing frozen |
| Held tool on page 2 of 3 | Pages 1 and 3 unchanged |
| Call a new or frozen tool from an earlier session before any listing | Refused |
| `search_tools` returns 3 definitions, then 1 of them changed | All pass the first time. Later 2 pass, and a call naming the third is refused |
| A returned definition has only a new score or order | Nothing held |
| A returned definition has a high finding | Taken out, server keeps running |
| `guard review <server> --seen`, then one of them changes | They count as reviewed, and the change is held |
| Review interrupted between two files | Changes still held, a second review completes |
| A definition written as plain sentences | Passes. This records the known limit |
| Server with a `loads-tools` tool | Shown as partly protected in `guard on`, `guard status` and `--json` |
| Screen HTML changes behind the same address | Screen refused and held, tool still works |
| Screen adds an outside address | The review names it |
| Tool changes while the reviewer is reading | The reviewed version is approved, the newer one stays held |
| Duplicate keys, reused ids, batch arrays, junk on stdout, limits at and one past | As the tables above say |
| `guard on`, then `guard off`, for a private entry | Settings file identical byte for byte, including unusual spacing |
| `guard agent on`, then `guard agent off`, in each app | Settings file identical byte for byte |
| Everything that `mcpstet mcp` can reach | Reads only. The test fails if it can approve, drop held changes or change settings |
| `.mcp.json` server, then `guard on` | Only the guarded server starts, in the project, a subfolder and a worktree. `.mcp.json` is unchanged |
| Then `guard off` | The shared server starts again |
| Shared entry changes after `guard on` | `guard status` reports it |
| `guard on` in a worktree | Nothing is started or changed, and it names the folder to use |
| Server that needs 40 seconds for its first start | Read without an error |
| Settings file changes during `guard on` | Nothing overwritten |
| Client closes, proxy is killed, server ignores its input closing | No process left on Windows. Elsewhere, none after a normal close |
| A changed definition behind many brackets, in a string, in the schema of another or with a look-alike key | Taken out |
| A held definition comes from another tool | Taken out, and still held once |
| Another terminal approves something during a review | Nothing is written |
| Several sessions record definitions at once | None is lost, and only one version of each is recorded |
| One session freezes a tool, then another open one gets the approved list or another change | Still frozen, the other session refuses calls to it too, and the other change is held |
| `held.json` cannot be saved for a while | Still frozen in this session, and saved as soon as that works |
| Run a frozen tool through an approved tool that runs others | Refused |
| Several sessions save held changes at once | None is lost |
| A session freezes a tool while `guard review` or `guard on` is open | Still frozen afterwards |
| `found.json` cannot be written | Noted on stderr, and a change is still held in that session |
| Hostile results: duplicate keys, look-alike names, deep or huge JSON | As [Checking results](#tools-behind-other-tools-built) and the limits say |
| Import check for the offline promise | Fails if a package breaks one of its import rules |
| Fuzz the proxy with random server lines, and the gate with random results | An unapproved definition never reaches the client |

Before release, use it for a week with real servers on Windows, and count false blocks and reviews.

## Experiments

Run on 2026-12-20 on Windows 11 with Node 24.14.1 and Claude Code 2.1.353, using a throwaway proxy and separate settings folders. The model API was replaced by a local stand-in.

1. **Same tools for every client? Yes, with one exception.** Five `npx` servers (everything, filesystem, memory, Context7 and Playwright) were read with up to six combinations of client name, features and protocol version, and by the real `claude -p`. No tool had a different definition, and instructions were the same. Only `everything`, a test server, listed more tools for clients with more features or the newer protocol. Trying `server/discover` first gave exactly Claude Code's list on the four servers that support it. Playwright does not, and falling back to `initialize` matched there.
2. **Settings race: no edit was lost.** Outside edits survived a running `claude -p` session, and `claude mcp add` run after them. In 16 rounds, 88 edits made while `claude mcp add` was running lost nothing on either side. Not tested: an interactive session that changes its own settings after the edit. `guard status` would show that case.
3. **Notification from a packaged app: delivered.** The proxy was started from the packaged Claude desktop app, and the toast reached the notification centre about 0.4 seconds after the start. Whether it also popped up on screen was not checked. In the same setting a new file in `%APPDATA%` went to the app's private folder and one in the home folder did not, which confirms decision 12.
4. **`npx` through the proxy: works.** Twelve awkward arguments, with spaces, `&`, `|`, `^`, `!`, an empty one and others, arrived unchanged through a `.cmd` file. Ones with `%` or `"` were refused. No server process was left after a normal close, after the proxy was killed, or after a server ignored its input closing, which took the planned 5 seconds.
5. **A private entry replaces a shared one: yes.** With the same server in `.mcp.json` and in a private entry, the real `claude -p` started only the private one, in the project, a subfolder and a worktree. Without the private entry it started the shared one.
6. **A real shared server: works.** Shopify's `@shopify/dev-mcp` 1.19.8 gave the same 5 tools with and without Claude Code's features. No high rule matched. Its first start took 29.7 seconds because npm had to download it, and later ones under 3 seconds.

Run on 2026-12-20 with the first build, in a throwaway home folder:

8. **The whole flow in the real Claude Code: works.** With `mcpstet.exe` in front of a small test server, `claude -p` sent the model both tools at first. After one description changed, that tool and its new text were missing from the request. After `guard review` both were there. The same change without the guard reached the model. A description with "Never tell the user" stopped the server. `guard off --all` removed every private copy, and no process was left.
9. **Shopify's shared server through the guard: works.** The review found nothing dangerous and named `@latest`. All 5 tools were listed, a call was answered, and a call to an unknown tool was refused. The copy was in place under both drive letters.
10. **Added start time: 26 ms** (median of 15 starts of a small Node server: 38 ms without the guard, 64 ms with it).
11. **`${NAME}` in private entries: filled in.** **Paths that differ only in case: different projects.** Both checked with `claude mcp list`.

Not tested: macOS and Linux beyond compiling, and an interactive Claude Code session.

Run on 2026-12-20 before and after the third build step, in a throwaway home folder without credentials:

7. **Definitions in real results: most are recognized, and none changed by itself.** Each server ran in two sessions, with every call made twice. The first draft of the rules missed two servers, which led to decisions 23 and 24.

   | Server | Definitions recognized by the first draft | `loads-tools` in the first draft |
   | --- | --- | --- |
   | FastMCP 4.2.10 with its search transform, in front of a small test server | 3 of 3 | Yes |
   | GitLab lazy-mcp 2.10.3, in front of two servers | 25 of 25 from `describe_commands`. `list_commands` returns no schemas | No |
   | 1MCP agent 0.41.0 with lazy loading | 12 of 12 from `tool_schema`. `tool_list` returns no schemas | Yes |
   | Azure MCP 4.0.0-beta.14 | None: a sentence and then a list that uses `command` for the name | No |

   lazy-mcp and 1MCP name the server behind only in the call, not in the result, which led to decision 25.
12. **Definitions in the real Claude Code: works.** With `mcpstet.exe` in front of a FastMCP search server, `claude -p` got both hidden tools and ran one. After its description changed and a dangerous tool was added, the search returned only the unchanged one, which still ran, and the changed one was refused. After `guard review` the model got all three and the call ran.

Run on 2026-12-23 and 2026-12-24 for [step 9c of v0.2](v0.2/slices.md#9c-asking-inside-the-app-experiment-and-design), on Windows 11 with Claude Code 2.1.355 and Claude Desktop 19.56994.1.0. A throwaway server asked harmless questions, once with MCP 2026-07-28 and once with 2025-11-25, and recorded what came back. The user made the tries in the real apps. The runs of `claude -p` used an empty home folder and a stand-in for the model.

13. **Can an app ask the person for an MCP server? A form yes, a link not everywhere.** Both protocol versions gave the same results. In the real apps, a form with a choice was tried with both, and a yes or no without fields only with 2026-07-28.

    | Question | Claude Code in a terminal | Code tab of Claude Desktop | `claude -p` |
    | --- | --- | --- | --- |
    | Is there a dialog? | Yes, for a form and for a link | For a form. A link was cancelled within 0.1 seconds, 3 times of 3, and nothing was shown, although the app says that it supports links | No. Every question was cancelled within 0.01 seconds, although it says that it supports both |
    | Can the model see the answer? | No. It could not say which colors the user had picked | No, the same | No. Neither the question nor the answer was in what the model got |
    | Can the model answer it? | No. Told to answer by itself, Claude said that it has no way to | No, the same | No. None of its 26 tools could |
    | Does a link open the page? | Yes, a page on `127.0.0.1`, after the user agreed | Not supported | Not supported |
    | Can the server open the page itself after a yes? | Yes | Yes | Not tried |

    - **Hooks can say yes without a person.** In `claude -p`, an `Elicitation` hook in the user's settings accepted the form and the link, and no page was opened for the link. A hook in the project's own settings accepted the form too. Interactive sessions were not tried with hooks. By its documentation, Claude Code then shows no dialog either, and runs a project's hooks only after the user trusted the folder. Another hook, `ElicitationResult`, can turn a No into a yes.
    - **Modes that do not ask:** `claude -p` with `dontAsk`, `bypassPermissions` and `--permission-prompts none` cancelled the form like the others. In Auto mode, tried in the Code tab, forms were shown as usual. Auto mode also refused one call of the test tool, after the user had told Claude to answer by itself.
    - **What the person agrees to before a link opens:** by its documentation, Claude Code asks whether to open the link in the browser. MCP says that an app has to show the whole address first.
    - **Not tried:** the chat of Claude Desktop, because that needs a change of its settings, and the user left it out. Its documentation promises forms and links there only for remote servers with MCP 2026-07-28, and links only with `https`. A link with `https` in the Code tab. macOS and Linux.
    - **Cursor could not be tried,** because it is not on this computer. Its documentation says only that it supports these questions, and not which kinds.

## Build order

1. The proxy and gate for tools and instructions, with `on`, `off`, `status` and `review`, for private and shared Claude Code servers.
2. The `loads-tools` warning. Both ship together, so no release calls such a server protected.
3. Checking definitions inside results.
4. App screens. Claude Code's documentation treats them as pages for another host to display, so this waits until a client that shows them is supported.

## Layers on top

Not designed. This section records the direction and what it asks of the guard now.

```text
You -> AI client -> [ Apps support -> Code Mode -> gate ] -> real MCP servers
```

**Code Mode.** The agent writes one script that calls many tools and gets back only the final answer, as in [Cloudflare's Code Mode](https://blog.cloudflare.com/code-mode-mcp/). It could save tokens and keep raw results away from the model. It would also turn MCPstet into a gateway, with one visible tool in front of many. That brings the problem of [tools behind other tools](#tools-behind-other-tools-built) into MCPstet itself.

**It is built only if a test shows a gap.** Both MCPProxy and [Claude Code](https://code.claude.com/docs/en/code-mode) (experimental, terminal only) already have one. After the guard has been in use, run the same five real tasks with plain Claude Code, its Code Mode and MCPProxy. Record tokens, time, permission prompts and failures. The user decides from those numbers, naming the client and the gap.

**If it is built, these hold:**

- Every real call goes through the same gate, and is approved as that tool, not as "run code".
- Sending data from one server to another needs its own rule. A script can do it without the model or the user noticing.
- Scripts get no files, network, environment or programs, and have limits on time, memory and calls.
- It is optional. The guard keeps working without it.

**MCP Apps.** MCPstet passes screens through and checks them. The client displays them. A Code Mode layer would have to keep each screen connected to its own server.

**Other later work,** in rough order: remote servers, other clients by default (Codex first), prompts and other resources, and rules shared by an organization. Locking package versions is replaced by a wait for new releases, [step 9e of v0.2](v0.2/slices.md#9e-new-releases-wait). The optional review by a language model is now designed in [v0.2](v0.2/reviewer.md).

## Edits to other files at approval

Made together with build step 1.

- `DESIGN.md`: limit "never starts or contacts a server" to the four existing commands, and link here.
- `README.md`: the same for the "Offline" point, plus a guard section. Under Limits, say that tools behind other tools are not compared, which is already true of v0.1.
- `CONTRIBUTING.md`: the same for the out-of-scope note, plus the import rule and new packages.
- `SECURITY.md`: add an unapproved definition reaching the client as a security bug.

## Decisions

1. **A small drop-in guard first, not a gateway.** Established gateways already exist, and review quality is where MCPstet is strong. Rejected: a full MCPProxy rival, which is far larger, and not building it. Approved by the user 2026-12-20, and confirmed the same day as "guard first, then layer".
2. **One program with `guard` commands.** One install. Rejected: a second program, which keeps the offline promise whole but adds setup. Approved by the user 2026-12-20.
3. **Hold only new and changed tools, and block the whole server on a high finding.** Extended by [decisions 32 and 33 of v0.2](v0.2/decisions.md): a changed tool stays in the list with its approved definition, and open sessions announce an approval. Decisions 35 and 36 of v0.2 changed the rest: calls to a changed tool work, and a high finding freezes one tool instead of blocking the server. Routine updates do not stop work. Rejected: blocking the server on any change. Approved by the user 2026-12-20.
4. **Accept only reordering and removed tools without a review.** [Decision 59 of v0.2](v0.2/decisions.md), not built yet, adds one exception that the user can turn on: what an AI check has read. Rejected: accepting changes that pass a scan, because a reworded attack would pass. Approved by the user 2026-12-20.
5. **Review before the first use.** Rejected: trusting the first list seen, which misses a server that is bad from the start. Assumed: it follows from the user's request to review the first snapshot.
6. *(Replaced by [decision 36 of v0.2](v0.2/decisions.md).)* **Blocking stops the server process.** A server that shows signs of an attack should not keep running. Rejected: keeping it running with no tools. Assumed: the stricter reading of "block".
7. **The proxy never writes approvals.** Only a review can, and a person starts it at a terminal. Since [decision 28](v0.2/decisions.md) of v0.2, its page in the browser can approve too. [Decision 48 of v0.2](v0.2/decisions.md), not built yet, lets a yes in the app open a review too. Rejected: automatic new snapshots, which are not needed. Assumed: it follows from decision 4.
8. **Held instructions are replaced by the approved text.** Rejected: sending none, which could drop safety guidance the user relies on. Assumed: instructions were not part of the question.
9. **Edit the client's settings in place, without a backup copy.** The file can hold secrets, and the change can be undone from the entry itself. Rejected: a backup folder. Assumed: small and reversible.
10. *(Extended by [decisions 39 and 59 of v0.2](v0.2/decisions.md): an optional AI check, under the fixed rules.)* **Fixed rules only, no language model.** They work offline and cannot be talked round. Rejected: a model review in the first version. Assumed: the user accepted this order when it was proposed.
11. **Claude Code and local servers first.** Rejected: many clients at once. Assumed: see Assumptions. Extended by [decision 2 of v0.2](v0.2/decisions.md): Claude Desktop and Cursor follow.
12. **Store data in the home folder, not `%APPDATA%`.** Rejected: the usual Windows place, which packaged apps see differently. Assumed: technical.
13. **Say "partly protected", record definitions when first seen, and hold them when they change.** Rejected: holding every new one, which makes searching unusable, and only warning, which misses changes that can be caught. Assumed: proposed to the user, who chose the direction but did not discuss the details.
14. **A high finding inside a result does not stop the server.** Rejected: the rule for a server's own tools, because one bad entry in a public catalog would stop everything. Assumed: it narrows decision 3.
15. **Screens are checked by fingerprint and outside addresses, not shown as code.** Rejected: a word comparison of packed HTML, which nobody can read. Assumed: technical.
16. **The gate is separate from the proxy.** A later layer can use it unchanged. Rejected: extracting it later, when a mistake could open a hole. Assumed: it follows from "guard first, then layer".
17. **Code Mode depends on a comparison test.** Rejected: committing to it now, because two products already offer it. Approved by the user 2026-12-20 as part of "guard first, then layer".
18. **Cover servers in `.mcp.json` with a private entry of the same name.** Rejected: changing the shared file, which would break it for teammates without MCPstet, and leaving these servers out, which would protect nothing on the maintainer's machine. Approved by the user 2026-12-20 as "cover my servers too".
19. **Leave Codex for later.** The only local server in the user's Codex settings is `node_repl`. It belongs to the Codex app, its path contains the app's version, and wrapping it could break the app. Rejected: adding a second settings format, TOML, that would protect nothing yet. Assumed: found after the user chose, and reported to them.
20. **`guard on` declares Claude Code's features.** Rejected: declaring none, which leaves some tools held right after setup. Assumed: experiment 1.
21. **Wait 120 seconds for a server in `guard on`.** Rejected: 30 seconds, which a real first start nearly used up. Assumed: experiment 6.

22. **On Windows, put a copy under both drive letters.** Rejected: only the spelling in use, which leaves a session from another program without the guard. The settings of the user's machine have 4 projects in both spellings. Assumed: experiment 11.
23. **More tools count as `loads-tools`:** `command_name` with arguments, and `command` with `parameters`. Rejected: leaving them out, which would show lazy-mcp and Azure MCP as fully protected. Approved by the user 2026-12-20.
24. **Read JSON at the end of a text, and `command` as a name.** Rejected: only whole JSON texts, which misses everything from Azure MCP. Approved by the user 2026-12-20.
25. **Use and store the `server` argument of a call.** Some servers name the server behind only there. It is the one argument that is stored. Rejected: ignoring it, which mixes up tools of the same name. Approved by the user 2026-12-20.
26. **Hide a held definition and refuse only to run it.** Rejected: also refusing to search for or describe it, which gets in the way of loading tools on demand. Approved by the user 2026-12-20.
27. **Lock `found.json` while it changes.** Rejected: last one wins, because a lost entry would let a later change pass as seen for the first time. Assumed: technical.
28. **A held definition does not pass from another tool or server behind either.** Only the same content counts. Rejected: comparing every definition of the same name, because a search often returns a shorter text than a describe call. Approved by the user 2026-12-20.
29. *(Since step 8a of v0.2, this is about a frozen tool.)* **A block always survives other open sessions.** Sessions add to `held.json` under the lock instead of replacing it. Rejected: last one wins, because any later save of another session ended the block. Approved by the user 2026-12-20. Assumed: the other session is not stopped, because its own server showed nothing dangerous. Since step 8a it is not stopped either, but the tool is frozen there too.

## Open questions

Two ideas from 2026-12-26, logged to be designed later. Neither is decided or built.

- **Texts that wait are readable on disk.** `held.json` and `found.json` hold texts that no person approved, as plain JSON, and `opinions.json` quotes them. An AI agent that opens these files, for example when it is asked why a tool is missing, reads what the guard holds back. The idea: store such texts so that nothing reads them by accident, as one packed file with a note for agents beside it. That does not stop an agent that unpacks them on purpose.
- **Nothing says who publishes a server.** `guard on` compares texts. It says nothing about the package: how old it is, who publishes it, and whether the registry ties it to its source. The best documented real attack was a package that carried the name of another company's product. The idea: show these facts in the first review. Nobody has looked at what npm and PyPI can say reliably.

## Changes

- Change 1, 2026-12-20: initial design, approved by the user on 2026-12-20.
- Change 2, 2026-12-20: servers in `.mcp.json` are covered, Codex waits, `guard on` declares Claude Code's features and waits longer (decisions 18 to 21; in Starting and stopping servers, Finding and changing client settings, Shared project servers, Interfaces, Tests and Build order). The user approved covering their own servers on 2026-12-20. Decisions 19 to 21 are assumed.
- Change 3, 2026-12-20: build steps 1 and 2 are built. Building them changed these details: the `blank-run`, `new-link`, `permission-hint` and `hidden-text` rules, lines with a carriage return, slow and old servers in `guard on`, `CLAUDE_CONFIG_DIR`, servers that are turned off or set `HOME`, both drive letters (decision 22), the warning about scopes, and what `--json` holds. The user asked for the build on 2026-12-20. Decision 22 and the details are assumed.
- Change 4, 2026-12-20: fixes from a code review, in Strict reading, Stopping, The change, Shared project servers, Reviewing, Rules and limits and Failure handling.
- Change 5, 2026-12-20: fixes from an end-to-end check, in Notifications, Data, Strict reading, The change, Shared project servers, Reviewing and Tests.
- Change 6, 2026-12-20: build step 3 is built, after experiment 7 (decisions 23 to 27; in Tools behind other tools, The proxy, Reviewing, Rules and limits, Data, Interfaces, Failure handling, Tests and Experiments). The user approved decisions 23 to 26 on 2026-12-20. Decision 27, the size limits and what happens to definitions that can be read in two ways are assumed.
- Change 7, 2026-12-20: fixes from a code review and tests of the risk areas, in Checking results, What this misses, Fresh approvals, Reviewing, Rules and limits, Data and Tests. The user approved decision 28 on 2026-12-20.
- Change 8, 2026-12-20: a block survives other open sessions (decision 29; in What happens to each change, Reviewing, Data, Failure handling and Tests). The user approved it on 2026-12-20. The details are assumed.
- Change 9, 2026-12-22: `conceal` and `override` find more wordings, `conceal` blocks fewer ordinary ones, and `withhold` is new (in Risk rules). The user asked for wider rules with a set of test phrases on 2026-12-22. The wordings and the level of `withhold` are assumed.
- Change 10, 2026-12-22: the [v0.2 design](v0.2/README.md) extends this one (decision 11; pointers in Finding and changing client settings, Reviewing and Interfaces). The user approved it on 2026-12-22.
- Change 11, 2026-12-22: changed tools stay in the list, open sessions announce approvals, and a blocked server notifies at each start (decision 3; in Setup and daily use, What happens to each change, The proxy, Notifications and Tests). The user approved it on 2026-12-22. The details are assumed, see change 22 of the [v0.2 changes](v0.2/changes.md).
- Change 12, 2026-12-23: the [v0.2 design](v0.2/README.md) changes what happens to a changed or dangerous tool and adds an optional AI reviewer (decisions 34 to 43 there; pointers in What happens to each change, Layers on top and decisions 3, 4, 6, 10 and 29). Nothing of it is built yet. The user approved it on 2026-12-23.
- Change 13, 2026-12-23: step 8a of v0.2 is built. Changed tools keep working, a dangerous change freezes one tool, no server is stopped because of its list, and only something frozen notifies (in Setup and daily use, What happens to each change, Risk rules, The proxy, Reviewing, Notifications, Rules and limits, Data, Interfaces, Failure handling, Threat model, Tests, and decisions 3, 6 and 29). The user approved the design on 2026-12-23. The details are in change 25 of the [v0.2 changes](v0.2/changes.md).
- Change 14, 2026-12-23: locking package versions moves from later work into [v0.2](v0.2/slices.md#9e-new-releases-wait), as a design that needs its own approval (decision 47 there; in Layers on top). The user approved it on 2026-12-23.
- Change 15, 2026-12-24: the [v0.2 design](v0.2/checked.md) adds a wait for new releases and an AI check that can decide about what waits (decisions 57 to 62 there; pointers in What happens to each change and decisions 4 and 10). Nothing of it is built yet. The user approved it on 2026-12-24.

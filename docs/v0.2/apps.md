# Apps

Status: designed
Owns: decisions 2 and 11 to 14; code: `internal/clients`, `cmd/mcpstet/guard.go`
Uses: [Finding and changing client settings](../DESIGN-GUARD.md#finding-and-changing-client-settings-built), [Shared project servers](../DESIGN-GUARD.md#shared-project-servers-built), [review](review.md)

`mcpstet guard on` finds the local servers of Claude Code, Claude Desktop and Cursor without being told where to look. How an entry is changed, saved and restored stays as built. This module adds where to look and what differs between the apps.

## Where servers are found (designed)

| App | Settings files |
| --- | --- |
| `Claude Code` | As built, including `.mcp.json` of the current project |
| `Claude Desktop` | Windows: `%APPDATA%\Claude\claude_desktop_config.json`, and `%LOCALAPPDATA%\Packages\Claude_*\LocalCache\Roaming\Claude\claude_desktop_config.json` for the packaged app. macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`. Linux: `$XDG_CONFIG_HOME/Claude/claude_desktop_config.json`, or `~/.config` if that is not set |
| `Cursor` | `~/.cursor/mcp.json`, and `.cursor/mcp.json` of the current project |

- An app without a settings file is skipped without a message. An app counts as found if at least one of its files exists.
- **One file under two names.** A program that Claude Desktop starts can see the packaged file under both Windows paths. Files that `os.SameFile` calls the same are read once, under the first path in the table.
- **Two different Claude Desktop files** are both read. The second one is shown as `Claude Desktop, packaged app`.
- `--app claude-code`, `claude-desktop` or `cursor` limits `on`, `off` and `status` to one app. Another value is an error, exit 2. It cannot be used with `--config`.
- `--config <file>` still reads only that file. If it is one of the files above, it is treated as that app.
- Servers in the files of Claude Desktop and Cursor get the id that `--config` gives them today, with scope `file`. So a server that was protected with `--config` stays protected, with its approvals.

## What differs between the apps (designed)

| | Claude Code | Claude Desktop | Cursor |
| --- | --- | --- | --- |
| Variables filled in to start a server for the review | `${NAME}`, `${NAME:-default}` | None, text stays as it is | `${env:NAME}`, `${userHome}`, `${workspaceFolder}`, `${workspaceFolderBasename}`, `${pathSeparator}`, `${/}` |
| Folder the server is started in | As built | The home folder | The current project, else the home folder |
| Shared project file | Private copy, as built | None | [Shown, not changed](#shared-cursor-servers-designed) |
| To use the guard | Reconnect with `/mcp`, or restart | Quit it completely and open it again | Restart it |

- The settings always keep the variables as they are. MCPstet fills them in only for the start during `guard on`.
- **Current project** for Cursor: go up from the current folder to the first one with `.cursor` or `.git`. The home folder never counts as a project, though it has a `.cursor`.
- `${workspaceFolder}` without a current project, an `${env:NAME}` that is not set, and an unknown `${...}` stop the start of that server: `its settings use ${env:TOKEN}, which is not set here`. The others go on.
- **`envFile`.** Cursor can load variables from a file. MCPstet does not read that file, because it holds secrets. It starts the server without it and says so: `This server also loads .env, which MCPstet did not read. If it fails or lists fewer tools, set those variables in this terminal and run mcpstet guard on again.`
- After the change, `guard on` prints one restart line for each app it changed.

## Shared Cursor servers (designed)

A project's `.cursor/mcp.json` is usually shared through Git, and Cursor documents no private entry that replaces a shared one. A guard in that file would break the server for teammates without MCPstet. So `guard status` and `guard on` list these servers as not protected: `it is in the project's shared .cursor/mcp.json; to protect it, move it to ~/.cursor/mcp.json, or run mcpstet guard on --config .cursor/mcp.json if only you use this file`.

An entry in that file that already runs the guard is shown with its real state, and `guard off` removes it.

## The same server in several apps (designed)

Each app's entry has its own approvals, because each starts its own server. To avoid reading one list three times, a first review looks for a protected server on this computer with the same command and arguments and the same names of environment variables, whose approved list has the same digest as the list just read. If there is one, the overview adds the note `Same list as "<name>" in <app>, which you approved.` Everything else about the review stays, including the typed name and opening dangerous items.

The digest covers all tools and the instructions, so the note never appears for a list that differs in any way.

## Commands and output (designed)

`guard on` lists what it found by app, then asks once and goes through the servers one at a time, as built:

```text
Claude Code
  tickets          npx -y @example/tickets-mcp
Claude Desktop
  files            npx -y @modelcontextprotocol/server-filesystem C:\Users\sam\Documents
Cursor
  nothing to protect

Not covered:
  Cursor, linear: it is remote, and the guard works with local commands only
```

- `guard status` groups servers the same way and names every app it looked for, with `not found` for a missing one. The last line becomes `Not checked: plugin servers, claude.ai connectors, Claude Desktop extensions and other apps.`
- `guard status --json` adds `app` to every server: `claude-code`, `claude-desktop`, `cursor` or `file` for `--config`.
- A name that several apps use needs the id, or `--app`. The error lists the ids and apps, as built.
- **No app found:** `No settings of Claude Code, Claude Desktop or Cursor on this computer.` and the paths it looked at. `status` and `on` exit 0.
- **`.mcp.json` without Claude Code's settings:** the servers are listed as not covered: `Claude Code has not been started on this computer, so there is no place for a private entry. Start it once and run this again.`

## Interfaces (designed)

```go
package clients

type App string // "claude-code", "claude-desktop", "cursor", "file"

// Find reads the settings of every app on this computer. A file that cannot be
// read is a Problem and does not stop the others.
func Find(cwd string) ([]*Settings, []Problem)

type Problem struct {
	App  App
	File string
	Err  error
}
```

`Settings` gets `App App`. `Load(file, cwd)` stays for `--config` and sets `App` by comparing the file with the known ones. `Server.Launch` uses the variables of its app.

## Failure handling (designed)

| Failure | What the user sees | State left |
| --- | --- | --- |
| One settings file is damaged or cannot be read | The file and the reason on stderr. The other apps go on, exit 3 at the end | That file unchanged |
| A settings file is a link | As built: refused before any server starts, for that file only | Unchanged |
| The app is open and writes its own copy of the settings later | `guard status` shows the server as not protected | Running `guard on` again is safe. It reviews the server again, which is one short screen if nothing changed |
| The packaged app's folder cannot be written | The reason, and that the server is not protected yet, exit 3 | Approvals saved, settings unchanged |

## Tests (designed)

| Case | Expected |
| --- | --- |
| Settings of all three apps, then `guard on` and `guard off` | Every file identical byte for byte |
| Each app missing, one damaged, one a link | The others are handled, exit codes as above |
| Two Windows paths for one file | One set of servers |
| Every Cursor variable, set, not set and unknown | Filled in, or refused by name. The settings keep the original text |
| `${HOME}` in Claude Desktop | Passed on as it is |
| `.cursor/mcp.json` in a project and in the home folder | Shown as shared, and read as the user's own |
| Same server in two apps, then with one word changed | Note shown, note not shown |
| Entry overwritten by the app, then `guard on` | Reviewed again. With an unchanged list the only item is how the server starts |

By hand, before release: protect one server in the real Claude Desktop and one in Cursor on Windows, restart the app, change the server, and see the tool held. Do the same with Claude Desktop on macOS. An app that was not checked this way is listed as `not tested yet` in the README.

## Open questions

- Which Windows path do we read for Claude Desktop? The table under [Where servers are found](#where-servers-are-found-designed) lacks the one that version 19.39161.7.0 uses, `%LOCALAPPDATA%\Claude-Data\claude_pzs8sxrjxfjjc\claude_desktop_config.json`. Neither path in the table had a file, and both folders held only a marker, `.user-data-left.claude_pzs8sxrjxfjjc`. Proposed: read `%LOCALAPPDATA%\Claude-Data\claude_*\claude_desktop_config.json` first, and skip an older folder that holds such a marker, because the app no longer reads it. This needs approval before 2b.

## Answered questions

- **Does the packaged Claude Desktop on Windows read a change that a normal terminal writes to its settings file, and does the change survive a restart?** Yes to both. Tried by hand on 2026-12-22 with Claude Desktop 19.39161.7.0 and MCPstet at commit 12ed687, from a terminal opened from the Start menu:
  - The file was `%LOCALAPPDATA%\Claude-Data\claude_pzs8sxrjxfjjc\claude_desktop_config.json`. It was the only settings file: the two paths in the table did not exist before or after, so there were no two names for one file to compare.
  - With the app closed, a harmless test server was added and protected with `mcpstet guard on --config <file>`. After the app was opened, the parent of the server's process was `mcpstet`, and the parent of that was Claude Desktop.
  - After the app was quit and opened again, the entry was still there and the server ran through the guard again.
  - `guard off` put the entry back, and the app went on with its own settings.
  - The app started the server twice each time it was opened. So two sessions of one server at once are normal there.

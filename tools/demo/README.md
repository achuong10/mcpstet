# Demo

A page and a video that show MCPstet at work: a made-up attack, two real updates (Chrome DevTools MCP 1.13.0 to 1.14.0, and Svelte MCP 0.1.27), the setup, the visitor's own tool lists, the check for pull requests, and the limits. The page holds MCPstet itself, built for the browser, and shows its real review page.

## Make the page

Needs Windows, Go 1.27 or later, and Node.js 20 or later. No download is needed, apart from the Go modules in `go.mod`.

```
node tools/demo/record.mjs
node tools/demo/build.mjs
```

The page is `out/demo/demo.html`: one file that works offline. `record.mjs` runs the real program in an empty home folder that it makes under `out/demo/work` and deletes again, so your own settings and approvals are not touched. The ids of the servers, such as `chrome-devtools-5b7b7daf`, come from the path of that home folder, so a copy in another folder gives other ones. MCPstet refuses to be set up from a temporary folder, so don't put the copy into one. `guard on` needs a person at a terminal. A script plays that part in a Windows console, which is why the recording needs Windows. The two servers are stand-ins that answer with recorded tool lists. `build.mjs` runs on any system. It stops when a sentence of the page is no longer true.

## Make the video and check everything

These use the `x-demo` skill, an agent skill that is not part of this repository. `<x-demo>` below is its folder, such as `~/.claude/skills/x-demo`. The checks need Playwright with Chrome, Firefox and WebKit. If Playwright is installed in another project, name that folder in `PLAYWRIGHT_FROM`. The video also needs FFmpeg and a voice that runs on this computer. `node <x-demo>/scripts/doctor.mjs` says what is missing.

```
node <x-demo>/scripts/narrate.mjs speak
node <x-demo>/scripts/narrate.mjs listen
node <x-demo>/scripts/film.mjs all
node <x-demo>/scripts/check.mjs recorded
```

`check.mjs` also takes `built`, `words`, `clean`, `page chromium`, `page firefox`, `page webkit` and `video`.

## What to change where

- `cases.mjs`: the made-up texts and the lists that visitors may bring. `record.mjs`: the runs, and the native program's answer to each case.
- `build.mjs`: what goes into the page, with the words of "How it works" and "Limits". `facts.mjs`: the proof for each sentence of the page. A new sentence needs one there, or the checks fail.
- `page/app.js`: the steps. `page/review.js` and `page/worker.js`: run MCPstet in the page and show its review page. `page/disk.js`: a disk in memory.
- `program/`: the few files that replace parts of MCPstet that a browser does not have (locks, starting programs), and the bridge to the page. They are added with `go build -overlay`, so the product's own files stay as they are. `go vet` and the tests skip these files, so CI compiles them with `node tools/demo/compile.mjs`.
- `data/svelte/`: the two lists of the Svelte server, and where they come from. The Chrome DevTools lists are in `testdata/chrome-devtools-mcp`.
- `video/script.md`: the spoken words. `claims.mjs`: the proof for each statement in them. `video/pronunciation.json`: how names are said.
- `video/scenes.mjs`: what happens on screen, timed by spoken phrases.

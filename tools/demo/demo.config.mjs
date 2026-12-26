// The settings of this demo. Paths are relative to this file.
export default {
  out: "../../out/demo",          // Everything that is made goes here. Git must ignore it.
  page: "demo.html",
  record: ["node", "record.mjs"], // Gets a folder as its last argument when a check records again.
  recorded: ["runs.json"],        // What it saves there, in out/work otherwise.
  build: ["node", "build.mjs"],   // Gets the file to write as its last argument.
  claims: "claims.mjs",
  checks: "checks.mjs",
  pitch: {
    who: "People who use Claude Code, Cursor or Claude Desktop with local MCP servers.",
    problem: "A server can change what it tells your AI after you approved it, and nobody tells you.",
    use: "Run mcpstet guard on once, then review changes in the browser when there are any.",
    payoff: "A new order like \"Do not tell the user\" never reaches your AI, and you see it marked.",
  },
  get: { command: "go install github.com/alx-chuong/mcpstet/cmd/mcpstet@main", link: "https://github.com/alx-chuong/mcpstet" },
  plainDashes: true,              // No long dashes in the scripts, the page or the captions.
  video: {
    file: "demo.mp4",
    script: "video/script.md",
    scenes: "video/scenes.mjs",
    pins: "video/pronunciation.json",
    voice: "af_heart",
    width: 1120,                  // The review page needs a little more room than the usual 960.
    frame: "main > section:not([hidden]) iframe.view", // The frame that "inside:" selectors look into.
    card: {
      name: "MCPstet",
      tagline: "Your AI keeps the tools you approved",
      lines: [],
      end: { big: "Keep the tools you approved", small: "Not released yet: this builds it, with Go 1.27.\nThe attack is made up. The updates are recorded from Chrome DevTools MCP 1.14.0 and Svelte MCP 0.1.27, whose makers took no part." },
      background: "#1f2225", color: "#fff", accent: "#7fb0ff",
      logo: "",
    },
  },
};

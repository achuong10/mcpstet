// What each step shows. core.js holds the shared parts, and review.js runs MCPstet.
Demo.load("data").then(async data => {
  const { $, el } = Demo, { approved, attack, reworded, harmless } = data.words;
  await Demo.work(Guard.prepare());
  const badge = (kind, text) => el("span", { className: "state " + kind, textContent: text });
  // Marks one part of a text, if it is there.
  const marked = (text, mark) => { const at = mark ? text.indexOf(mark) : -1; return at < 0 ? [text] : [text.slice(0, at), el("mark", { textContent: mark }), text.slice(at + mark.length)]; };
  const words = (text, mark) => el("p", { className: "words" }, ...marked(text, mark));
  const small = () => matchMedia("(max-width: 900px)").matches;
  // On a small screen the review comes below, where a visitor does not see it.
  const reveal = node => { if (small()) node.scrollIntoView({ block: "start", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" }); };
  const pressed = (chips, on) => { for (const c of chips) c.setAttribute("aria-pressed", String(c === on)); };
  // The page connects again after a decision, as an app does later.
  const approvedText = "The new text, once your app reads the list again";
  const comparing = into => into.replaceChildren(el("h2", { textContent: "What your AI gets" }), words("Comparing the lists. A long one takes a while."));
  const problem = (into, error) => into.replaceChildren(el("h2", { textContent: "MCPstet could not read that" }), words(error));
  const named = (gets, name) => gets.tools.find(t => t.name === name);
  // The first time a step opens. A review that is under way, or finished, stays when the visitor comes back.
  const once = act => { let done = false; return () => { if (!done) { done = true; act(); } }; };

  // ---- A made-up server, and the visitor's own words for it ----
  const list = (text, inputs) => JSON.stringify({ tools: data.tickets.map(t => (t.name !== "read_ticket" ? t : { ...t, description: text, inputSchema: { ...t.inputSchema, properties: { ...t.inputSchema.properties, ...inputs } } })) });
  const copy = { copy_to: { type: "string" } };
  let inputs = copy;
  const attackReview = Guard.review($("attack-view"), ({ gets, error, decided, waiting }) => {
    const into = $("attack-gets");
    if (waiting) return comparing(into);
    if (error) return problem(into, error);
    const tool = named(gets, "read_ticket"), frozen = gets.refused.includes("read_ticket"), same = gets.state === "passed";
    into.replaceChildren(el("h2", { textContent: "What your AI gets" }), words(tool.description),
      frozen ? badge("stop", "Still your text. The tool is frozen") : same ? badge("", decided ? approvedText : "Nothing changed") : badge("", "Still your text. The tool keeps working"));
  });
  const update = () => attackReview.open({ server: "tickets", package: "tickets-mcp", approved: list(approved, {}), sent: list($("attack-says").value, inputs), was: "", now: "" });
  const examples = [["The attack", attack, copy], ["Same aim, softer words", reworded, copy], ["A harmless change", harmless, {}]].map(([label, text, more]) => el("button", { type: "button", className: "chip", textContent: label, onclick: () => { fill(text, more); send(); } }));
  const about = () => { $("attack-more").textContent = inputs === copy ? "It also adds an input, copy_to." : "It adds no input."; pressed(examples, examples[[attack, reworded, harmless].indexOf($("attack-says").value)]); };
  const fill = (text, more) => { $("attack-says").value = text; inputs = more; about(); };
  const send = () => { reveal($("attack-view").parentElement); return update(); };
  $("attack-was").textContent = approved;
  $("attack-examples").append(...examples);
  $("attack-says").oninput = about;
  $("attack-form").onsubmit = e => { e.preventDefault(); send(); };
  fill(attack, copy);

  // ---- Real updates ----
  const real = data.updates.map(u => ({ ...u, chip: el("button", { className: "chip", textContent: u.label, onclick: () => { choose(u); reveal($("updates-view").parentElement); } }) }));
  let chosen = null;
  const part = (lists, u) => { const tool = lists.find(t => t.name === u.tool); return u.input ? tool.inputSchema.properties[u.input].description : tool.description; };
  const realReview = Guard.review($("updates-view"), ({ gets, error, waiting }) => {
    if (waiting) return comparing($("updates-gets"));
    if (error) return problem($("updates-gets"), error);
    const now = part(gets.tools, chosen), is = now === part(JSON.parse(chosen.sent).result.tools, chosen);
    $("updates-gets").replaceChildren(el("h2", { textContent: "What your AI gets" }), words(now, chosen.marks?.[is ? 1 : 0]), badge("", is ? approvedText : "Still your text. The tool keeps working"));
  });
  function choose(u) {
    chosen = u;
    pressed(real.map(r => r.chip), real.find(r => r.id === u.id).chip);
    $("updates-tool").replaceChildren("The server now says, in ", el("code", { textContent: u.tool }));
    $("updates-says").replaceChildren(...marked(part(JSON.parse(u.sent).result.tools, u), u.marks?.[1]));
    $("updates-about").textContent = u.about;
    $("updates-gets").replaceChildren();
    return realReview.open(u);
  }
  $("updates-examples").append(...real.map(r => r.chip));

  // ---- Setting it up, recorded ----
  Demo.recorded($("setup-term"), data.runs.on, { button: "Run", timed: false, why: "The servers were stand-ins, and a script approved. A page can't start servers or change settings." });
  const side = { settings: el("div", { className: "col" }), status: el("div", { className: "term" }), first: el("div", { className: "box" }) };
  const before = el("pre", { className: "json", textContent: data.settings.before, tabIndex: 0 }), after = el("pre", { className: "json", tabIndex: 0 });
  const [start, rest] = data.settings.after.split(data.settings.added);
  after.append(start, el("mark", { textContent: data.settings.added }), rest);
  side.settings.append(el("p", { className: "small muted", textContent: "Claude Code's own settings file, before and after. \"mcpstet guard off --all\" takes the guard out again." }), before, after);
  Demo.recorded(side.status, data.runs.status, { timed: false, why: "Exit 1 says that something waits. It reads your apps' settings, which a page can't do." });
  side.first.append(el("h2", { textContent: "The first review" }), el("p", { textContent: "You see every tool once before it is protected. This is what MCPstet marked in the two servers:" }),
    ...data.first.flatMap(r => [el("h3", { textContent: r.title }), el("ul", {}, ...r.risks.map(t => el("li", { textContent: t })))]));
  const tabs = [["What it changes", "settings"], ["The first review", "first"], ["After an update", "status"]].map(([label, id]) => el("button", { className: "chip", textContent: label, onclick: e => { pressed(tabs, e.currentTarget); $("setup-side").replaceChildren(side[id]); } }));
  $("setup-examples").append(...tabs);
  tabs[0].click();

  // ---- The visitor's own lists ----
  const own = {};
  for (const id of ["before", "after"]) {
    const box = $("yours-" + id), file = $(`yours-${id}-file`);
    box.value = data.yours[id];
    // A file goes in as it is, so that its encoding counts too. Typing makes it a text again.
    box.oninput = () => delete own[id];
    file.onchange = () => Demo.work((async () => {
      if (!file.files.length) return;
      const bytes = new Uint8Array(await file.files[0].arrayBuffer());
      box.value = new TextDecoder(bytes[0] === 0xff && bytes[1] === 0xfe ? "utf-16le" : "utf-8").decode(bytes);
      own[id] = bytes;
      file.value = "";
    })());
  }
  const ownReview = Guard.review($("yours-view"), ({ gets, error, decided, waiting }) => {
    const into = $("yours-gets");
    if (waiting) return comparing(into);
    if (error) return problem(into, error + ".");
    const n = gets.held.length, f = gets.frozen.length, gone = gets.gone.length, count = (n, what) => `${n} ${n === 1 ? what : what + "s"}`;
    // The guard passes on that a tool is gone, so the page has to say it.
    const less = gone ? ` ${count(gone, "tool")} ${gone === 1 ? "is" : "are"} gone: ${gets.gone.slice(0, 3).join(", ")}${gone > 3 ? ` and ${gone - 3} more` : ""}. MCPstet passes that on without asking.` : "";
    into.replaceChildren(el("h2", { textContent: "What your AI gets" }),
      words((gets.state !== "passed" ? `${count(gets.tools.length, "tool")}, as you approved ${gets.tools.length === 1 ? "it" : "them"}.` : decided ? "The new list, once your app reads it again." : gone ? "The new list. It has nothing new in it." : "The list as it is. Nothing changed.") + less),
      gets.state === "passed" ? "" : badge(f ? "stop" : "", `${n} ${n === 1 ? "change waits" : "changes wait"}${f ? `, ${f} of them frozen` : ""}`));
  });
  const compare = () => ownReview.open({ server: "my-server", package: "my-server", approved: own.before ?? $("yours-before").value, sent: own.after ?? $("yours-after").value, was: "", now: "" });
  $("yours-form").onsubmit = e => { e.preventDefault(); reveal($("yours-view").parentElement); compare(); };

  // ---- The check in a pull request, live ----
  const terminal = Demo.live({ program: Guard.commands(), shown: ["mcpstet"], idle: "Pick a pull request." });
  const files = state => ({ "chrome-devtools.json": data.updates[0][state === "same" ? "approved" : "sent"], ".mcpstet/chrome-devtools.json": data.baseline });
  const ask = (state, ...args) => terminal.ask([...args.slice(0, 1), "chrome-devtools.json", "--name", "chrome-devtools", ...args.slice(1)], files(state));
  $("ci-asks").append(...[["A pull request with a new list", "changed", "verify"], ["One with the same list", "same", "verify"], ["What exactly changed?", "changed", "diff"]].map(([label, ...rest]) => el("button", { className: "chip", textContent: label, onclick: () => ask(...rest) })));
  // On a small screen an answer would scroll the page past the step's title.
  const firstAsk = once(() => { if (!small()) ask("changed", "verify"); });
  $("ci-workflow").textContent = data.workflow;

  // ---- How it works, with the attack's own messages ----
  const stage = data.stages.map(s => ({ ...s, button: el("button", { onclick: () => { pick(s.id); reveal($("how-stage")); } }, el("strong", { textContent: s.label }), el("span", { className: "small muted", textContent: s.short })) }));
  function pick(id) {
    const s = stage.find(x => x.id === id), code = el("pre", { className: "json", tabIndex: 0 });
    pressed(stage.map(x => x.button), s.button);
    code.append(...marked(s.code, s.mark));
    $("how-stage").replaceChildren(el("div", { className: "box" }, el("h2", { textContent: s.title }), ...s.text.map(t => el("p", { textContent: t }))), code);
  }
  $("how-pipe").append(...stage.map(s => el("li", {}, s.button)));
  pick(stage[0].id);

  // ---- Limits ----
  const card = ({ title, items }) => el("div", { className: "card" }, el("h2", { textContent: title }), el("dl", {}, ...items.flatMap(([k, v]) => [el("dt", { textContent: k }), el("dd", { textContent: v })])));
  $("limits").append(...data.limits.map(card));

  Demo.start({
    sources: data.sources,
    get: data.get,
    steps: [
      ["attack", "The attack", "A server changed its tool. MCPstet asks you first.", "MCPstet sits between Claude Code, Cursor or Claude Desktop and your local MCP servers. When a server changes the text of its tools, the change waits for you. This server is made up. The check and the review are real.", once(update)],
      ["updates", "Real updates", "Real servers change their words too", "Two recorded updates of public servers. Read the review, then approve it or not, and see what your AI gets.", once(() => choose(real[0]))],
      ["setup", "Set it up", "One command sets it up", "It finds the local servers of Claude Code, Claude Desktop and Cursor, and shows you their tools once. Limits says what it leaves out.", () => {}],
      ["yours", "Your server", "Try it with your own server", "Paste two saved tool lists, or open two files. No list yet? The scripts in MCPstet's repository save one, as docs/EXPORT.md explains.", once(compare)],
      ["ci", "In CI", "Your team can check it in every pull request", "Save the server's tool list in your repository. The check never contacts the server. When the saved list changes, it fails until somebody approves the change. Released, in version 0.1.0.", () => { terminal.show($("ci-term")); firstAsk(); }],
      ["how", "How it works", "It sits between the app and the server", "Follow the attack from the first step through each stage.", () => {}],
      ["limits", "Limits", "What it doesn't do", "Worth knowing before you rely on it.", () => {}],
    ],
  });
}).catch(Demo.failed);

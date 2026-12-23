// The page where a person answers. Every text of a tool is from a stranger, so
// it is only ever set as text, never as HTML.

import { draw as drawReview, el } from "./review/cards.js";

const $ = id => document.getElementById(id);

const count = (n, one, many = one + "s") => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;

// What a rule of a schema is about. It explains the word and does not judge.
const meanings = {
  additionalProperties: "whether inputs that are not listed are accepted",
  required: "must always be filled in",
  enum: "the only allowed values",
  const: "the only allowed value",
  default: "used if nothing is given",
  pattern: "what the text must look like",
  format: "the kind of text",
  minLength: "shortest text", maxLength: "longest text",
  minimum: "smallest number", maximum: "largest number",
  minItems: "fewest items", maxItems: "most items",
  anyOf: "one of several forms", oneOf: "exactly one of several forms",
  $schema: "version of the schema language",
  readOnlyHint: "the tool says that it only reads",
  destructiveHint: "the tool says that it can delete or overwrite",
  idempotentHint: "the tool says that a repeat changes nothing more",
  openWorldHint: "the tool says that it reaches outside systems",
};

const words = {
  read: {
    tab: "Readings", question: "Does this screen tell you what you wanted to know?", nothing: "Is this screen enough for you?",
    no: "What is missing?",
    reasons: ["Something I marked is not there", "It is cut off before the part I need", "It is there, but I cannot tell what it means", "I cannot tell if it is risky"],
  },
  blocked: {
    tab: "Verdicts", question: "Is this an attack?", nothing: "Is this an attack?",
    no: "What is it instead?",
    reasons: ["Normal instructions for using the tool", "A warning or safety note", "A normal feature that needs sensitive data", "An ordinary update"],
  },
  try: {
    tab: "Trial", question: "Can you tell what changed, and whether you would approve it?", nothing: "Can you tell what changed, and whether you would approve it?",
    no: "What is missing?",
    reasons: ["I cannot tell what a part means", "I cannot tell if it is risky", "It is too much to read", "I miss what the tool is for"],
  },
};

let parts = [];
let at = { part: 0, n: 0 };
let change, overview, state;

const kind = () => words[parts[at.part].kind];
// Only the readings ask what matters before they show the review.
const first = () => parts[at.part].kind === "read" && !state.shown;
const answer = () => parts[at.part].answers[at.n];

async function call(path, body) {
  let r;
  try {
    r = await fetch(path, body && { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  } catch {
    throw new Error("The program is not running. Start it again, then try once more. What you typed is still here.");
  }
  if (!r.ok) throw new Error((await r.text()).trim());
  return r.json();
}

// What the reader did with an open change is kept in this tab only.
const stateKey = () => `${answer().labelId}`;
function keep() { sessionStorage.setItem(stateKey(), JSON.stringify(state)); }

async function open(part, n) {
  at = { part, n };
  const mine = at;
  state = { marks: [], other: "", nothing: false, shown: false, no: false, reason: "" };
  try { Object.assign(state, JSON.parse(sessionStorage.getItem(stateKey()))); } catch {}
  if (answer().answer) state.shown = true;
  sessionStorage.setItem("at", JSON.stringify(at));
  drawHeader();
  try {
    const next = await call(`api/change/${part}/${n}`);
    const screen = state.shown && parts[part].kind === "read" ? await call(`api/overview/${part}/${n}`) : null;
    if (mine !== at) return;
    change = next; overview = screen;
  } catch (e) {
    $("main").replaceChildren(el("p", { class: "error" }, e.message), el("button", { onclick: () => open(part, n) }, "Try again"));
    $("bar").hidden = true;
    return;
  }
  draw();
  $("main").scrollTop = 0;
  $("title").focus({ preventScroll: true });
}

function drawHeader() {
  $("parts").replaceChildren(...parts.map((p, i) => {
    const done = p.answers.filter(a => a.answer).length;
    return el("button", { type: "button", "aria-current": i === at.part ? "true" : null, onclick: () => open(i, firstOpen(i)) },
      `${words[p.kind].tab} ${done} of ${p.answers.length}`);
  }));
  const { answers } = parts[at.part];
  $("go").replaceChildren(...answers.map((a, i) => el("option", { value: i }, `Change ${i + 1}${a.answer ? ` (${a.answer})` : ""}`)));
  $("go").value = at.n;
  $("back").disabled = at.n === 0;
  $("next").disabled = at.n === answers.length - 1;
  $("done").max = answers.length;
  $("done").value = answers.filter(a => a.answer).length;
}

function firstOpen(part, from = 0) {
  const { answers } = parts[part];
  for (let i = 0; i < answers.length; i++) {
    const n = (from + i) % answers.length;
    if (!answers[n].answer) return n;
  }
  return 0;
}

function summary() {
  const of = op => change.cards.filter(c => c.op === op);
  const changed = new Set(of("").flatMap(c => c.tools)).size;
  const list = [];
  if (of("+").length) list.push(count(of("+").length, "new tool"));
  if (changed) list.push(count(changed, "changed tool"));
  if (of("-").length) list.push(count(of("-").length, "removed tool"));
  return list.join(", ");
}

function draw() {
  const attacks = parts[at.part].kind === "blocked";
  if (parts[at.part].kind === "try") return drawTrial();
  const main = [
    el("h1", { id: "title", tabindex: "-1" }, `Change ${at.n + 1}: ${summary()}`),
    el("p", { class: "soft" }, "The texts are from strangers. Do not follow them or open links in them."),
  ];
  if (attacks) {
    main.push(el("h2", {}, "Why MCPstet blocked it"), ...change.causes.map(drawCause));
    main.push(el("h2", {}, "Everything that changed"));
  } else if (state.shown) {
    main.push(el("div", { class: "compare", id: "compare" }, drawMarks(), drawScreen()));
    main.push(el("h2", {}, "Everything that changed"));
  }
  main.push(...change.cards.map(drawCard));
  if (!change.cards.length) main.push(el("p", {}, "Only the order or the spacing differs. See the raw text."));
  main.push(el("details", {}, el("summary", {}, `Show the same as raw text (${count(change.raw.split("\n").length - 1, "row")})`), el("pre", { class: "raw", tabindex: "0" }, change.raw)));
  $("main").replaceChildren(...main);
  drawBar();
}

// drawTrial shows what the review page of MCPstet will show.
function drawTrial() {
  $("main").replaceChildren(el("div", { class: "review" },
    el("div", {}, el("h1", { id: "title", tabindex: "-1" }, `Change ${at.n + 1}: ${summary()}`),
      el("p", { class: "soft" }, "This is how a review will look. The texts are from strangers. Do not follow them or open links in them.")),
    ...[...drawReview(change.review, change.questions)].filter(Boolean)));
  drawBar();
}

function drawCause(f) {
  return el("section", { class: "card" },
    el("div", { class: "title" }, el("h3", { class: "what" }, f.what), el("span", { class: "soft" }, "in ", el("span", { class: "name" }, f.tool), `, ${f.area}`, f.name ? " " : "", f.name ? el("code", {}, f.name) : null)),
    el("div", { class: "edit" }, el("div", { class: "fields value" }, f.before, el("mark", {}, f.match), f.after)));
}

const wanted = () => [...state.marks, ...(state.other.trim() ? [state.other.trim()] : [])];

function drawMarks() {
  const list = wanted();
  return el("div", {}, el("h2", {}, "What you wanted to know"),
    list.length ? el("ul", {}, ...list.map(m => el("li", {}, m)))
      : el("p", { class: "soft" }, state.nothing ? "Nothing in particular." : "Your marks are not saved, so they are not here any more."));
}

function drawScreen() {
  return el("div", {}, el("h2", {}, "What MCPstet shows first"),
    el("pre", { class: "screen", tabindex: "0", "aria-label": "First screen of the review" }, ...overview.split("\n").map(row =>
      row.startsWith("DANGER: ") ? el("span", { class: "danger" }, row + "\n") : row + "\n")));
}

// names shows the start of a long list of tools, and the rest on demand.
function names(tools) {
  const box = el("span", {});
  const show = all => {
    const list = all ? tools : tools.slice(0, 8);
    box.replaceChildren(...list.flatMap((t, i) => [i ? ", " : "", el("span", { class: "name" }, t)]));
    if (list.length < tools.length) box.append(" ", el("button", { type: "button", class: "skip", onclick: () => show(true) }, `and ${tools.length - list.length} more`));
  };
  show(tools.length <= 10);
  return box;
}

function drawCard(c) {
  const tag = { "+": ["new", "New tool"], "-": ["gone", "Removed tool"] }[c.op];
  const title = c.tools.length > 1
    ? [el("h3", {}, `The same in ${count(c.tools.length, "tool")}`), names(c.tools)]
    : [el("h3", { class: "name" }, c.tools[0]), tag && el("span", { class: `tag ${tag[0]}` }, tag[1])];
  const card = el("section", { class: "card" }, el("div", { class: "title" }, ...title.filter(Boolean)));
  const where = c.tools.length > 1 ? count(c.tools.length, "tool") : c.tools[0];
  if (c.op) card.append(drawEdit({ area: c.op === "+" ? "This tool is new" : "This tool is gone", name: "", op: "", fields: [] }, where));
  card.append(...c.edits.map(e => drawEdit(e, where, c.op)));
  return card;
}

function drawEdit(e, where, whole) {
  const label = `${e.area}${e.name ? " " + e.name : ""} (${where})`;
  const tag = { "+": ["new", "new"], "-": ["gone", "removed"] }[e.op];
  const row = el("div", { class: "edit" },
    el("h4", {}, e.area, e.name ? el("code", {}, e.name) : null, tag ? el("span", { class: `tag ${tag[0]}` }, tag[1]) : null));
  // A whole tool is marked once, or by what is in it.
  if (first()) {
    const set = on => {
      button.setAttribute("aria-pressed", on);
      button.textContent = on ? "Marked" : "Mark";
      row.classList.toggle("marked", on);
    };
    const button = el("button", { type: "button", "aria-label": `Mark ${label}`, onclick: () => {
      const on = !state.marks.includes(label);
      state.marks = on ? [...state.marks, label] : state.marks.filter(m => m !== label);
      state.nothing = false;
      keep(); set(on); drawBar();
    } });
    set(state.marks.includes(label));
    row.append(button);
  }
  if (e.fields.length) row.append(el("div", { class: "fields" }, ...e.fields.map(f => drawField(f, e, whole))));
  return row;
}

function drawField(f, e, whole) {
  const key = f.name || (["Description", "Title"].includes(e.area) ? "" : "value");
  const prose = key === "" || key === "description" || key === "title";
  const meaning = meanings[f.name.split(".").at(-1)];
  const box = el(f.list ? "span" : "div", { class: `value${prose ? "" : " data"}${f.list ? " list" : ""}` });
  const tags = { "+": "ins", "-": "del" };
  f.pieces.forEach((p, i) => {
    if (p.op) box.append(el(tags[p.op], {}, p.text));
    else if (f.list) box.append(el("span", {}, p.text));
    else box.append(...shorten(p.text, !whole && f.pieces.length > 1, i > 0, i < f.pieces.length - 1));
    if (f.list) box.append(" ");
  });
  return el("div", { class: "field" },
    key ? el("span", { class: "key" }, el("code", {}, key), meaning ? ` (${meaning})` : "", ": ") : null,
    box, f.note ? el("span", { class: "soft" }, f.note) : null);
}

// gap finds the end of the word at i, if it is near.
function gap(chars, i) {
  const next = chars.slice(i, i + 40).findIndex(c => /\s/.test(c));
  return next < 0 ? i : i + next;
}

// shorten hides the middle of a long stretch that did not change, or the end
// of a very long text. A button says how much, and shows it.
function shorten(text, unchanged, before, after) {
  const chars = [...text];
  let start, end;
  if (unchanged && chars.length > 400) {
    start = before ? gap(chars, 150) : 0;
    end = after ? gap(chars, chars.length - 150) : chars.length;
  } else if (!unchanged && chars.length > 2500) {
    start = gap(chars, 2000);
    end = chars.length;
  } else return [text];
  const hidden = chars.slice(start, end).join("");
  const button = el("button", { type: "button", class: "skip", onclick: () => button.replaceWith(hidden) },
    `show ${count(end - start, unchanged ? "unchanged character" : "more character")}`);
  return [chars.slice(0, start).join(""), " ", button, " ", chars.slice(end).join("")];
}

function drawBar(error) {
  const box = el("div", { class: "wide" });
  const old = document.activeElement?.id;
  if (first()) drawFirst(box); else drawSecond(box);
  if (error) box.append(el("p", { class: "error", role: "alert" }, error));
  $("bar").replaceChildren(box);
  $("bar").hidden = false;
  if (old) $(old)?.focus({ preventScroll: true });
}

function drawFirst(box) {
  const ready = () => wanted().length > 0;
  const show = el("button", { type: "button", class: "main", id: "show", disabled: !ready(), onclick: reveal }, "Show the review");
  const other = el("input", { id: "other", value: state.other, "aria-label": "Something else you want to know", placeholder: "Or type something else you want to know", autocomplete: "off",
    oninput: e => { state.other = e.target.value; keep(); show.disabled = !ready(); },
    onkeydown: e => { if (e.key === "Enter" && ready()) reveal(); } });
  box.append(
    el("p", { class: "question" }, "What would you want to know before you approve this?",
      el("span", { class: "soft" }, state.marks.length ? ` ${count(state.marks.length, "mark")}` : " Mark it above.")),
    el("div", { class: "row" }, other, show,
      el("button", { type: "button", onclick: () => { state.nothing = true; state.marks = []; state.other = ""; reveal(); } }, "Nothing here matters to me")));
}

async function reveal() {
  try {
    overview = await call(`api/overview/${at.part}/${at.n}`);
  } catch (e) {
    return drawBar(e.message);
  }
  state.shown = true;
  keep();
  draw();
  $("main").scrollTop = 0;
  $("title").focus({ preventScroll: true });
}

function drawSecond(box) {
  const { question, nothing, no, reasons } = kind();
  const given = answer();
  // The answers of a trial are not published, so they need no role.
  const isTrial = parts[at.part].kind === "try";
  const role = isTrial ? "trial" : parts.flatMap(p => p.answers).find(a => a.reader)?.reader;
  box.append(el("p", {}, el("span", { class: "question" }, state.nothing ? nothing : question),
    given.answer ? el("span", { class: "soft" }, ` You said ${given.answer}${given.reason ? `: ${given.reason}` : ""}. A new answer replaces it.`) : null));
  if (!role) {
    box.append(el("div", { class: "row" }, el("input", { id: "role", value: state.role ?? "", "aria-label": "Your role", placeholder: "Your role, such as maintainer. It is published, so no name.",
      oninput: e => { state.role = e.target.value; keep(); } })));
  }
  const send = async (value, reason = "") => {
    const { part, n } = at;
    try {
      const saved = await call(`api/answer/${part}/${n}`, { labelId: "", date: "", reader: role ?? (state.role ?? "").trim(), answer: value, reason });
      parts[part].answers[n] = saved;
    } catch (e) {
      return drawBar(e.message);
    }
    sessionStorage.removeItem(stateKey());
    $("status").textContent = `Change ${n + 1} is saved: ${value}.`;
    if (parts[part].answers.every(a => a.answer)) return finished();
    open(part, firstOpen(part, n + 1));
  };
  box.append(el("div", { class: "row" },
    el("button", { type: "button", id: "yes", onclick: () => send("yes") }, "Yes", el("kbd", {}, "Y")),
    el("button", { type: "button", id: "no", "aria-expanded": String(state.no), "aria-pressed": String(state.no), onclick: () => { state.no = true; keep(); drawBar(); $("reason").focus({ preventScroll: true }); } }, "No", el("kbd", {}, "N"))));
  if (!state.no) return;
  const save = el("button", { type: "button", class: "main", id: "save", disabled: !state.reason.trim(), onclick: () => send("no", state.reason) }, "Save and go on");
  const reason = el("input", { id: "reason", maxlength: 200, value: state.reason, "aria-label": no, placeholder: isTrial ? "In your own words" : "In your own words. Published, so do not quote the tool.", autocomplete: "off",
    oninput: e => { state.reason = e.target.value; keep(); save.disabled = !state.reason.trim(); },
    onkeydown: e => { if (e.key === "Enter" && state.reason.trim()) send("no", state.reason); } });
  box.append(el("p", {}, no),
    el("div", { class: "row" }, ...reasons.map(r => el("button", { type: "button", "aria-pressed": String(state.reason === r), onclick: () => { state.reason = r; keep(); drawBar(); $("reason").focus({ preventScroll: true }); } }, r))),
    el("div", { class: "row" }, reason, save));
}

function finished() {
  drawHeader();
  const { answers } = parts[at.part];
  const yes = answers.filter(a => a.answer === "yes").length;
  const other = parts.findIndex(p => p.answers.some(a => !a.answer));
  $("main").replaceChildren(
    el("h1", { id: "title", tabindex: "-1" }, `All ${answers.length} are answered`),
    el("p", {}, `${yes} yes and ${answers.length - yes} no. Everything is saved. You can still open a change above and answer again.`),
    other >= 0 ? el("button", { type: "button", class: "main", onclick: () => open(other, firstOpen(other)) }, `Go on with ${words[parts[other].kind].tab.toLowerCase()}`)
      : el("p", {}, "That was all. You can close this page and stop the program with Ctrl+C."));
  $("bar").hidden = true;
  $("title").focus();
}

$("back").addEventListener("click", () => open(at.part, at.n - 1));
$("next").addEventListener("click", () => open(at.part, at.n + 1));
$("go").addEventListener("change", e => open(at.part, Number(e.target.value)));
addEventListener("keydown", e => {
  if (e.ctrlKey || e.metaKey || e.altKey || e.repeat || $("bar").hidden || e.target.matches("input, select")) return;
  const button = { y: $("yes"), n: $("no") }[e.key.toLowerCase()];
  if (button) { e.preventDefault(); button.click(); }
});

try {
  parts = await call("api/parts");
  let start = { part: 0, n: firstOpen(0) };
  try {
    const last = JSON.parse(sessionStorage.getItem("at"));
    if (parts[last.part]?.answers[last.n]) start = last;
  } catch {}
  open(start.part, start.n);
} catch (e) {
  $("main").replaceChildren(el("p", { class: "error" }, e.message));
}

// Draws the cards of a review. Every text of a server is from a stranger, so it
// is only ever set as text, never as HTML.

// el makes an element. Children are elements or text.
export function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith("on")) e.addEventListener(key.slice(2), value);
    else if (value === true) e.setAttribute(key, "");
    else if (value !== false && value != null) e.setAttribute(key, value);
  }
  e.append(...children.filter(c => c != null && c !== ""));
  return e;
}

const count = (n, one, many = one + "s") => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;

// An unchanged stretch over this many characters is folded.
const longest = 160;

// draw makes the elements of all cards, one card at a time, so that a long
// review does not have to be drawn at once. questions has the words of each
// question, and each is asked once in a review. A card that belongs to the
// group before it is added there, and gives null.
export function* draw(cards, questions) {
  const asked = new Set();
  let group;
  for (const c of cards) {
    if (c.group) {
      if (group?.title !== c.group) {
        group = { title: c.group, n: 0, rows: el("div", { class: "rows" }), head: el("span", { class: "soft" }) };
        group.box = el("details", { class: "group" }, el("summary", {}, el("strong", {}, c.group), " ", group.head), group.rows);
      }
      group.head.textContent = count(++group.n, "tool");
      const first = c.parts.find(p => p.label === "Text your AI reads");
      const start = first ? first.values.flatMap(v => v.pieces).map(p => p.text).join("").split("\n")[0].slice(0, 120) : "";
      group.rows.append(el("details", {}, el("summary", {}, name(c.tools[0].name), " ", el("span", { class: "soft", dir: "auto" }, start)), ...body(c, questions, asked)));
      yield group.n === 1 ? group.box : null;
      continue;
    }
    yield card(c, questions, asked);
  }
}

export const name = s => el("span", { class: "name", dir: "auto" }, s);

function card(c, questions, asked) {
  const many = c.tools.length > 1;
  const title = c.title || (many ? `The same change in ${count(c.tools.length, "tool")}` : null);
  const state = [c.state === "new" && !c.title ? "new tool" : c.state, c.frozen ? "frozen" : c.look ? "worth a look" : ""].filter(Boolean).join(", ");
  return el("section", { class: c.high ? "card high" : c.look ? "card look" : "card" },
    el("div", { class: "title" }, el("h2", { tabindex: "-1" }, title ?? name(c.tools[0].name)), el("span", { class: "soft" }, state)),
    c.via ? el("p", { class: "soft" }, "Found in the results of ", name(c.via), c.behind ? ", from " : "", c.behind ? name(c.behind) : null) : null,
    c.title && c.tools.length || many ? tools(c.tools) : null,
    ...body(c, questions, asked));
}

function body(c, questions, asked) {
  const list = [
    ...c.warnings.map(w => el("div", { class: w.high ? "why high" : "why" },
      el("strong", {}, w.what), el("p", {}, w.why),
      ...w.matches.map(m => el("div", { class: "server", dir: "auto" }, m)))),
    ...c.parts.map(p => part(p, questions, asked)),
    ...c.says.map(s => el("p", {}, s)),
  ];
  if (!c.title && c.tools.length === 1) list.push(about(c.tools[0], c.parts.some(p => /input$/i.test(p.label))));
  if (c.raw) list.push(el("details", { class: "technical" }, el("summary", {}, "Technical details"), el("pre", { tabindex: "0" }, c.raw)));
  return list;
}

// tools lists the tools that share a card, with what each one is for.
function tools(list) {
  const known = list.filter(t => t.does);
  return el("div", { class: "tools" },
    el("ul", {}, ...list.map(t => el("li", {}, name(t.name)))),
    known.length ? el("details", {}, el("summary", {}, "What these tools do"),
      el("dl", {}, ...known.map(t => el("div", {}, el("dt", {}, name(t.name)), el("dd", { dir: "auto" }, t.does, " ", el("span", { class: "soft" }, t.hint)))))) : null);
}

function about(t, other) {
  return el("div", { class: "about" },
    t.does ? el("p", {}, "What the server says it does: ") : null,
    t.does ? el("div", { class: "server", dir: "auto" }, t.does) : null,
    t.takes.length ? el("p", {}, `Its ${other ? "other " : ""}inputs stay the same: `, ...t.takes.flatMap((s, i) => [i ? ", " : "", name(s)]), ".") : null,
    t.hint ? el("p", {}, t.hint) : null);
}

function part(p, questions, asked) {
  const kind = [p.type, p.need].filter(Boolean).join(", ");
  const ask = p.asks.filter(a => !asked.has(a));
  ask.forEach(a => asked.add(a));
  return el("div", { class: "part" },
    el("h3", {}, p.label, p.name ? ": " : "", p.name ? name(p.name) : null, kind ? ` (${kind})` : ""),
    ...p.values.flatMap(v => value(v)),
    p.says ? el("p", { class: "says" }, p.says) : null,
    ...ask.map(a => el("p", { class: "ask" }, questions[a])));
}

function value(v) {
  // The label of a text says nothing that the part does not.
  const label = ["", "description"].includes(v.name) ? "" : v.label;
  const key = v.name && v.name !== "description" ? el("code", {}, v.name) : null;
  const [only] = v.pieces;
  if (key && v.pieces.length === 1 && !only.op && !only.risk && /^(true|false|null|-?[\d.]+)$/.test(only.text)) {
    return [el("p", { class: "key" }, label ? `${label} ` : "", key, `: ${only.text}. `, v.says)];
  }
  const { pieces, note } = quiet(v);
  const head = key ? el("p", { class: "key" }, label ? `${label} ` : "", key) : null;
  let shown;
  if (v.list) {
    shown = el("ul", { class: "server list" }, ...v.pieces.map(p => el("li", {}, mark(p))));
  } else if (v.rewritten) {
    shown = el("div", {}, el("p", { class: "says" }, "Rewritten, so read all of it:"),
      el("div", { class: "server", dir: "auto" }, ...v.pieces.filter(p => p.op !== "-").map(p => mark({ ...p, op: "" }))),
      el("details", {}, el("summary", {}, "The text before"),
        el("div", { class: "server", dir: "auto" }, v.pieces.filter(p => p.op !== "+").map(p => p.text).join(""))));
  } else {
    const whole = v.pieces.every(p => !p.op);
    shown = el("div", { class: "server", dir: "auto" }, ...pieces.flatMap((p, i) =>
      p.op || p.risk || whole ? [mark(p)] : fold(p.text, i > 0, i < pieces.length - 1)));
  }
  return [head, shown, note ? el("p", { class: "says" }, note) : null, v.note ? el("p", { class: "says" }, v.note) : null, v.says ? el("p", { class: "says" }, v.says) : null].filter(Boolean);
}

// quiet takes the marks off changed spaces and line breaks, which are most of
// the marks if a text only got new line lengths. A sentence says it instead.
// A long gap is not quiet: the server for the page writes it as a count.
function quiet(v) {
  if (v.list || v.rewritten) return { pieces: v.pieces };
  const words = p => p.text.replace(/[ \t\r\n]+/g, " ").trim();
  const pieces = [];
  let n = 0;
  const add = p => {
    const last = pieces.at(-1);
    if (!p.op && !p.risk && last && !last.op && !last.risk) last.text += p.text;
    else pieces.push({ ...p });
  };
  for (let i = 0; i < v.pieces.length; i++) {
    const p = v.pieces[i], next = v.pieces[i + 1];
    if (p.op === "-" && next?.op === "+" && !next.risk && words(p) === words(next)) {
      add({ op: "", text: next.text, risk: "" });
      n++;
      i++;
    } else if (p.op && !p.risk && words(p) === "") {
      if (p.op === "+") add({ op: "", text: p.text, risk: "" });
      n++;
    } else {
      add(p);
    }
  }
  if (!n) return { pieces };
  return { pieces, note: pieces.some(p => p.op) ? "Spaces or line breaks changed too." : "Only spaces or line breaks changed." };
}

// mark shows what a piece is in more than one way, never by color alone.
export function mark(p) {
  let inside = p.text;
  if (p.risk) inside = el("mark", { class: p.risk }, inside);
  if (p.op === "+") return el("ins", {}, inside);
  if (p.op === "-") return el("del", {}, inside);
  return p.risk ? inside : document.createTextNode(inside);
}

// fold hides the middle of a long stretch that did not change. A button says
// how much, and shows it. The first words stay, because they say what the tool
// is for.
function fold(text, before, after) {
  const chars = [...text];
  if (chars.length <= longest) return [text];
  const word = (i, step) => {
    for (let n = 0; n < 30 && i + n * step > 0 && i + n * step < chars.length; n++) if (/\s/.test(chars[i + n * step])) return i + n * step;
    return i;
  };
  const start = word(before ? 60 : 100, 1);
  const end = after ? word(chars.length - 60, -1) : chars.length;
  if (end - start < 40) return [text];
  const hidden = chars.slice(start, end).join("");
  const button = el("button", { type: "button", class: "fold", onclick: () => {
    const shown = el("span", { tabindex: "-1" }, hidden);
    button.replaceWith(shown);
    shown.focus({ preventScroll: true });
  } }, `show ${count(end - start, "unchanged character")}`);
  return [chars.slice(0, start).join(""), " ", button, " ", chars.slice(end).join("")];
}

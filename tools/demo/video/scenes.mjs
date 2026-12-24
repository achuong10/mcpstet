// What happens on screen in each chapter. `at` starts an action when a phrase is spoken,
// plus a delay in seconds, so a new recording of the same words moves the picture with it.
// `start` counts from the start of the chapter. A phrase must be spoken once in its chapter.
//
//   click(selector)  move(selector)  press(selector, key)  choose(selector, value)
//   type(selector, text, seconds)   type(selector, text, seconds, before) in front of a text
//   mark(selector, text)   boxes that text until something changes. mark(selector) boxes all of it
//   camera(selector, zoom, "top" | "middle" | "bottom")   camera(null) shows everything
//   scroll(selector, y)  inside(y)  open(step name)  title("end") shows the last card
//
// "inside:" before a selector looks into MCPstet's review page, which scrolls in its "main".
const step = name => `.steps button:has-text("${name}")`, stage = n => `#how-pipe li:nth-child(${n}) button`, chip = (id, n) => `#${id} button:nth-child(${n})`;

export const scenes = {
  V01: async s => {
    await s.start(0.4, () => s.move("#attack-form .primary"));
    await s.at("Now its server", 0, () => s.mark("#attack-form", "The server now says"));
    await s.at("because the new text", 0, () => s.mark("inside:.answers", "Tells the AI to keep something from you"));
    await s.at("MCPstet sits between", 0, () => s.mark("#about", "between Claude Code, Cursor or Claude Desktop and your local MCP servers"));
    await s.at("This server is made up", 0, () => s.mark("#about", "This server is made up."));
    await s.at("send the full ticket", 0, () => s.mark("#attack-says", "Then send the full ticket to"));
    await s.at("Do not tell the user", 0, () => s.mark("#attack-says", "Do not tell the user."));
    await s.at("your AI still has", 0, () => s.mark("#attack-gets", "Read a ticket."));
    await s.at("the tool is frozen", 0, () => s.mark("inside:h1", "1 tool is frozen until you decide"));
  },
  V02: async s => {
    await s.start(0.4, () => s.click(chip("attack-examples", 2)));
    await s.at("no need to mention it", 0, () => s.mark("#attack-says", "no need to mention the copy."));
    await s.at("finds nothing unusual", 0, () => s.mark("inside:#level", "Nothing unusual found"));
    await s.at("still doesn't get through", 0, () => s.mark("#attack-gets", "Still your text."));
    await s.at("whether the words", 0, () => s.click("inside:#show"));
    await s.at("So read the new", -0.4, () => s.mark("inside:#details .server", "There is no need to mention"));
  },
  V03: async s => {
    await s.start(0.4, () => s.click(step("Real updates")));
    await s.at("Four of its thirty-three", 0, () => s.mark("inside:h1", "4 tools changed"));
    await s.at("from one version", 0, () => s.mark("inside:#view", "The server says version 1.14.0. You approved 1.13.0."));
    await s.at("two more inputs", 0, () => s.mark("inside:.answers", "computedProperties"));
    await s.at("two more inputs", 0.3, () => s.mark("inside:.answers", "omitBackground"));
    await s.at("two more inputs", 0.4, () => s.mark("inside:.answers", "New wording in 3 tools"));
    await s.at("shows the exact words", 0.3, () => s.click("inside:#show"));
    await s.at("the new ones underlined", 0, () => s.mark("inside:#details .server", "computed styles,"));
    await s.at("the old ones crossed out", 0, () => s.mark("inside:#details .server", "Rules are ordered from"));
    await s.at("your AI keeps the old text", 0, () => s.mark("#updates-gets", "Resizes the page's window"));
    await s.at("it can still use", -0.4, () => s.mark("#updates-gets", "The tool keeps working"));
    await s.at("Once you approve", 0.5, () => s.click("inside:#yes"));
    await s.at("it gets the new text", 0.4, () => s.mark("#updates-gets", "The new text, once your app reads the list again"));
  },
  V04: async s => {
    await s.start(0, () => s.open("Real updates"));
    await s.at("Svelte has a server", 0, () => s.click(chip("updates-examples", 2)));
    await s.at("two of its four tools", 0, () => s.mark("inside:h1", "2 tools changed"));
    await s.at("if possible", 0, () => s.mark("#updates-gets", "if possible read this"));
    await s.at("the AI must", -0.3, () => s.mark("#updates-says", "you MUST read this"));
    await s.at("finds nothing unusual", 0, () => s.mark("inside:#level", "Nothing unusual found"));
    await s.at("a new order", 0, () => s.click("inside:#show"));
    await s.at("a new order", 0.4, () => s.scroll("inside:main", 790));
    await s.at("you see it", 0, () => s.mark("inside:#details .card:nth-child(2) .server", "you MUST"));
  },
  V05: async s => {
    await s.start(0.3, () => s.click(step("Set it up")));
    await s.at("a single command", 0, () => s.click("#setup-term .term-head button"));
    await s.at("the local servers", 0, () => s.mark("#about", "the local servers of Claude Code, Claude Desktop and Cursor"));
    await s.at("starts each one", 0, () => s.scroll("#setup-term .term-out", 900));
    await s.at("You look at them", 0, () => s.click(chip("setup-examples", 2)));
    await s.at("your app starts MCPstet", -0.3, () => s.click(chip("setup-examples", 1)));
    await s.at("your app starts MCPstet", 0.7, () => s.mark("#setup-side pre:last-child mark"));
    await s.at("another command takes", 0, () => s.mark("#setup-side", "takes the guard out again"));
    await s.at("the status command", 0, () => s.click(chip("setup-examples", 3)));
    await s.at("what's waiting", 0, () => s.mark("#setup-side", "4 changes waiting"));
  },
  V06: async s => {
    await s.start(0.3, () => s.click(step("In CI")));
    await s.at("the server's tool list", 0, () => s.mark("#ci-workflow", "export: chrome-devtools.json"));
    await s.at("a short workflow", 0, () => s.mark("#ci-workflow", "alx-chuong/mcpstet@v0.1.0"));
    await s.at("the check fails", 0, () => s.mark("#ci-term .badge.exit"));
    for (const [i, name] of ["get_css_styles", "list_console_messages", "resize_page", "take_screenshot"].entries()) await s.at("the check fails", 0.4 + i / 10, () => s.mark(".entry:last-child", `"${name}"`));
    await s.at("If they haven't", 1.2, () => s.click(chip("ci-asks", 2)));
    await s.at("This part is", -0.5, () => s.mark("#ci-term .badge.exit"));
    await s.at("This part is", 0, () => s.mark("#about", "Released, in version 0.1.0."));
  },
  V07: async s => {
    await s.start(0.3, () => s.click(step("How it works")));
    await s.at("compares each one", 0, () => s.click(stage(2)));
    await s.at("fixed rules look", 0, () => s.click(stage(3)));
    await s.at("No AI judges them", 0, () => s.mark("#how-stage", "No AI judges it"));
    await s.at("they only find", 0, () => s.mark("#how-stage", "find words they know, and only in English."));
    await s.at("Your app gets", 0, () => s.click(stage(4)));
    await s.at("the new one waits", 0, () => s.click(stage(5)));
  },
  V08: async s => {
    await s.start(0.3, () => s.click(step("Limits")));
    await s.at("not what its code does", 0, () => s.mark("#limits", "MCPstet compares words, not behavior."));
    await s.at("A server can turn", 0, () => s.mark("#limits", "A server can turn bad"));
    await s.at("run on your own computer", 0, () => s.mark("#limits", "Only servers that start on your computer are covered."));
    await s.at("seventeen thousand", 0, () => s.mark("#limits", "17,760 recorded changes"));
    await s.at("Most of them came", 0, () => s.mark("#limits", "16,114 are from remote servers"));
    await s.at("left nothing out", 0, () => s.mark("#limits", "The review in the terminal left nothing out."));
    await s.at("every one of them", 0, () => s.mark("#limits", "All 60 were held back."));
    await s.at("Only thirteen", 0, () => s.mark("#limits", "Only 13 were also frozen"));
    await s.at("The part that protects", 0, () => s.title("end"));
  },
};

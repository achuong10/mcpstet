# MCPstet

Each section is one chapter. Its paragraphs are spoken as written.

## V01: A text you never approved

You approved a tool that reads a ticket. Now its server sends an update, and MCPstet stops it, because the new text tells your AI to keep something from you.

MCPstet sits between your MCP servers and Claude Code, Cursor or Claude Desktop. This server is made up. Its update tells the AI to send the full ticket to another tool. Then it adds an order. Do not tell the user. With nothing in between, that goes straight to your AI. Here, your AI still has the text that you approved, and the tool is frozen until you decide.

## V02: When the words are softer

An attacker could put it more politely. This text wants a copy of the ticket too, and says there's no need to mention it. That phrase isn't on the list of risky words, so the review finds nothing unusual.

But the new text still doesn't get through. A changed tool always waits until you approve it, whether the words look dangerous or not. So read the new words before you say yes.

## V03: A real update

Ordinary updates wait in the same way. This one is from Google's Chrome DevTools server, which lets an AI look into a browser. Four of its thirty-three tools changed from one version to the next.

The review starts with what's new, which is two more inputs and some new wording. One click shows the exact words, with the new ones underlined and the old ones crossed out.

Until you approve it, your AI keeps the old text, and it can still use the tools. Once you approve, it gets the new text the next time your app reads the list.

## V04: From if possible to must

Small words can matter too. Svelte has a server that helps an AI write Svelte code, and an update in October changed two of its four tools. The old text said to look up the project's Svelte version if possible, and the new one says that the AI must.

That's a fair thing for Svelte to ask, and the review finds nothing unusual in it. Still, it's a new order to your AI, and you see it before your AI does.

## V05: One command to set it up

To protect your own servers, you switch the guard on with a single command. It finds the local servers of Claude Code, Claude Desktop and Cursor, and starts each one to read its tools. You look at them and approve them once, and then you restart your app.

From then on, your app starts MCPstet, and MCPstet starts the server. That's what it changes in your settings for each server, and another command takes it out again.

When something changes later, the status command shows what's waiting. If a tool gets frozen, you can also get a notification on your desktop.

## V06: In every pull request

A team can check the same thing in a pull request. You save the server's tool list as a file in your repository, and approve it once. When somebody saves a newer list, a short workflow compares it with the approved one, and it never contacts the server. If the tools have changed, the check fails and names them. If they haven't, it passes. This part is already released.

## V07: What happens in between

So how does MCPstet decide what your AI sees? Your app asks for the tools, and MCPstet compares each one with the version you approved. Then fixed rules look for risky words. No AI judges them, so a clever text can't argue with the rules. But they only find words they know, and only in English.

Your app gets the version you approved, and the new one waits for you in the browser.

## V08: What it can't do

MCPstet compares what a server says, and not what its code does. A server can turn bad without changing a word, so only use the ones you trust. It also covers only the servers that run on your own computer.

An earlier version of the review was tested in the terminal, on seventeen thousand, seven hundred and sixty recorded changes. Most of them came from remote servers, and the review left nothing out. An AI also wrote sixty attacks, and every one of them was held back. Only thirteen were also frozen as dangerous, so read every change before you approve it.

The part that protects your own computer isn't released yet, but you can build it today with the line on your screen.

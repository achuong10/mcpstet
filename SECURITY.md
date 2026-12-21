# Security policy

## Reporting a problem

Please use GitHub's private vulnerability reporting: open the **Security** tab of
this repository and choose **Report a vulnerability**. Do not open a public issue
for anything that could be exploited.

Useful reports include an export or baseline file that shows the problem.

## What counts

MCPstet treats the exported tool list, and everything a guarded server sends, as hostile.
These are security bugs:

- `verify` exits 0 although a tool in the export changed.
- The review shows something other than what `approve` writes.
- Text in an export is hidden from the reviewer, or imitates MCPstet's own output.
- An export or baseline makes MCPstet read or write outside `.mcpstet`.
- With `mcpstet guard`, a tool or instructions that nobody approved reach the client, or a
  call to such a tool reaches the server. For tools that a server shows only in results,
  this means a changed or dangerous definition in a form the
  [design](docs/DESIGN-GUARD.md#tools-behind-other-tools-built) says is recognized.
- `mcpstet guard` changes a part of the client's settings other than the entries of the
  servers you chose.
- An export that is within the size limits makes MCPstet hang or use excessive memory.

## What does not

- A server that behaves differently while its tool list stays the same.
- Someone who can already change both the baseline and the code-owner rules.
- A program that runs as you and changes the guard's approvals or the client's settings.
- A program that answers the prompt in a terminal it controls. The prompt prevents
  accidents. Code-owner review is the control.
- Tools that the exporter left out. See [docs/EXPORT.md](docs/EXPORT.md).

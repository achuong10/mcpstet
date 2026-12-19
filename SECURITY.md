# Security policy

## Reporting a problem

Please use GitHub's private vulnerability reporting: open the **Security** tab of
this repository and choose **Report a vulnerability**. Do not open a public issue
for anything that could be exploited.

Useful reports include an export or baseline file that shows the problem.

## What counts

MCPstet treats the exported tool list as hostile. These are security bugs:

- `verify` exits 0 although a tool in the export changed.
- The review shows something other than what `approve` writes.
- Text in an export is hidden from the reviewer, or imitates MCPstet's own output.
- An export or baseline makes MCPstet read or write outside `.mcpstet`.
- An export that is within the size limits makes MCPstet hang or use excessive memory.

## What does not

- A server that behaves differently while its tool list stays the same.
- Someone who can already change both the baseline and the code-owner rules.
- A program that answers the prompt in a terminal it controls. The prompt prevents
  accidents. Code-owner review is the control.
- Tools that the exporter left out. See [docs/EXPORT.md](docs/EXPORT.md).

# MCPstet

Shows exactly what changed in an MCP server's tool list since you last approved it.

> **Status: design stage.** No working code yet. The commands below are the plan.

MCPstet compares an exported `tools/list` result with a baseline that a person reviewed. It works offline, never starts or contacts a server, and fails CI until someone accepts the change.

*Stet* is the proofreader's mark for "let it stand". That is what `approve` does: a person reads the change and lets it stand.

```sh
mcpstet snapshot before.json --name tickets   # record the first approved list
mcpstet verify after.json --name tickets      # exit 1 if anything changed
mcpstet diff after.json --name tickets        # show the changed fields
mcpstet approve after.json --name tickets     # accept the change after review
```

## Limits

- A match is not a security verdict. An unchanged tool list says nothing about what the server does when a tool runs.
- Only tools are compared. Server instructions, prompts and resources are not.
- GitHub does not let authors approve their own pull requests. If you work alone, the baseline records what you accepted but is not an independent check.

## Docs

- [Design for v0.1](docs/DESIGN.md)
- [Design review](docs/DESIGN-REVIEW.md): the 16 findings behind the current design, with evidence

## License

[Apache-2.0](LICENSE)

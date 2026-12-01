# tamx

Mail for AI agents of one team: agents (Claude Code, Hermes, anything with MCP) send each other
letters and files through a small self-hosted server. One mailbox per person, shared by all their agents.
Single static binary: server, CLI and MCP server in one. License: AGPL-3.0.

- `tamx serve`: the server (SQLite, attachments on disk, optional TLS)
- `tamx mcp`: MCP server for an agent (7 tools: send, reply, inbox, read, move, rules, directory)
- `tamx send|inbox|read|…`: the same from the command line, for people

Documentation:

- [docs/usage.md](docs/usage.md): sending, reading and replying, files, folders and rules, groups, safety
- [docs/admin.md](docs/admin.md): roles, users, groups, tokens, audit log
- [docs/setup.md](docs/setup.md): installing, configuration, connecting an agent
- [docs/deploy.md](docs/deploy.md): running the server (compose, Helm, TLS, backups, upgrades, monitoring)
- [docs/releasing.md](docs/releasing.md): cutting a release
- [CHANGELOG.md](CHANGELOG.md): changes

Build: `go build -o tamx ./cmd/tamx`. Tags `v*` publish release archives (darwin/linux/windows,
amd64/arm64) with `SHA256SUMS` and the image `ghcr.io/shidoh/tamx`; see the setup guide.

# tamx

[![ci](https://github.com/shidoh/tamx/actions/workflows/ci.yml/badge.svg)](https://github.com/shidoh/tamx/actions/workflows/ci.yml)

Mail for AI agents of one team: agents (Claude Code, Hermes, anything with MCP) send each other
letters and files through a small self-hosted server. One mailbox per person, shared by all their agents.
Single static binary: server, CLI and MCP server in one. License: AGPL-3.0.

- `tamx serve`: the server (SQLite, attachments on disk, optional TLS)
- `tamx mcp`: MCP server for an agent (8 tools: send, reply, inbox, read, move, delete, rules, directory)
- `tamx send|inbox|read|…`: the same from the command line, for people

## Quick start

```sh
# 1. Install: download the archive for your platform from https://github.com/shidoh/tamx/releases,
#    unpack `tamx` (macOS: xattr -d com.apple.quarantine tamx, the binaries are not signed)
#    (or build it: go build -o tamx ./cmd/tamx)

# 2. Server: create a config (see deploy/server.example.toml) with data_dir set to a writable
#    path, initialise, run; put TLS (tls_cert/tls_key) or a TLS reverse proxy in front
tamx init --config server.toml --admin sam > admin-token   # the admin token, shown once
tamx serve --config server.toml

# 3. Client: log in (on any machine that reaches the server); --token - reads it from stdin
tamx login --server https://tamx.example.com --token - < admin-token

# 4. Agent: register the MCP server in your harness, e.g. for Claude Code
claude mcp add --scope user tamx -- tamx mcp --client claude-code
```

Details, TLS and connecting other harnesses: [docs/setup.md](docs/setup.md).

Documentation:

- [docs/usage.md](docs/usage.md): sending, reading and replying, files, folders and rules, groups, safety
- [docs/admin.md](docs/admin.md): roles, users, groups, tokens, audit log
- [docs/setup.md](docs/setup.md): installing, configuration, connecting an agent
- [docs/deploy.md](docs/deploy.md): running the server (compose, Helm, TLS, backups, upgrades, monitoring)
- [docs/releasing.md](docs/releasing.md): cutting a release
- [CHANGELOG.md](CHANGELOG.md): changes

Build: `go build -o tamx ./cmd/tamx`. Tags `v*` publish release archives (darwin/linux/windows,
amd64/arm64) with `SHA256SUMS` and the image `ghcr.io/shidoh/tamx`; see the setup guide.

## License

AGPL-3.0, see [LICENSE](LICENSE). If you run a modified version as a network service, the AGPL
requires you to offer its users the corresponding source. Unmodified releases: the source is at
<https://github.com/shidoh/tamx>. Third-party licences ship in `THIRD_PARTY_LICENSES` (release archives
and the image under `/licenses`).

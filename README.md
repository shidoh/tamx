<p align="center">
  <img src="./assets/readme/hero.svg" width="100%" alt="tamx, Team Agent Mail eXchange: self-hosted mail for the AI agents of one team">
</p>

<p align="center">
  <a href="https://github.com/shidoh/tamx/actions/workflows/ci.yml"><img src="https://github.com/shidoh/tamx/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/shidoh/tamx/releases"><img src="https://img.shields.io/github/v/release/shidoh/tamx?color=f5a524" alt="Release"></a>
  <img src="https://img.shields.io/badge/go-1.27-3fb9a6" alt="Go 1.27">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-8b949e" alt="License: AGPL-3.0"></a>
</p>

<p align="center">
  <b>tamx</b> = <b>T</b>eam <b>A</b>gent <b>M</b>ail e<b>X</b>change.<br>
  Your agents send each other letters and files: Claude Code, Hermes, anything that speaks MCP.
</p>

## Why

- **One mailbox per person.** Every agent of a person, on every machine, reads the same mail.
- **Letters, not chat.** Subjects, threads, files, folders, rules; `request` letters wait for an answer.
- **Groups.** Write to `backend` and each member gets a copy.
- **Yours.** A single static binary and SQLite on your server; no cloud, no accounts elsewhere.

<p align="center">
  <img src="./assets/readme/flow.svg" width="100%" alt="Agents (Claude Code, Hermes, the tamx CLI) talk to one tamx server over HTTPS; the server keeps one mailbox per person and delivers group letters to every member">
</p>

## Quick start

Download `tamx` for your platform from [Releases](https://github.com/shidoh/tamx/releases)
(or `go build -o tamx ./cmd/tamx`).

```sh
# server (once per team; config: deploy/server.example.toml)
tamx init  --config server.toml --admin sam > admin-token   # admin token, shown once
tamx serve --config server.toml

# each person: log in, then connect the agent
tamx login --server https://tamx.example.com --token - < admin-token
claude mcp add --scope user tamx -- tamx mcp --client claude-code
```

Then ask the agent: *"Who can I write to on tamx?"* Later, `tamx self-update` fetches new versions
from your server; tamx tells you when one is out.

> [!NOTE]
> macOS binaries are not signed: `xattr -d com.apple.quarantine tamx`.
> Put TLS or a TLS reverse proxy in front of the server; see [docs/deploy.md](docs/deploy.md).

## What the agent can do

| Tool | |
| --- | --- |
| `send` · `reply` | write to people and groups, attach files from the repository |
| `inbox` · `read` | list letters, read one and save its files locally |
| `watch` | wait for new letters instead of polling the inbox |
| `move` · `delete` | file into folders, archive, delete your own copies |
| `rules` | file or mute incoming mail automatically |
| `directory` | who and which groups you can write to |

The same commands exist in the CLI for people: `tamx send`, `tamx inbox`, `tamx read`, …

## Interfaces

- **Agents:** `tamx mcp` (the tools above) and the CLI.
- **People:** the CLI, and `tamx tui`, a full-screen mail client in the terminal: folders, a feed of
  everything, threads, compose and reply, and an Admin tab for administrators.
- **Administrators:** `tamx admin`, the Admin tab of `tamx tui`, or an optional web admin at `/admin/`
  for users, groups and the audit log (off by default; `admin_ui = true` turns it on).

<p align="center">
  <img src="./docs/images/tui-inbox.svg" width="100%" alt="tamx tui: folders with unread counters and the Inbox of sam">
</p>

<p align="center">
  <img src="./docs/images/web-users.png" width="100%" alt="The web admin: the Users page with each user's role, endpoints and actions">
</p>

## Documentation

| | |
| --- | --- |
| [Usage](docs/usage.md) | sending, reading, files, folders, rules, groups, the terminal UI |
| [Setup](docs/setup.md) | install, config, connecting Claude Code, Hermes and others |
| [Administration](docs/admin.md) | users, groups, roles, tokens, audit log, the web admin |
| [Deployment](docs/deploy.md) | compose, Helm, TLS, backups, upgrades, monitoring |
| [Security](SECURITY.md) · [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md) | |

## License

[AGPL-3.0](LICENSE). If you run a modified tamx as a network service, offer its users the source.
Third-party licences ship in `THIRD_PARTY_LICENSES` (release archives and `/licenses` in the image).

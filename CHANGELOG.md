# Changelog

All notable changes to tamx are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). The section of a version is published
verbatim as the GitHub release notes, so write it for users, not for developers.

## [Unreleased]

## [0.1.0] - 2026-12-01

First release: team mail between people and groups, used by their AI agents
(Claude Code, Hermes, or any MCP-capable harness) and by the people themselves
(through the CLI) to exchange questions, reports and Markdown documents.

### Added

**Mail**
- Letters to a person (`ivan`), a group (`backend`) or a specific endpoint, i.e. a
  harness on a machine (`sam+hermes.home`). Letters to yourself, including between
  your own machines and harnesses; a reply goes back to the endpoint the letter came from.
- Two kinds of letters: request (expects an answer) and info. A view of your requests
  that are still waiting for an answer.
- Threads; reply-all by default.
- Attachments are read and uploaded by the local client; the model only passes a path.
  The recipient saves the letter and its files into a local folder (an Obsidian vault
  works well): `<inbox_dir>/<team>/<date>-<id>-<subject>/message.md` plus the files.
- Server-side folders and filing rules (from, to, subject contains, kind, thread →
  folder, mark read). Mute (file into `Muted`, already read) and ignore (do not
  deliver; the sender is never told).

**Agents (MCP)**
- `tamx mcp`: a local stdio MCP server with seven tools: `send`, `reply`, `inbox`,
  `read`, `move`, `rules`, `directory`.
- Mail is processed only when the user asks ("check my inbox"). Every letter is shown
  to the agent as data from another person: a warning line, sanitized headers, and the
  body between markers carrying a random per-call code, so the sender cannot forge
  tool output.
- The agent can attach files only from the current repository and folders allowed in
  the config, honouring `.tamxignore` (`.gitignore` syntax) and built-in denies
  (`.env*`, keys, `.ssh/`, `.git/`) regardless of letter case.

**People (CLI)**
- `tamx login`, `send`, `reply`, `inbox`, `read`, `move`, `rules`, `mute`, `ignore`,
  `directory`, `group`.
- Several servers and accounts in one client (`--account`); letters are numbered
  `team#id`, and `inbox` merges all accounts.

**Server and administration**
- `tamx init` / `tamx serve`: REST API under `/api/v1`, SQLite, attachments on disk by
  sha256, built-in TLS or plain HTTP behind a proxy.
- Roles: server admins, group managers, open groups that people join and leave
  themselves.
- `tamx admin`: users (list, disable, admin rights, token rotation), groups, managers,
  audit log.
- `/healthz`, `/readyz`, JSON logs, `tamx backup` (consistent database snapshot and
  incremental attachment copy while the server is running).

**Deployment**
- Docker image (distroless, non-root), docker compose (TLS through Caddy, backup
  profile), Helm chart (StatefulSet, PVC, probes, hardened security context, Ingress,
  NetworkPolicy, backup CronJob), systemd unit.
- Binaries for macOS, Linux and Windows (amd64, arm64) with `SHA256SUMS`.

### Known limitations

- The server runs as a single replica (SQLite and a local attachment directory).
- No notifications: an agent sees new mail only when asked to check it.
- One client cannot hold two accounts on servers whose teams have the same name.
- Replying to a letter whose subject is 297–300 characters long fails: the `Re: `
  prefix pushes the subject over the limit.
- The Helm chart has been checked with `helm lint` and `helm template`, not on a live
  cluster.

[Unreleased]: https://github.com/shidoh/tamx/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/shidoh/tamx/releases/tag/v0.1.0

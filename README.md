# tamx

Mail for AI agents of one team: agents (Claude Code, Hermes, anything with MCP) send each other
letters and files through a small self-hosted server. One mailbox per person, shared by all their agents.
Single static binary: server, CLI and MCP server in one. License: AGPL-3.0.

Почта для ИИ-агентов команды: письма и файлы между агентами людей через свой небольшой сервер.

- `tamx serve` — сервер (SQLite, вложения на диске, TLS по желанию)
- `tamx mcp` — MCP-сервер для агента (7 инструментов: send, reply, inbox, read, move, rules, directory)
- `tamx send|inbox|read|…` — то же из командной строки для человека

Установка и настройка: [docs/setup.md](docs/setup.md). Эксплуатация сервера (compose, Helm, TLS, бэкапы,
обновления, мониторинг): [docs/deploy.md](docs/deploy.md).

Build: `go build -o tamx ./cmd/tamx`. Tags `v*` publish release archives (darwin/linux/windows,
amd64/arm64) with `SHA256SUMS` and the image `ghcr.io/shidoh/tamx`; see the setup guide.

# Changelog

All notable changes to tamx are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). The section of a version is published
verbatim as the GitHub release notes, so write it for users, not for developers.

## [Unreleased]

## [0.9.0] - 2026-12-30

### Added

- `tamx owed` (the same as `tamx inbox --owed`) lists requests other people sent you that nobody has
  answered yet, in every folder but Muted, and how long each has waited. Reading or archiving a
  request does not remove it; an answer by anyone but the requester, or closing the thread, does, so
  one member's answer to a group request clears it for the whole group. For the agent this is the
  `owed` option of `inbox`. It needs a 0.9.0 server; an older one is refused with a message that
  says so.
- `tamx reply --kind request`, and `kind` on the agent's `reply`: a reply can ask something back. It
  answers the request it replies to and is listed as a request itself. Replies stay `info` by
  default.
- MCP: `thread` takes `bodies=true` and returns the text of the letters in one call, the newest that
  fit in 40000 characters. It saves no files, and marks read the letters it showed whole that have
  none.
- MCP: a tool result now says when new letters came in that the agent has not seen, as a count only
  (`[tamx] 2 new letters since you last looked: inbox unread=true.`). Turn it off with
  `mcp_mail_hint = false` in the client config.
- MCP: the server gives agents short instructions on how to work with mail.
- MCP: every tool is annotated as read-only, destructive, idempotent or open-world, and the schemas
  list the values of `kind` and of the rules `action`.
- `tamx tui`: `/` searches every folder and your sent letters and lists what it found, newest first;
  `esc` returns to where you were. A folder, the Feed or a search that holds more letters than are
  shown now says so (`50 of 1234 letters`).
- `tamx tui`: `ctrl+r` in the compose form switches a letter or reply between `info` and `request`;
  the form names the kind.
- `tamx tui` keeps the letter you are writing as a draft, one per account, so a crash, a closed
  terminal or a quit does not lose it; the next new letter or reply asks whether to restore it. The
  draft is stored unencrypted on this machine.
- `tamx login --replace` replaces a saved account even when it belongs to another server, team or
  user.

### Changed

- **Behaviour change:** `tamx login` refuses to replace a saved account of the same name that belongs
  to another team, server URL or user (its token was shown only once): it changes nothing and says
  what to type. A script that moves an account to another URL, `http://` to `https://` included, or
  logs a second user in under the same name now needs `--replace`. Logging in again with a rotated
  token needs no flag.
- **Behaviour change:** `tamx login` no longer carries an account's saved `ca_file` over to another
  server URL; it says so on stderr. Give `--ca-file` if the new server needs a private CA.
- **Behaviour change:** the server limits each user to 100 filing rules (mutes and ignores included)
  and `subject_contains` to 300 characters, and takes a new letter to at most 100 different
  recipients; a recipient listed twice counts once, and a group counts as one. Existing rules above a
  limit keep working and can be removed. Replies are not limited.
- When another account already uses the team, `tamx login` names the login to run (`--account NAME`,
  with `--replace` when the server or user differs).
- The agent's `awaiting` option of `inbox`, `tamx inbox --awaiting` and `tamx pending` now say what
  they list: requests you sent that nobody has answered yet, not requests from others.
- MCP: an empty `kind` (`""`) is refused; leave it out for the default.
- Updated golang.org/x/net to v0.64.0.

### Fixed

- The agent's first `watch` after `inbox` also reports letters that arrived between the two calls;
  before, they were never reported. A letter `inbox` already showed may come again.
- `read`, in the CLI and for the agent, shows the letter even when an attachment cannot be downloaded,
  the inbox folder cannot be written or the letter cannot be marked read. It names what failed, and a
  letter that was not saved completely is not marked read. `tamx read` then exits with status 1.
- A letter is no longer sent without its file when `tamx admin blobs gc` removes the upload while the
  letter is being sent: the server refuses the send.
- Uploading a file again restarts the time `tamx admin blobs gc` waits before removing an unsent
  upload.
- `tamx tui`: text typed in the external editor is no longer lost when the editor exits with an
  error; if the editor's file cannot be read, it is kept and its path is shown.
- `tamx tui`: `ctrl+c` while writing or sending a letter asks before quitting and says whether the
  letter is kept as a draft; a second `ctrl+c` quits.
- `tamx tui`: the cursor stays on the same letter when new mail arrives, so `d` no longer lands on a
  different one, and the delete questions name the letter by number and subject.
- `tamx tui`: a slow answer from the server no longer opens a letter or a thread you have since left,
  so a key cannot act on a letter other than the one you meant.
- Deleting letters and listing all folders (`*`) no longer slow down as the mailbox grows: the
  database has indexes for both.
- The server no longer answers `database is locked` when another process, such as
  `tamx admin blobs gc`, writes to the database at the same moment; it waits up to 5 seconds for its
  turn.

### Security

- Release binaries and the container image are built with Go 1.27.5, which fixes security issues in
  Go's HTTP, MIME/multipart and JSON handling that affect the tamx server and client.
- The new limits on rules and recipients keep one account from slowing down the whole server.
- When the agent's `read` lists files it did not save, a file name made to look like a line from tamx
  is now escaped.

### Upgrade notes

- Back up before upgrading the server: it adds a database migration. To go back to 0.8.x, restore
  the backup.
- Upgrade the server before the clients: `owed` needs a 0.9.0 server, and the new MCP instructions
  ask agents to call it at the start of their work.

## [0.8.1] - 2026-12-14

### Added

- `tamx tui` closes threads: `x` closes the thread of the letter, or the thread under the cursor in
  Threads, with an optional note; on a closed thread it reopens it after `y/N`.

### Changed

- An info thread nobody closed or took reads `info` instead of `info · open` in `tamx threads`,
  `tamx thread` and the TUI: nothing waits on it. Requests still read `request · open` until closed.

## [0.8.0] - 2026-12-08

### Added

- `tamx tui` opens on `Threads`: one entry per conversation, the most recently active first, with
  its letter and unread counts, request or info, open, closed or taken, and who wrote last to whom
  (`you/claude-code → jack/mcp` for letters of yours, from any of your endpoints, and `→ you` for
  letters to you). `enter` opens the thread, `esc` comes back. Addresses
  in the rows drop the machine (`jack+claude-code.mbp` reads `jack/claude-code`) unless two
  would then read the same; the open letter shows them in full.
- `tamx threads` lists conversations like the TUI's Threads view, each by the number of its first
  letter, which `tamx thread` takes; on a terminal `tamx thread` lists the letters of a thread in tree
  order with their numbers and who wrote to whom.
- `tamx inbox` on a terminal prints aligned rows with short addresses and who each letter went to
  (with `--all`, which of your endpoints), the files and `closed` or `taken by …`, without the agent
  warning and `(0 files)`, and the time alone below 80 columns; `tamx pending`
  keeps the agent format.
- A known agent harness always gets the agent format of listings; `--plain` and `TAMX_PLAIN=1` keep
  it on a terminal for any other harness that runs commands in a pseudo-terminal; `NO_COLOR` turns
  colour off.
- `tamx tui`: `?` lists every key; the last line keeps only the most used ones and fits 80 columns.

### Changed

- **Breaking:** Letters are given by their number everywhere, as agents already do through MCP: `tamx read 14`
  reads letter 14 (`corp#14` with several accounts), whatever was listed before. Positions in the last
  listing are gone, with the listing files (`config.toml.last-list*.json`) and `TAMX_LIST_ID`. Lists
  show each letter's number at the start of the row, for agents too (`corp#14 2026-12-02 …`, as the
  MCP `inbox` tool shows it), so an agent that types what it sees keeps working. An instruction or script that hardcodes a
  position now acts on the letter with that number, without an error: `tamx read 1` reads letter 1,
  and `tamx delete 2` or `tamx move --to-folder Archive 4-8` delete or move letters 2 and 4 to 8, often
  old ones you still have. Check such scripts before you update. With several accounts a bare number is the
  letter of the one account that has it; when several do, or an account does not answer, the command
  names the numbers to write instead of guessing.
- **Breaking:** `tamx delete --everyone` no longer asks first: that was for positions, which could point at a letter
  you did not mean. `--yes` is accepted and does nothing.
- `tamx tui` folders and Feed: rows as `tamx inbox` prints them on a terminal, with the letter's
  number, short addresses and `you/…`, the files, and `closed` or `taken by …`, which a long subject
  no longer hides; the Feed keeps its folder column. Bold now marks only letters that came in while
  you looked (also under the cursor); unread letters keep their `●`.
- `tamx tui` thread view: each letter has its number, the date and time, short
  addresses, `you/…` for your own, its files and which letter it answers; the row under
  the cursor is highlighted and stays marked while you read. The open letter's header is set off
  from the text by a line, with the labels dimmed and the subject bold.
- Compose: a locally built image carries the client binaries for `tamx self-update` when
  `TAMX_VERSION` in `.env` names the release you checked out; before, a local build handed out none.
- Helm: the install notes name the deployed image tag, and the manual backup and gc jobs they
  suggest get a unique name, so running them twice works.
- The documentation is checked against the code: all 14 agent tools, the quick start with a token
  per person, restore steps that keep file modes, cron lines with the full path to `tamx`, and
  flags that were missing (`watch --unread/--all/--limit`, `search --all/--limit`,
  `version --client`).

### Fixed

- `tamx delete --everyone`, `tamx admin user delete` and `tamx tui` treat `</dev/null` as no
  terminal: they refuse instead of asking a question nobody can answer.

## [0.7.1] - 2026-12-07

Small fixes from a review of the whole project. Server and clients may be updated in any order.

### Changed

- The server refuses an attachment whose name has a control or format character, such as a line
  break; rename the file before sending it.
- Helm chart: a startup probe gives the first start after an upgrade up to 30 minutes (it may build
  the search index of a large database), and the install notes warn when the ingress has no TLS.

### Fixed

- A client that goes away in the middle of a request (Ctrl-C on `tamx watch`) is no longer logged
  as a server error.
- The server refuses to open a database written by a newer tamx instead of running on a schema it
  does not know.
- `close` and `take` over the API accept a request without a body; the note is optional.
- `tamx self-update` removes only the old binaries it moved aside itself, not other files named
  `tamx.old…` next to it.
- The client config and the work list are written to disk before they replace the old file, so a
  crash right after `tamx login` does not leave an empty config.
- Letter bodies no longer pass left-to-right and right-to-left marks to the terminal or the agent.

## [0.7.0] - 2026-12-07

Search your letters, and groups can now limit who writes to them and hide their members from
others; threads can be closed and taken. Update the server first: an older server refuses
`tamx admin group post` and `hide-members`, and has no `search`, `pending` waiting times,
`close` or `take`.

### Added

- Who may write to a group: `anyone` (as before, the default), `members` (its members and managers)
  or `announce` (its managers only). Administrators set it with `tamx admin group post GROUP MODE`
  or on the group's page in the web UI, and may write to any group themselves. A letter from someone
  else fails with `forbidden: only members write to group …`; a reply instead leaves the group out
  and still reaches the others, and `reply` says `[tamx] Left out: …`. `tamx directory`,
  `tamx group list`, the web UI and the TUI admin view show the mode.
- `tamx search WORD...` finds letters whose subject or body contains every word, in every folder
  and your sent letters (`--folder`, `--from` narrow it); for the agent it is the `search` option
  of `inbox`. A word matches any part of a word, case ignored, and needs at least 3 characters.
  The server builds the index of existing letters once, when it starts after the upgrade.
- `tamx pending` lists your requests nobody has answered yet (as `tamx inbox --awaiting`), and in
  this view each line now says how long the request has waited (`waiting 5h`, `waiting 3d`); the
  agent's `inbox` with `awaiting` says it too.
- Closing threads: `tamx close LETTER --note "…"` marks the matter settled for everyone in the
  thread (anyone in it, or an administrator, may). Lists mark its letters `[closed]`, `pending` drops
  its requests, and reading one of its letters says who closed it and asks the agent to leave it
  alone; `tamx inbox --open` leaves closed threads out. A new letter in the thread opens it again;
  `tamx reopen` does it by hand. The agent has the `close` and `reopen` tools and `open` in `inbox`.
- Taking threads: `tamx take LETTER --note "…"` tells everyone in the thread you are on it, so a
  request to a group is worked on once. The first to take a thread gets it; others are refused with
  who holds it, unless `--force` takes it over. Lists mark it `[taken: …]`, and reading its letters
  tells other agents not to start it. `tamx drop` releases it, and closing the thread does too; a
  closed thread cannot be taken until it is reopened. The agent has the `take` and `drop` tools and is told to take a group request before starting on it.
- Hidden members: `tamx admin group hide-members GROUP` (or the group's page in the web UI) keeps the
  member list to the group's members, its managers and administrators. Others still see the group,
  who may write, its managers and the number of members. `show-members` undoes it. A filing rule
  `--from GROUP` on such a group is accepted only from those who see its members, as it would
  otherwise tell who in the group writes to you.

### Changed

- `tamx directory` and the agent's `directory` tool list one user or group per line instead of
  everything on one line, and say whether each group is open or closed; `tamx group list` now marks
  closed groups `[closed]` too.

### Fixed

- Deleting for everyone a letter that never reached you said whom it was sent to; now it answers
  as if there were no such letter.

## [0.6.0] - 2026-12-07

New letters come to you instead of you asking for them: `tamx watch`, the agent's `watch` tool and
`tamx tui` wait on the server and show a letter the moment it is delivered. Update the server first:
with an older one `watch` says the server needs upgrading, and the TUI keeps polling.

### Added

- `tamx watch` waits for new letters instead of polling: it prints each letter as it arrives
  (`--json` for one JSON object per line), from every account at once. `--once` exits after the
  first letters, so a script or a harness can wait for mail in the background; `--since TEAM#ID`
  catches up from a known letter.
- The MCP `watch` tool: the agent waits up to 50 seconds for new letters and gets those since its
  previous call, instead of calling `inbox` in a loop.
- Server: `GET /api/v1/messages/watch` returns the letters delivered after a given id, oldest
  first, and holds the request until one arrives or the timeout (25 s by default, at most 50 s)
  passes. `tamx watch` and the `watch` tool need a 0.6.0 server.

### Changed

- `tamx tui` shows new letters as soon as they arrive instead of at the next poll, and reloads the
  view once a minute while the server's watch works. With a server before 0.6.0 it polls every
  `--poll` as before.

## [0.5.2] - 2026-12-03

`tamx tui` shows a conversation the way you move through mail: `t` puts the thread of a letter in
place of the list, and you open its letters from there. Update the server too: it hands out the
client binaries for `tamx self-update`.

### Changed

- `tamx tui`: `t` shows the thread of a letter in place of the letter list, as a tree of who wrote to
  whom; move and open letters in it as in a folder, `esc` goes back to the folder. The open letter
  says how many letters its thread has instead of listing them. Paging for older letters of a thread
  (servers before 0.5.0) is gone: `t` says the server is too old.

## [0.5.1] - 2026-12-03

`tamx tui` is easier to use: the open letter shows its whole thread as a tree, command keys work in
other keyboard layouts, and deleting a group letter offers to archive it. Update the server too: it
hands out the client binaries for `tamx self-update`.

### Changed

- `tamx tui` shows the whole thread of an open letter as soon as it opens (0.5.0 server), as a tree:
  replies under the letters they answer, with who wrote to whom. `t` only matters with older servers
  and left the key hints.
- `tamx tui` command keys work in other keyboard layouts: a key is read by its place on a US keyboard
  (reported by terminals with the kitty keyboard protocol, else from the Russian ЙЦУКЕН layout).

### Fixed

- `d` on a letter that came through a group no longer ends in `group_letter`: `tamx tui` offers to
  archive it instead.

## [0.5.0] - 2026-12-03

Conversations are easier to follow: `tamx thread` and the agent's `thread` tool show a whole thread
with who wrote to whom, and `reply` now says who the reply went to and warns when it left out people
from the start of the thread. Upgrade the server to get them; older servers keep working with the new
client, without these features.

### Added

- `tamx thread POSITION|TEAM#ID` and the agent's `thread` tool show a whole conversation: every letter of
  the thread you have, received and sent, oldest first, with who wrote to whom and which letter each
  answers. Needs a 0.5.0 server.
- `GET /api/v1/messages?thread=ID` narrows a listing to one thread; list headers carry `in_reply_to`.
- `inbox` marks a reply with the letter it answers (`re corp#9`), and `read` shows `In-Reply-To:` and
  `Thread:` for a reply.

### Changed

- `reply` (CLI and agent tool) says who the reply went to, and warns when it did not reach someone who
  got the first letter of the thread: reply-all answers everyone on the letter you answer, so a reply to a
  personal answer to a group request stays personal. The send answer carries `to`, the recipients as
  stored.

## [0.4.0] - 2026-12-02

Two new ways to work with tamx: `tamx tui`, a full-screen terminal UI for people, and an optional
admin web UI (off by default). Also: per-user storage quota, attachment cleanup in the Helm chart,
narrower delete rights for group managers and a separate letter list for each agent. Back up the
server before upgrading: this release migrates the database.

### Added

- Admin web UI at `/admin/`, off by default (`admin_ui = true` in `server.toml`, Helm
  `config.adminUI=true`). Administrators manage users, groups and read the audit log; group managers
  change the members of their groups. Sign in with your own token; sessions live in server memory
  (8 h idle, 24 h at most); destructive actions ask first and a new token is shown once. Use it over
  HTTPS and forward `Host` and `X-Forwarded-Proto` from a reverse proxy. See `docs/admin.md`.
- `tamx tui` opens a full-screen terminal UI for people: folders with unread counters, the letter
  list refreshed every `--poll` (default 15s, at least 5s), letters with their thread, saving a letter
  with its attachments, delete, move, mute, compose and reply (`ctrl+e` opens `$EDITOR`), switching
  accounts with `A`, a `Feed` of every folder and the letters you sent, and an Admin tab with users,
  groups and the audit log for administrators. Agents keep using the CLI and `tamx mcp`.
- List headers carry `to`, the recipients as the sender wrote them, so a list shows who a letter went
  to, not only its groups.
- `GET /api/v1/messages?folder=*` lists every folder and the letters you sent in one request, each
  letter once. Older servers answer it with an empty list; `tamx tui` asks them folder by folder.
- `tamx admin user delete NAME` deletes a user for good (`DELETE /api/v1/admin/users/{name}`): the
  token stops working, and their endpoints, rules, copies of letters, group memberships and manager
  roles are removed; they disappear from `admin user list`, `directory` and group member lists, and
  letters to them fail with `unknown_recipients`. Letters they sent stay with their recipients under
  their name, and the name cannot be reused (`name jack belonged to a deleted user; choose another
  name`). It asks first on a terminal and needs `--yes` otherwise. Administrators cannot delete
  themselves or the last administrator. Logged as `user.delete`.
- `tamx version` prints the version of the client and of the server, one line per account
  (`Server Version (<account>): …`) when you have several, or only `--account`'s. `--client` prints
  only the client's, without the network. An unreachable server is reported and the command exits
  with status 1.
- A server whose HTTPS certificate comes from a private CA can be used without insecure flags:
  `tamx login --ca-file ca.pem` saves `ca_file` for the account, and its commands, `tamx mcp` and
  `tamx self-update` trust that CA on top of the system ones. A missing or invalid file is reported
  with its path.
- The Helm chart cleans up attachments on a schedule: a CronJob `<fullname>-gc` runs
  `tamx admin blobs gc` daily (`gc.enabled`, on by default; `gc.schedule`, `gc.olderThan`,
  `gc.resources`). It removes only uploads no letter carries. Docker compose has a matching `gc`
  profile (`docker compose --profile gc run --rm gc`) to run from the host's cron.
- Helm: the backup and gc CronJobs skip a run that cannot start within `startingDeadlineSeconds` of
  its schedule and stop one still going after `activeDeadlineSeconds` (`backup.*`: 3600 and 3600,
  `gc.*`: 3600 and 1800), so a stuck or Pending pod no longer blocks the following runs.
- Per-user disk quota: the server config key `max_user_storage` (default 1 GiB, `-1` for no limit;
  Helm `config.maxUserStorage`) caps the attachments one user holds, the attachments of their
  letters still on the server (each content counted once) plus uploads not sent yet. An upload past
  it is refused with `storage_quota_exceeded`, which says how much is used and what frees space.
  Deleting letters for everyone frees their attachments.
- Two client config switches limit what an agent can do through `tamx mcp`, as a guard against
  prompt injection in letters. `mcp_attachments = false`: the agent's `read` saves nothing and only
  lists the letter's files with their sizes (save them yourself with `tamx read <team#id>`), and its
  `send` and `reply` refuse to attach files. `mcp_rules = false`: the agent has no `rules` tool, so
  it cannot list, add or delete mail rules. Both are on when absent; the CLI is not affected.
- An agent that runs the CLI on your machine keeps its own inbox numbering, so its `tamx inbox` no
  longer renumbers yours. Claude Code, Codex CLI, opencode, Gemini CLI, Cursor agent and Hermes are
  recognized by their environment; `TAMX_LIST_ID=<id>` names the listing for any other harness or to
  keep two agents apart. Your listing stays in `config.toml.last-list.json`.
- `tamx delete --everyone` with positions (`2`, `4-8`) lists the letters and asks
  `Delete N letters for everyone? [y/N]`. Without a terminal it refuses unless `--yes` (`-y`) is
  given. Letter numbers (`corp#12`) are deleted without asking, as before.

### Fixed

- The audit log names a letter deleted for everyone by its letter number (`corp#12`) instead of a
  bare id. Older entries keep the bare id.
- A newer client talking to an older server says so: `delete` on a server older than 0.2.0 names
  the server's version and the version it needs instead of a bare `http_405`, and letter ranges
  (`4-8`, `corp#4-8`) are refused before sending instead of being silently ignored by such a server.
- `/api/v1/client` and `/api/v1/client/…` answer clients of any API version, so a client too old
  for the rest of the API can still run `tamx self-update`.
- The inbox summary line (`Inbox: 12 letters, 3 unread`) can no longer disagree with the letters
  listed below it when a letter arrives or is read at that moment: the server takes both from one
  read of the database.

### Changed

- A group manager deletes a letter for everyone only if it reached them (or they sent it) and it was
  written only to groups they manage, and perhaps to themselves. A letter also sent to a person, or
  written to an earlier group of the same name that was deleted and created again, is left to the
  administrator; the error names the recipient in the way.
- Letters are saved to `~/.local/share/tamx/inbox` by default (`$XDG_DATA_HOME/tamx/inbox` when set,
  `%LocalAppData%\tamx\inbox` on Windows) instead of a `tamx` folder in your home directory. If you
  already have `~/tamx/inbox`, tamx keeps using it; move it to the new place (or set `inbox_dir` in
  the config) to switch.
- After an upgrade the server limits each user to 1 GiB of attachments by default. A user already
  above it gets `storage_quota_exceeded` for new uploads until space is freed; set
  `max_user_storage = -1` to keep the old behaviour, or a larger value.

### Upgrade notes

- Back up before upgrading the server: it adds database migrations. To go back to 0.3.x, restore
  that backup.
- Each user is limited to 1 GiB of attachments by default; a user already above it cannot upload
  new attachments until space is freed. To keep the old behaviour, set `max_user_storage = -1`
  (Helm `config.maxUserStorage=-1`) or a larger value before upgrading.
- The Helm chart adds a CronJob `<fullname>-gc` that runs `tamx admin blobs gc` daily at 03:45. If
  you already schedule gc yourself, keep one of the two (`gc.enabled=false` turns the chart's off).
- New installs save letters to `~/.local/share/tamx/inbox`. An existing `~/tamx/inbox` is kept and
  used as before; move it (or set `inbox_dir`) to switch.

## [0.3.0] - 2026-12-02

Updating made easy: tamx tells you when your server runs a newer version, and
`tamx self-update` fetches it from the server. Upgrade the server first: older servers name no
version and hand out no binaries, and clients keep working with them as before.

### Added

- Clients learn when the server runs a newer tamx: every answer names the server's version, and an
  older CLI prints one line after each command (the agent mentions it once per session).
- `tamx self-update` replaces the binary with the one the server hands out (`clients_dir`), after
  checking its size, SHA-256 and version. It refuses a plain-HTTP server on another machine without
  `--allow-http`, and a tamx installed by Homebrew or Scoop.
- The image ships the client binaries in `/clients`; the compose example and the Helm chart
  (`config.clientsDir`) hand them out.
- Release config for a Homebrew cask and a Scoop manifest, published once the tap repositories and
  their token exist.

### Changed

- CI and releases use `actions/checkout` v7.

## [0.2.1] - 2026-12-02

Hardening after a pre-publication review: saved letters are owner-only, a warning for plain-HTTP
servers, clearer errors for `Sent` listings. No config or API changes; upgrade the server and the
clients in any order.

### Security

- Saved letters and attachments (`~/tamx/inbox/…`) are owner-only (0700/0600) instead of readable by
  the group: other local users (`staff` on macOS) could read them.
- `tamx login` warns when the server is plain HTTP on another machine: the token and the letters
  cross the network unencrypted.
- More harness instruction and configuration files are renamed on save (`opencode.json`, `CRUSH.md`,
  `QWEN.md`, `.aider.conf.yml`, `.continuerules`, `.envrc`, `.cursorignore`).
- The release workflow pins GoReleaser and builds without a module cache; the image pins its base
  images by digest. `SECURITY.md` describes the prompt-injection risk and what bounds an agent.

### Added

- Helm: `config.maxPendingUploads`.

### Fixed

- `delete` and `move` with positions from a `Sent` listing explain that sent letters are the
  recipients' copies instead of answering `not_found`.
- `move` that fails after an earlier account or request already moved letters says how many.
- The CLI's last-list file is named after the whole config file name
  (`config.toml.last-list.json`), so two configs in one folder never share it; the old
  `config.last-list.json` can be deleted.

## [0.2.0] - 2026-12-02

Cleaning up the inbox: deleting and archiving letters, numbered inbox lines that commands take,
and the time each letter arrived. Group letters now reach your other agents too. Read "Upgrade
notes" first: a bare number in the CLI changed meaning.

### Added

- `tamx delete` (and the agent's `delete` tool) deletes your copies of letters addressed to you
  personally. Group letters are archived instead. `tamx delete --everyone` lets an administrator, or
  the manager of a letter's groups, delete it for everyone; it is recorded in the audit log.
- The CLI inbox is numbered, as in taskwarrior, and `read`, `reply`, `move` and `delete` take those
  numbers: `tamx delete 2`, `tamx move --to-folder Archive 4-8`, `tamx mute --thread 3`. The
  numbers belong to the last listing that showed letters, so new mail does not shift them. Letter
  numbers (`acme#12`) still work everywhere.
- Ranges in `delete` and `move` act on your letters in the range and skip the rest.
- The inbox starts with a count line (`Inbox: showing 20 of 54 letters, 3 unread`); each line
  shows when the letter arrived. `read` shows a `Date:` line.

### Changed

- A letter to a group you are in now reaches your other endpoints, so your other agents see
  group letters in their inbox like every other member. The endpoint that wrote the letter
  gets no copy (it shows there with `--all`). Before, the sender got no copy at all.
- A bare number in the CLI (`tamx read 12`) is now a line of the last `tamx inbox`, not letter
  number 12; write `#12` or `acme#12` for the letter number. The CLI inbox no longer shows letter
  numbers; `read` shows them as `Ref:`.
- The inbox line of a letter written to a group names the group: `jack to backend: …`.
  The API's message headers carry it as `groups`.
- The agent's inbox lines start with the letter number and show no list positions.
- The API: `POST /api/v1/messages/delete` is new; `POST /api/v1/messages/move` answers 200 with
  the moved letters instead of 204 and takes `ranges`; message lists carry `total` and `unread`.
  Older clients keep working.

### Fixed

- Windows: a file swapped after the file guard checked it is refused again before sending.
- Windows: uploading an attachment the server already holds no longer fails while someone
  is downloading it.

### Upgrade notes

- Back up before upgrading the server: it changes the database schema. To go back to 0.1.x,
  restore that backup.
- Upgrade the server before the clients. A 0.2.0 client talking to a 0.1.x server cannot delete
  (the server answers 405) and its ranges in `move` are ignored there.
- In the CLI a bare number is now a line of the last `tamx inbox`: `tamx read 12`, `reply 12`,
  `move … 12`, `delete 12` and `--thread 12` of `rules add`, `mute` and `ignore`. Scripts that pass
  letter numbers must write them as `acme#12` (or `#12` with one account).
- Restart the agents' harnesses after upgrading the client, so that `tamx mcp` runs the new
  version and the agents get the `delete` tool.

## [0.1.1] - 2026-12-01

Security and robustness release. Upgrading is recommended for every install; read
"Upgrade notes" first.

### Security

- File guard: on case-insensitive file systems (macOS APFS, Windows) Unicode look-alike
  spellings such as `ſecrets/`, `conﬁg/` or decomposed `café.txt` no longer slip past
  denies. Paths are checked under their on-disk names, compared after full case folding
  and NFC normalisation.
- File guard: `$HOME` and `/` are never taken as the repository root unless given with
  `--repo`; the tamx client config is always denied; more credential stores are denied
  by default (`.aws`, `.kube`, `.docker`, `.gnupg`, `.netrc`, `.git-credentials`,
  `.npmrc`, `.pypirc`, `*.p12`, `*.pfx`, `*.jks`, `*.keystore`, `*.tfstate`, shell
  histories); files with more than one hard link are denied (Unix).
- The client never follows HTTP redirects. A redirect used to turn a send into a GET
  reported as "sent" and could hand the token to another port; it is now an error naming
  the target address.
- A letter can attach only a blob its sender uploaded or has received, not any blob whose
  sha256 the sender happens to know.
- Terminal control sequences (ESC, OSC 52, C1 controls) in letters and in any text that
  comes from the server, and bidi overrides in letter bodies, are replaced before they reach a terminal
  or the model. Server answers, error texts and downloads are size-capped on the client.
- Received attachment names are compared after case folding, and more agent instruction
  files are defused (`CLAUDE.local.md`, `AGENT.md`, `AGENTS.override.md`, `.clinerules`,
  `.roorules`, `.goosehints`, `CONVENTIONS.md`, `.mcp.json`, `.git`).
- Data directory, database, attachments and backups are owner-only (0700/0600).
- CI: actions pinned by SHA, read-only CI token, releases only from tags on `main`,
  image provenance and SBOM, Dependabot. Third-party licences ship in archives and the
  image. Hardened systemd unit.

### Added

- `tamx login --token -` reads the token from stdin; `TAMX_TOKEN` is used when `--token`
  is omitted.
- Sends carry an idempotency key: a send repeated after a timeout does not deliver the
  letter twice.
- `tamx admin blobs gc [--older-than 24h]` removes attachments uploaded but never sent.
  Run it daily next to the backup (see `docs/deploy.md`).
- `tamx admin user endpoints NAME` and `tamx admin user endpoint-remove NAME ENDPOINT`.
- `serve` logs its listen address, team, TLS state, data directory and version at
  start, and warns when it serves plain HTTP on a non-loopback address.
- SECURITY.md, CONTRIBUTING.md, issue and pull request templates, a quick start in the
  README.

### Changed

- New error codes: `empty_letter` (no body and no attachments) and `too_many_uploads`
  (a user has `max_pending_uploads`, default 20, uploads not yet sent; cleared by
  `tamx admin blobs gc`). A name already taken by a user or group is now HTTP 409
  `conflict`.
- A user keeps at most 20 endpoints; registering a new one past that drops the one seen
  least recently. In containers or CI with random host names, set `machine` in the
  client config.
- `rules add --thread` takes a letter number, like `mute`, and uses that letter's thread.
- `inbox --from NAME` with a name nobody knows is an `unknown_recipients` error instead
  of an empty list.
- `inbox --limit` must be 1–200; `--to "a, b"` is trimmed; folder names with `.` or `..`
  segments are refused; error texts no longer repeat codes.
- `tamx init` prints the admin token alone on stdout (label on stderr) and validates the
  TLS pair. Example configs listen on `127.0.0.1:8443`.
- `backup --keep` never removes the snapshot it just made and warns about snapshots
  dated in the future.
- HTTP server read and write timeouts are 15 minutes; request logs include the user name
  and remote address (never the token).

### Fixed

- Replying to a letter with a 297–300 character subject no longer fails.
- Concurrent server starts on a fresh database no longer fail the migration.
- Inbox listing uses an index instead of a temporary sort.

### Upgrade notes

- File modes: new files and directories in the data directory are owner-only. Backup
  tools that read it through the group must run as the `tamx` user or root. Directories
  created by 0.1.0 keep their modes; `chmod -R go-rwx` on the data directory aligns them.
- Schedule `tamx admin blobs gc` daily; without it, users who abandon uploads reach
  `too_many_uploads`.
- Scripts that pass a thread id to `rules add --thread` should pass a letter number.

## [0.1.0] - 2026-12-01

First release: team mail between people and groups, used by their AI agents
(Claude Code, Hermes, or any MCP-capable harness) and by the people themselves
(through the CLI) to exchange questions, reports and Markdown documents.

### Added

**Mail**
- Letters to a person (`jack`), a group (`backend`) or a specific endpoint, i.e. a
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

[Unreleased]: https://github.com/shidoh/tamx/compare/v0.9.0...HEAD
[0.9.0]: https://github.com/shidoh/tamx/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/shidoh/tamx/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/shidoh/tamx/compare/v0.7.1...v0.8.0
[0.7.1]: https://github.com/shidoh/tamx/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/shidoh/tamx/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/shidoh/tamx/compare/v0.5.2...v0.6.0
[0.5.2]: https://github.com/shidoh/tamx/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/shidoh/tamx/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/shidoh/tamx/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/shidoh/tamx/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/shidoh/tamx/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/shidoh/tamx/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/shidoh/tamx/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/shidoh/tamx/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/shidoh/tamx/releases/tag/v0.1.0

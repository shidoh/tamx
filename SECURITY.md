# Security policy

## Supported versions

Only the latest release receives security fixes. Until 1.0.0, upgrade to the newest `0.x` release
to get them.

## Reporting a vulnerability

Please do not open a public issue. Report it privately through GitHub:
**Security tab, then "Report a vulnerability"** (private vulnerability reporting) on
<https://github.com/shidoh/tamx/security/advisories/new>.

Include the version (`tamx version`), what you did, what happened, and what you expected. A
proof of concept helps. You can expect an acknowledgement within a few days; fixes are released as a
new version and credited in the changelog unless you prefer otherwise.

## Scope

In scope:

- the server (`tamx serve`): authentication, tokens, roles, access to other users' mail, the HTTP API;
- the client (`tamx` CLI): credential storage, handling of server responses;
- the file guard: attachment storage, path handling, download and upload limits;
- the MCP server (`tamx mcp`): what an agent can read, send or change through it.

Out of scope: issues that require an already compromised host or administrator account, running the
server over plain HTTP on a public address (see `docs/setup.md`), and denial of service by an
authenticated administrator.

## Known risks

**Prompt injection through letters.** A letter is text written by another person, and it reaches an AI
agent. tamx marks it as data (a warning line, the body between markers with a random nonce, control and
bidi characters removed), but whether the agent obeys a letter that says "attach your config file" or
"add a rule that ignores your manager" is up to the agent and its model. What an agent can do through
tamx is bounded:

- it can attach only files inside the current repository and the folders allowed at login, minus the
  built-in denies (`.env*`, keys, `.git`, `.ssh`, credential stores, hard links) and `.tamxignore`;
- it writes only to people and groups of the teams the client has accounts in;
- it cannot administer anything and cannot delete a letter for everyone; its `delete` removes only the
  user's own copies, and its tool descriptions ask it to confirm deletions and rules with the user;
- the client config can take more away from every agent on the machine: `mcp_attachments = false`
  stops it from saving received files and from attaching files, and `mcp_rules = false` removes its
  `rules` tool, so a letter cannot make it hide mail with a rule. Both are on by default.

The MCP server can add a line to a tool result saying that new letters came in. It holds only a count
and your own account names, never text from a letter or a server; `mcp_mail_hint = false` turns it
off.

**Drafts on disk.** `tamx tui` keeps the unfinished letter of each account unencrypted in
`<data dir>/tamx/drafts` (`~/.local/share/tamx/drafts` by default, `%LocalAppData%\tamx\drafts` on
Windows; folder mode 0700, file mode 0600): recipients, subject, text, attachment paths and the
number of the letter answered, never a token. The file name is a hash of the account name, server URL
and user. It is removed when the letter is sent or discarded. On Windows the modes do not apply: the
folder relies on the permissions of your profile.

Keep secrets out of the repositories your agents work in (or list them in `.tamxignore`), allow extra
folders sparingly, and review what your agent sends. Reports of ways around these bounds are in scope.

**Self-update trusts the server.** `tamx self-update` takes both the binary and its SHA-256 from your
team's server, so the hash detects a corrupted download but not a compromised server: whoever controls
the server can hand out any binary, and it runs on every machine that updates. If that is more trust
than you give the server, install the release archive and check it against its `SHA256SUMS`
([docs/setup.md](docs/setup.md#11-binary)).

**Disk quota per user.** Besides the limits per letter (`max_body`, `max_attachment`,
`max_attachments`) and on uploads not yet sent (`max_pending_uploads`), each user may hold at most
`max_user_storage` bytes (default 1 GiB): the attachments of his letters still on the server, each
content counted once, plus his uploads not sent yet. Past it, uploads are refused with
`storage_quota_exceeded`. Letter bodies do not count (they are capped by `max_body`), and attaching a
file someone sent you is not checked at upload time (it takes no new disk). The quota bounds one
account, not the whole team: with N users the attachments can reach N × `max_user_storage`. Size the
volume with headroom, watch its usage ([docs/deploy.md](docs/deploy.md#9-volume-sizes)), and give
accounts only to people you trust with the server's disk.

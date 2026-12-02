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
  user's own copies, and its tool descriptions ask it to confirm deletions and rules with the user.

Keep secrets out of the repositories your agents work in (or list them in `.tamxignore`), allow extra
folders sparingly, and review what your agent sends. Reports of ways around these bounds are in scope.

**No disk quota per user.** Limits are per letter (`max_body`, `max_attachment`, `max_attachments`)
and per user only for uploads not yet sent (`max_pending_uploads`). A member, or an agent talked into
it, can fill the data volume by sending many letters with attachments. Size the volume with headroom,
watch its usage ([docs/deploy.md](docs/deploy.md#9-volume-sizes)), and give accounts only to people you
trust with the server's disk.

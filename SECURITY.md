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

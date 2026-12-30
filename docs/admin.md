# Administering tamx

For the server administrator and for group managers. Installing and configuring the server is in
[setup.md](setup.md); backups, upgrades, TLS and monitoring are in [deploy.md](deploy.md); everyday
mail operations are in [usage.md](usage.md).

Everything here is done from a person's CLI. The agent has no administration tools (it has the mail tools
listed in [setup.md](setup.md#3-connecting-an-agent) only). All commands accept `--account NAME`; `tamx admin …` needs a token with
administrator rights, so run `tamx login` with it first.

## Roles

| Role | Can |
| --- | --- |
| **Administrator** | Everything: create and manage users, tokens and admin rights; create, delete, open and close groups; appoint managers; change members of any group; delete any letter for everyone (`tamx delete --everyone`); read the audit log. |
| **Group manager** (of a given group) | Add and remove members of that group (`tamx group add`, `tamx group remove`); delete letters for everyone (`tamx delete --everyone`) that reached them and were written only to groups they manage (and to themselves); a letter written to an earlier group of the same name is not theirs. Nothing else on the group. |
| **Member / regular user** | Send and read mail, manage their own folders and rules, join open groups, leave any group (`tamx group join`, `tamx group leave`, `tamx group list`). |

Names of users and groups share one namespace: `^[a-z0-9][a-z0-9._-]{0,31}$`.

## First administrator

`init` creates the database and the first administrator and prints the token once; the server stores
only its hash.

```bash
tamx init --config /etc/tamx/server.toml --admin sam > admin-token
tamx login --server https://tamx.example.com:8443 --token - < admin-token && rm admin-token
```

`init` prints the token alone on stdout (the label `Admin token (shown once):` goes to stderr), so it
can be redirected to a file or a secret store. It refuses a `tls_cert`/`tls_key` pair that does not
load.

Under Docker, Compose or Helm, `init` is run inside the container; see
[setup.md](setup.md#13-first-run) and [deploy.md](deploy.md). Save the token in a password manager and
create a second administrator as soon as possible (see below).

## Users

```bash
tamx admin user add jack                  # prints the token once
tamx admin user add pete --admin          # an administrator
tamx admin user list                      # rights, state, last visit per endpoint
tamx admin user disable jack
tamx admin user enable jack
tamx admin user delete jack               # for good; asks first (--yes without a terminal)
tamx admin user admin pete                # grant administrator rights
tamx admin user unadmin pete              # revoke them
tamx admin user token jack                # issue a new token
tamx admin user endpoints jack            # endpoints and when each was last seen
tamx admin user endpoint-remove jack cli.old-laptop
```

**Endpoints.** Each harness on each machine is an endpoint of its user (`jack+cli.laptop`). A user can
keep at most 20: a new one beyond that replaces the endpoint seen least recently (the server logs
this at INFO with the user and the evicted endpoint); no request fails because of the cap. Remove
endpoints of retired machines with `endpoint-remove`; letters already sent to them stay. `last_seen` is updated at
most once a minute.

**Handing over a token.** The token is shown once and cannot be recovered. Give it to the person through a
channel that is not a group chat or an email thread kept for years (a password manager share, or a
one-time secret link), and have them run `tamx login` right away. Do not paste it into a ticket.

**Name conflicts.** Users and groups share one namespace; adding a taken name fails with
`conflict: name jack is already taken by a user` (or `by a group`).

**Disabled users.** `disable` takes effect immediately: the token is no longer accepted
(`unauthorized: token rejected: user is disabled or token is invalid`), letters to the user fail with `unknown_recipients`, and they drop out of group
deliveries. Their existing letters, folders and rules are kept, and `enable` restores everything.
`list` marks them `[disabled]`.

**Deleted users.** `delete` cannot be undone. It asks `Delete user jack for good? [y/N]` on a
terminal; from a script or an agent it refuses unless `--yes` is given. The token stops working at
once, and the user's endpoints, rules, copies of letters (their inbox and folders), group memberships,
manager roles and pending uploads are removed. They disappear from `list`, `tamx directory` and group
member lists, and letters to them fail with `unknown_recipients`. Letters they sent stay with their
recipients and still show them as the sender, and their attachments keep counting where they did.
The name stays taken: `tamx admin user add jack` (or a group named `jack`) fails with
`conflict: name jack belonged to a deleted user; choose another name`, so nobody can pose as the
sender of the old letters. An administrator cannot delete themself (`forbidden`). The deletion is
logged as `user.delete`.

**Last administrator.** The last administrator cannot be revoked with `unadmin`, disabled or deleted;
the server answers with a `conflict` error. Grant admin rights to someone else first.

**Rotating a token.** `tamx admin user token NAME` prints a new token and the old one stops working at
once. The person runs `tamx login --server … --token <new>` again (the same account name is updated;
if the server's URL has changed too, `login` also needs `--replace`).
A **lost token** is handled the same way: there is nothing to recover, issue a new one. An
administrator's token is rotated by another administrator, or by themselves.

## Groups

A new group is **closed**, and anyone may write to it. Only the administrator creates and deletes
groups, appoints managers, opens and closes them and decides who may write to them.

```bash
tamx admin group add backend
tamx admin group open backend             # anyone can join and leave on their own
tamx admin group close backend            # only managers and administrators add members
tamx admin group post backend members     # who may write: anyone (default), members or announce
tamx admin group hide-members backend     # only its people and administrators see who is in it
tamx admin group show-members backend     # everyone sees the members again (the default)
tamx admin group manager add backend jack
tamx admin group manager remove backend jack
tamx admin group member add backend pete
tamx admin group member remove backend pete
tamx admin group delete backend           # members and managers are removed; sent letters keep the address
```

A letter to a group reaches each member as of the time of sending; people who join later do not see
older letters. `tamx directory` shows a group as `backend (open; managers: jack): jack, pete`.

**Who may write.** Joining and writing are separate: an open group may still take letters only from
its own people, and a closed one from anyone.

| Mode | Who may write to the group |
|---|---|
| `anyone` (default) | every user |
| `members` | its members and managers |
| `announce` | its managers only |

Administrators may write to any group. A letter from anyone else fails with `forbidden: only members
write to group backend` (or `only managers`). A reply is not refused: the server leaves the group out
and sends the reply to the rest, so a member answering an announcement reaches its author. The mode
shows in `tamx directory` (`backend (closed; only managers write; managers: jack): …`), in
`tamx group list` and on the group's page in the web UI, where an administrator also changes it.

**Hidden members.** By default everyone sees who is in a group. With `hide-members` only the
group's members, its managers and administrators do; anyone else sees the group, whether it is
open, who may write, its managers (to know whom to ask) and how many members it has:
`mgmt (closed; members hidden; managers: alex): 4 members`. Delivery does not change: a letter to the
group still reaches every member. A filing rule `--from mgmt` is accepted only from the group's
members, its managers and administrators: for anyone else it would file letters by their sender's
membership and so tell who is in the group. A rule made before the list was hidden keeps working.

### Group managers

A manager works with their own group only:

```bash
tamx group list                           # groups and your role in each
tamx group add backend pete
tamx group remove backend pete
```

Members use `tamx group join GROUP` (open groups only) and `tamx group leave GROUP` (also for closed
groups). Joining a closed group is not possible; ask a manager.

## Audit log

Every change to users and groups (who, what, to whom, when) is written to the log in the same
transaction as the change. Tokens never reach it. A letter deleted for everyone is logged as
`message.delete` with its letter number (`corp#12`), its sender and its recipients.

```bash
tamx admin audit                          # newest first, 50 entries by default
tamx admin audit --limit 200              # at most 500
```

## Terminal UI

`tamx tui` has an **Admin** tab for administrators (key `2`): users (create, new token, disable or
enable, grant or revoke administrator rights, remove an endpoint, delete), groups (create, delete, open or close, members, managers) and the
newest 100 entries of the audit log. A new token is shown once; copy it before closing the box. Keys
are in [usage.md](usage.md#admin-tab).

## Web admin

The server can also serve a small admin web UI: users, groups and the audit log in a browser. It is for
administration only; there is no mail in it (no reading, sending or deleting letters). It needs no
client install, only a token.

**Enabling.** It is off by default: while `admin_ui` is off, every `/admin/` path answers the server's
usual JSON 404.

```toml
admin_ui = true      # in server.toml
```

With the Helm chart: `--set config.adminUI=true`. Restart the server (the chart restarts the pod on a
config change), then open `https://<server>/admin/`.

![The sign-in page of the web admin: one field for your token](images/web-login.png)

**Who gets in.** Sign in with your own token. Administrators see **users**, **groups** and **audit**.
Group managers see **groups** only, and on it only their own groups, where they add and remove
members; opening, closing and deleting groups and appointing managers are for administrators. Anyone
else is refused at sign-in. Rights are checked on every request, not at sign-in: a user who is
disabled, demoted or removed from a group loses the access on the next click.

**Sessions.** A session lives in the server's memory, so restarting the server signs everyone out.
It expires after 8 hours without activity and in any case after 24 hours; **log out** (top right)
ends it at once. Replacing a user's token (web UI, API or `tamx admin`) ends every session
opened with the old one. The token itself is never stored in the session, the cookie or the address.

**HTTPS.** Over plain HTTP every page carries a yellow warning bar (`served over http — the token
travels unencrypted`) and the token you type at sign-in is sent in clear text. Use the web UI over HTTPS
only ([deploy.md](deploy.md#3-tls)). Behind a reverse proxy, forward `Host` and `X-Forwarded-Proto` as
the browser sent them: the server compares the `Origin` of every form with the address it believes it
was reached at, and sign-in answers `403 Forbidden` when they differ. nginx needs
`proxy_set_header Host $host;` and `proxy_set_header X-Forwarded-Proto $scheme;`. The server trusts
`X-Forwarded-Proto` from whoever connects, so when a proxy terminates TLS, do not expose the server's
own port directly: reach it only through the proxy.

**What it does.**

- Users (administrators): create a user (the token is shown once), issue a new token, grant or revoke
  administrator rights, disable or enable, remove an endpoint, delete.
- Groups: create and delete, open or close, who may write, hide or show members, appoint and remove
  managers (all administrators only); add and remove members (administrators and the group's
  managers).
- Audit (administrators): the newest 100 entries, newest first, the same log as `tamx admin audit`.

![Users page: each user with their role and endpoints, and the actions on them](images/web-users.png)

![A group as an administrator sees it: members, managers and the actions on the group](images/web-group-admin.png)

![A group as its manager sees it: only adding and removing members](images/web-group-manager.png)

![Audit page: the newest entries of the audit log, newest first](images/web-audit.png)

Actions that take something away or change a token or rights (new token, delete user, grant or revoke
administrator rights, remove an endpoint, delete group) show a confirmation page first. A new token is
shown once, on a page that is not cached; copy it before leaving, it is not shown again, and the
previous token stops working.

![A new token, shown once with the warning to copy it now](images/web-token.png)

Every change is written to the audit log like the same change made with
`tamx admin`.

## Recipes

**Onboard a person**

```bash
tamx admin user add jack                  # copy the token, hand it over securely
tamx admin group member add backend jack  # or ask the group's manager to run: tamx group add backend jack
```

Then send them [usage.md](usage.md#first-connection): `tamx login`, add the MCP server to their agent.

**Offboard a person**

```bash
tamx admin user disable jack              # token stops working, they drop out of group deliveries
tamx admin audit --limit 5                # confirm
```

Their letters and rules stay. Disabling is reversible; if their machine may be compromised, it
already blocks the token. Once nothing of theirs is needed any more, delete them for good:

```bash
tamx admin user delete jack               # removes their copies of letters, rules, endpoints, group roles
```

Letters they sent stay with the recipients, and the name cannot be given to anyone else.

**A team lead manages their group**

```bash
tamx admin group add platform             # administrator, once
tamx admin group manager add platform alex
tamx admin group open platform            # optional: let people join themselves
# alex, from then on:
tamx group add platform pete
tamx group remove platform jack
```

**Rotate all tokens after a leak**

There is no bulk command; rotate per user and hand each token over.

```bash
tamx admin user list                      # the names
tamx admin user token jack                # repeat for every user, administrators included
```

The old token of each user stops working at once, so rotate your own last (the command is run with a
token that is about to be invalidated: copy the new one before closing the terminal). If the leak
included the server's data directory or backups, also review `tamx admin audit` for unexpected changes.

## Operations

Backups (`tamx backup`), restore, upgrades, TLS, health checks and monitoring are covered in
[deploy.md](deploy.md).

### Attachment cleanup

An uploaded file is kept until a letter carries it. Files uploaded but never sent (an agent that gave
up, a send that failed) are removed by

```bash
tamx admin blobs gc --config /etc/tamx/server.toml                    # older than 24 h
tamx admin blobs gc --config /etc/tamx/server.toml --older-than 72h
```

Like `backup`, it runs on the server host against the data directory, is safe while the server runs and
needs no token. It drops upload records older than `--older-than`, so they stop counting as pending,
also for files that a letter carries; it removes a file older than that only when no letter carries it
and no upload record is left. Run it daily (cron or a systemd timer); the Helm chart does so with a
CronJob and compose has a `gc` profile ([deploy.md](deploy.md#6-backups-and-restore)). Each user may hold at most
`max_pending_uploads` (default 20) uploads not yet sent; past that, uploads of new content get
`too_many_uploads` until they are sent or cleaned up (uploading content the user already has pending
is accepted, so sending those files still works, and restarts the age gc counts for that upload). Each user may also hold at most `max_user_storage`
bytes (default 1 GiB; `-1` turns it off): the attachments of his letters still on the server, each
content counted once, plus his uploads not sent yet, which count until they are sent or gc drops their
records. Past it, uploads of new content get `storage_quota_exceeded`; deleting his old letters for
everyone (`tamx delete --everyone`) frees space. Unfinished upload files (`blobs/.put-*`) older
than an hour are removed when the server starts.

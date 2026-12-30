# Installing and configuring tamx

Two roles: the **administrator** installs the server and creates users; a **member** installs the client
and connects their agent. Client and server are the same `tamx` binary.

After this guide: [usage.md](usage.md) (sending, reading, rules, safety), [admin.md](admin.md) (users, groups,
roles) and [deploy.md](deploy.md) (operations).

## 1. Server

### 1.1 Binary

Releases are built by the `.github/workflows/release.yml` workflow (GoReleaser) on every `v*` tag:
`tamx_<version>_<os>_<arch>.tar.gz` archives (`.zip` for Windows) for darwin/linux/windows × amd64/arm64
and a `SHA256SUMS` file are published in GitHub Releases. Download them from the
Releases page (or with `gh release download`), or build it yourself: `go build -o tamx ./cmd/tamx`.

```bash
V=0.9.0; OS=linux; ARCH=amd64     # darwin | linux | windows; amd64 | arm64
gh release download "v$V" -R shidoh/tamx -p "tamx_${V}_${OS}_${ARCH}.tar.gz" -p SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS   # macOS: shasum -a 256 --ignore-missing -c SHA256SUMS
tar xzf "tamx_${V}_${OS}_${ARCH}.tar.gz" tamx
sudo install -m 0755 tamx /usr/local/bin/tamx
tamx version
```

The binaries are not signed. On macOS an archive downloaded with a browser or a messenger is
quarantined and Gatekeeper refuses to run `tamx`; clear the flag once:
`xattr -d com.apple.quarantine /usr/local/bin/tamx`. On Windows, unpack `tamx.exe` from the `.zip`
into a folder on `PATH`.

### 1.2 Config

A sample with all keys is in `deploy/server.example.toml`:

```toml
listen   = "127.0.0.1:8443"  # address (required)
data_dir = "/var/lib/tamx"   # tamx.db database and blobs/ attachments (required)
team     = "corp"             # the part of the address after "@" (required)

# tls_cert = "/etc/tamx/fullchain.pem"
# tls_key  = "/etc/tamx/privkey.pem"

# max_body        = 65536      # letter body, bytes (default 64 KiB)
# max_attachment  = 52428800   # one attachment, bytes (default 50 MiB)
# max_attachments = 10         # attachments per letter (default 10)
# max_pending_uploads = 20     # uploads per user not yet sent in a letter (default 20)
# max_user_storage = 1073741824 # bytes one user holds: attachments of his letters plus
#                               # unsent uploads (default 1 GiB; -1 = no limit)

# log_format = "text"          # text | json (JSON lines on stdout)

# clients_dir = "/clients"     # binaries for `tamx self-update`; the image ships them here

# admin_ui = false             # serve the admin web UI at /admin/ (default off; use it over HTTPS)
```

An unknown key in the config is a startup error.

**Listen address.** The sample listens on loopback (`127.0.0.1:8443`): put a TLS-terminating reverse
proxy in front, or set `tls_cert`/`tls_key`. Use `0.0.0.0:8443` only when the server must accept
connections from other hosts and sits behind TLS or a proxy; plain HTTP on a public address exposes
tokens and letters. Inside a container `0.0.0.0` is required (the runtime publishes the port), as in
the Docker, compose and Helm examples.

**TLS.** If both `tls_cert` and `tls_key` are set, the server serves HTTPS itself; `init` and `serve`
check that the pair loads. Setting only one of them is not allowed. Without them the server speaks plain HTTP: do this only behind a reverse proxy that
terminates TLS (nginx, Caddy) or on a closed network, because the token travels in clear text. The
address for clients is `https://…` in the first case and the proxy's address in the second.

### 1.3 First run

```bash
sudo useradd --system --home /var/lib/tamx --shell /usr/sbin/nologin tamx
sudo mkdir -p /etc/tamx /var/lib/tamx && sudo chown tamx: /var/lib/tamx
sudo cp deploy/server.example.toml /etc/tamx/server.toml   # edit team, TLS

sudo -u tamx tamx init --config /etc/tamx/server.toml --admin sam
# prints the administrator token once (alone on stdout; the label goes to stderr); save it
```

`init` creates the database and the first administrator. `init` and `serve` run with umask 0077; the
data directory and attachment directories are created with mode 0700, and the database (`tamx.db`
with its `-wal`/`-shm` files) and attachment files get mode 0600. The server stores only a hash of the token; a
lost token is reissued with `tamx admin user token`; see [admin.md](admin.md#users).

### 1.4 systemd

```bash
sudo cp deploy/tamx.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now tamx
journalctl -u tamx -f
```

The unit runs `/usr/local/bin/tamx serve --config /etc/tamx/server.toml` as user `tamx`; data is written
only to `/var/lib/tamx` (if your `data_dir` is different, adjust `ReadWritePaths`). The certificates must
be readable by user `tamx`.

The unit grants no capabilities (`CapabilityBoundingSet=` is empty), so `listen` must use a port of 1024
or above. To listen on a port below 1024 (for example 443), add an override with
`sudo systemctl edit tamx`:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
```

At start the server logs one line with the listen address, team, TLS on/off, data directory and version.
With TLS off on a non-loopback address it also logs a warning: put TLS or a reverse proxy in front.

### 1.5 Docker

Image: `ghcr.io/shidoh/tamx:<tag>` (and `:latest`) is published by the same release workflow on every `v*`
tag. Or build it yourself: `docker build -t tamx .` (in the image `/data` is a volume, the port is 8443, and the
process does not run as root). Below the image is called `tamx`; substitute `ghcr.io/shidoh/tamx:<tag>`
if you use the prebuilt one. The config is at `/data/server.toml`; inside the image
`data_dir = "/data"` and `listen = "0.0.0.0:8443"`.

```bash
# server.toml alongside: listen = "0.0.0.0:8443", data_dir = "/data", team = "corp"
docker run --rm -v tamx-data:/data -v "$PWD/server.toml:/data/server.toml:ro" \
  --entrypoint /tamx tamx init --config /data/server.toml --admin sam

docker run -d --name tamx -p 127.0.0.1:8443:8443 \
  -v tamx-data:/data -v "$PWD/server.toml:/data/server.toml:ro" tamx
```

`init` needs `--entrypoint /tamx`: the image's entrypoint starts `serve` right away. The port is
published on the host's loopback only, as in compose: put a TLS-terminating reverse proxy on the host
in front. To serve HTTPS from the container itself instead, mount the TLS certificates into it, give
their paths in `server.toml` and publish the port with `-p 8443:8443`.

Docker Compose with automatic HTTPS (Caddy) and backups, the Helm chart for Kubernetes, backups,
restore, upgrades and monitoring are covered in [deploy.md](deploy.md).

## 2. Client

Install the same binary as in [1.1](#11-binary) on every machine that talks to the server, then log in
with the token the administrator gave you:

```bash
tamx login --server https://tamx.example.com:8443 --token -
# paste the token, press Enter
# Logged in as jack@corp.
```

`--token -` reads the token from stdin (or set `TAMX_TOKEN`), keeping it out of the shell history
and the process list; `--token <token>` also works.

`login` verifies the token and saves the account to the config (account `default` if `--account` is not
given). Additional flags:

- `--inbox-dir DIR`: where `read` saves letters and attachments (default `~/.local/share/tamx/inbox`, or
  `$XDG_DATA_HOME/tamx/inbox`; `%LocalAppData%\tamx\inbox` on Windows). An existing `~/tamx/inbox`
  from tamx 0.3.0 and older stays in use until you move it or set `inbox_dir`;
- `--allow DIR`: a folder the agent is allowed to attach files from (repeatable; each `login` with
  `--allow` replaces the saved list);
- `--ca-file FILE`: a PEM file with the CA that signed the server's certificate, for a server on
  HTTPS with a certificate from a private CA. It is trusted for this account on top of the system CAs
  (it does not replace them). The path is saved as an absolute one; a later `login` of the same
  account to the same server URL without `--ca-file` keeps it;
- `--account NAME`, `--default`: several servers, see [usage.md](usage.md#multiple-accounts);
- `--replace`: replace a saved account of the same name that belongs to another team, server URL or
  user. Without it `login` changes nothing and says what to type, since the saved token was shown only
  once. A moved server (`http://` to `https://` included) needs it; a rotated token does not. The
  saved `ca_file` is kept only for the same server URL; on another URL it is not used (`login` says so),
  so give `--ca-file` if the new server needs a private CA.

The config is `<os.UserConfigDir()>/tamx/config.toml` (`~/Library/Application Support/tamx/` on macOS,
`~/.config/tamx/` on Linux), mode 0600. Use the `TAMX_CONFIG` variable for another path. Fields:

```toml
machine         = "laptop"        # this machine's name in endpoints; defaults to the short hostname
inbox_dir       = "~/.local/share/tamx/inbox"   # omit for the default
allowed_dirs    = ["~/Documents/notes/team"]
default_account = "default"
mcp_attachments = true            # false: agents neither save received files nor attach files
mcp_rules       = true            # false: agents get no rules tool
mcp_mail_hint   = true            # false: tool results do not mention new letters

[[accounts]]
name       = "default"
server_url = "https://tamx.example.com:8443"
token      = "…"
team       = "corp"                # learned from the server at login
ca_file    = "~/certs/corp-ca.pem" # optional: CA of a server with a private certificate
```

`ca_file` belongs to one account, since a CA belongs to its server; a leading `~` is expanded. Every
connection of that account uses it: commands, `tamx mcp` and `tamx self-update`. A missing file, or
one without a PEM certificate, fails that account's calls with an error naming the file; the other
accounts keep working.

`mcp_attachments` and `mcp_rules` limit what agents can do through `tamx mcp`; both are on when
absent, and the CLI is not affected. There is no command for them: edit `config.toml` and restart
the agent (its `tamx mcp`). With `mcp_attachments = false` the agent's `read` saves nothing and lists
the letter's files by name and size (you save them with `tamx read <team#id>`), and `send` and `reply`
refuse files. With `mcp_rules = false` the agent has no `rules` tool. See
[usage.md](usage.md#safety) for why you might turn them off. The third switch, `mcp_mail_hint`, limits
nothing the agent can do: with `false`, tool results no longer mention
[new letters](usage.md#new-letters-the-agent-has-not-seen). It too takes effect when the agent's
`tamx mcp` restarts.

`tamx tui` keeps unfinished letters, unencrypted, in `~/.local/share/tamx/drafts` (or
`$XDG_DATA_HOME/tamx/drafts`; `%LocalAppData%\tamx\drafts` on Windows); `inbox_dir` does not move
that folder. See [usage.md](usage.md#drafts).

Containers and CI runners often get a random hostname, so every run would be a new endpoint. Set
`machine` in their config (for example `machine = "ci"`): a user keeps at most 20 endpoints, and past
that each new one replaces the endpoint seen least recently.

An unknown key in the config is an error. An old config with `server_url` and `token` at the top level
is read as a single `default` account and is not rewritten until you run `login` again.

To check: `tamx directory` lists the users and groups you can write to.

### Updating the client

`tamx version` prints the version of this client and of the server of every account (only
`--account`'s with `--account`); `tamx version --client` prints only the client's and needs no
network:

```
Client Version: 0.9.0
Server Version: 0.9.0
```

With several accounts each server gets its own line, `Server Version (<account>): …`. An unreachable
server is reported on stderr and the command exits with status 1. Before the first `tamx login` there
is no server to ask: `tamx version` prints the client line, a hint on stderr, and exits with status 0.

When the server runs a newer tamx, every CLI command ends with a line on stderr, and the agent
mentions it once per session:

```
tamx 0.9.0 is available (the server https://tamx.example.com runs it), this is 0.8.1: update with `tamx self-update`
```

`tamx self-update` downloads the binary for this machine from your server (if the administrator
enabled it, see [deploy.md](deploy.md#7-upgrades)), checks its size and SHA-256, runs it once to check
its version, and puts it in place of the running one. `--check` only reports. Restart your agents
afterwards: a running `tamx mcp` keeps the old version.

Over plain HTTP anyone on the network path could swap the binary, so `self-update` refuses a
`http://` server on another machine unless you pass `--allow-http`. A development build (one not
built from a release tag) is replaced only with `--force`. Homebrew and Scoop packages are not
published yet (see [releasing.md](releasing.md)); once they are, `self-update` refuses a tamx
installed by one of them and names the command that updates it (`brew upgrade tamx`,
`scoop update tamx`).

A person can do from the CLI everything the agent can; see [usage.md](usage.md). For reading and
writing mail in the terminal there is also `tamx tui`, a full-screen client
([usage.md](usage.md#terminal-ui)). Users and groups are
created by an administrator: [admin.md](admin.md).

## 3. Connecting an agent

The agent runs `tamx mcp` as a stdio MCP server. There are fourteen tools: `send`, `reply`, `inbox`, `read`,
`thread`, `watch`, `move`, `delete`, `rules`, `directory`, `close`, `reopen`, `take`, `drop` (no `rules`
with `mcp_rules = false`). `tamx mcp` flags: `--client` (the harness name: it is written into letters
and yields the endpoint `<client>.<machine>`, default `mcp`),
`--repo` (the repository for attachments; defaults to the git root of the current directory).

The server also sends the agent short instructions on how to work with mail, and annotates every tool,
so a client that supports annotations can tell the read-only tools (`inbox`, `watch`, `directory`)
from those that can remove something (`delete`, `rules`).

### Claude Code

```bash
claude mcp add --scope user tamx -- tamx mcp --client claude-code
```

### Hermes

In `~/.hermes/config.yaml`:

```yaml
mcp_servers:
  tamx:
    command: tamx
    args: [mcp, --client, hermes]
```

`tamx` must be in the agent's `PATH`; otherwise give the full path in `command`.

What the agent may attach, how to phrase requests to it, and the safety notes are in
[usage.md](usage.md#everyday-operations) and [usage.md](usage.md#safety). The agent attaches files only
from the repository and `allowed_dirs`; set the extra folders at login with `--allow`.

## 4. Uninstalling

- **Client:** remove the MCP server from each harness (`claude mcp remove tamx`, the `tamx` block in
  `~/.hermes/config.yaml` and the like), delete the binary, the config directory
  (`~/Library/Application Support/tamx/` on macOS, `~/.config/tamx/` on Linux) and, if you do not need
  the saved letters, the inbox directory (`~/.local/share/tamx/inbox`, or `~/tamx/inbox` from older versions),
  and the drafts of `tamx tui` (`~/.local/share/tamx/drafts`).
- **systemd:** `systemctl disable --now tamx`, remove the unit, the binary, `/etc/tamx` and, to drop the
  data, `/var/lib/tamx` and the backup directory; `userdel tamx`.
- **Compose:** `docker compose down`; `docker volume rm tamx-data tamx-backup` deletes the data.
- **Helm:** `helm uninstall <release>`. The backup PVC is kept on purpose (`helm.sh/resource-policy: keep`)
  and the data PVC of the StatefulSet is not deleted by Helm either; delete both with `kubectl delete pvc`
  when you mean to drop the data.

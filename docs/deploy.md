# Deploying the tamx server

Installing the binary and the config are described in [setup.md](setup.md); users and groups in [admin.md](admin.md). This page
covers running the server in production: compose or Kubernetes, TLS, backups, upgrades and monitoring.

## 1. Choosing a method

| Method | When | What is included |
|---|---|---|
| systemd (`deploy/tamx.service`) | a single VM, no Docker | a sandboxed unit; backup via cron + `tamx backup` |
| Docker Compose (`deploy/compose/`) | a single VM with Docker | server, Caddy with automatic HTTPS (`tls` profile), backup (`backup` profile), attachment cleanup (`gc` profile) |
| Helm (`deploy/helm/tamx/`) | you have Kubernetes | StatefulSet, PVC, probes, Ingress, backup and attachment cleanup CronJobs, NetworkPolicy |

Any of them is enough for a team of up to a few dozen people: the load is a handful of requests per minute.

## 2. One replica, and why

The database is SQLite and attachments are files in `<data_dir>/blobs`. Both live on one volume and are
served by **one** process: a second instance on the same volume or on a copy of the data will diverge
from the first. There is no horizontal scaling, and none is planned.

- Compose: a single `tamx` service; do not use `--scale`.
- Kubernetes: a StatefulSet with exactly 1 replica, a `ReadWriteOnce` PVC. The chart has no
  `replicaCount`; the number is hard-coded. On upgrade the old pod stops before the new one starts
  (downtime is seconds, or longer when the new version migrates a large database).

## 3. TLS

TLS is terminated at the entry point; inside, the server listens on plain HTTP:

- **Compose:** the `tls` profile starts Caddy, which obtains a Let's Encrypt certificate for `DOMAIN`
  from `.env` by itself. You need a DNS record pointing to the host and ports 80 and 443 open.
- **Kubernetes:** an Ingress (`ingress.enabled=true`) with `tls[].secretName`; the certificate is a
  Secret, usually issued by cert-manager (the `cert-manager.io/cluster-issuer` annotation in
  `ingress.annotations`).
- **Without a proxy** (systemd): `tls_cert`/`tls_key` in `server.toml`, see setup.md.

The admin web UI (`admin_ui = true`, Helm `config.adminUI=true`, off by default; see
[admin.md](admin.md#web-admin)) must be reached over HTTPS: sign-in sends the token. The proxy must
forward `Host` and `X-Forwarded-Proto` unchanged, otherwise sign-in answers 403.

A certificate from a private CA works too: give clients the CA certificate (PEM) and have them log in
with `tamx login … --ca-file ca.pem` (or set `ca_file` for the account in the client config, see
[setup.md](setup.md#2-client)). No insecure flags are needed; `tamx self-update` checks the server the
same way.

When the address clients use changes (`http://` to `https://`, another host or port), each member logs in
again with `tamx login … --account NAME --replace`: without `--replace`, `login` does not move a saved
account to another URL. Members whose new server needs a private CA pass `--ca-file` again: the saved
`ca_file` is not carried over to another URL.

The request body limit on the proxy must be larger than `max_attachment` (50 MiB by default): in the
`Caddyfile` it is `request_body max_size 60MB`, in the chart the annotation
`nginx.ingress.kubernetes.io/proxy-body-size: "60m"`. If you raise `max_attachment`, raise it too.

`tamx watch` and the agent's `watch` tool hold a request open for up to 50 seconds while they wait
for a letter. The proxy must let an upstream stay silent at least that long; the ingress-nginx
default (60 s) is enough. A proxy with a shorter read timeout cuts the wait short, and the client
then retries.

## 4. Docker Compose

```bash
cd deploy/compose
cp .env.example .env            # DOMAIN=…; TAMX_IMAGE is empty, so the image is built from the Dockerfile,
                                #   or set TAMX_IMAGE=ghcr.io/shidoh/tamx:<tag>
$EDITOR server.toml             # team = "…"
docker compose up -d            # server on 127.0.0.1:8443
docker compose exec tamx /tamx init --config /etc/tamx/server.toml --admin <your-name>
#   the administrator token is printed once; save it
docker compose --profile tls up -d   # Caddy: https://$DOMAIN
```

The container: the process runs as uid 65532, with a read-only root filesystem, no capabilities and
`no-new-privileges`; it writes only to the `tamx-data` volume (`/data`). The healthcheck is
`tamx healthcheck` (the distroless image has no shell or curl). There are no secrets in the compose
files or `.env`: tokens live in the database.

**Building the image here.** With `TAMX_IMAGE` empty, compose builds the image from the checkout.
Check out a release tag (`git checkout v0.9.0`) and set `TAMX_VERSION=0.9.0` in `.env`: the server
then reports that version and hands out client binaries for `tamx self-update`. Left empty, the build
is a development one (version `dev`) and the image carries no client binaries. A released image
(`TAMX_IMAGE`) needs no `TAMX_VERSION`.

## 5. Kubernetes (Helm)

```bash
helm install tamx deploy/helm/tamx -n tamx --create-namespace \
  --set config.team=corp \
  --set image.tag=<version> \
  --set ingress.enabled=true --set 'ingress.hosts[0].host=tamx.example.com' \
  --set 'ingress.tls[0].secretName=tamx-tls' --set 'ingress.tls[0].hosts[0]=tamx.example.com'
kubectl -n tamx exec statefulset/tamx -- /tamx init --config /etc/tamx/server.toml --admin <your-name>
```

The image `ghcr.io/shidoh/tamx:<tag>` (and `:latest`) is published by the release workflow on every `v*`
tag; `image.repository` points to it by default, and `image.tag` defaults to the chart's `appVersion`
(omit `--set image.tag` to run the version the chart was released with).
If you build your own image, push it to your registry and set `image.repository` (and
`imagePullSecrets` if the registry needs credentials).

Without `ingress.tls` the Ingress serves plain HTTP, and `helm install` (NOTES) warns that tokens and
letters travel unencrypted. Leave `tls` out only when TLS ends in front of the ingress controller (a
cloud load balancer, for example).

The chart's object names are `<fullname>`: the release name if it already contains `tamx`, otherwise
`<release>-tamx` (or `fullnameOverride`). In the example above the release is `tamx`, so the StatefulSet
is `statefulset/tamx`. `helm status <release>` (NOTES) prints the exact names.

- `server.toml` is rendered from `values.config` into a ConfigMap; changing the config restarts the pod.
- The admin web UI is off; `--set config.adminUI=true` serves it at `/admin/` (key `admin_ui` in
  `server.toml`). Open it through the HTTPS ingress, see [admin.md](admin.md#web-admin).
- securityContext: `runAsNonRoot`, uid/gid/fsGroup 65532 (`fsGroupChangePolicy: OnRootMismatch`, so
  volume permissions are not rewritten recursively on every start), `readOnlyRootFilesystem`, drop ALL,
  seccomp `RuntimeDefault`; `/tmp` is an emptyDir.
- The StatefulSet refers to an ordinary (not headless) Service: with a single replica, pod DNS names are
  not needed.
- Probes: startup and liveness `/healthz`, readiness `/readyz`. The startup probe gives the first
  start `startupProbe.periodSeconds` × `startupProbe.failureThreshold` (30 minutes by default) to
  migrate the database before liveness checks begin.
- `networkPolicy.enabled=true` admits traffic to the server only from the ingress controller's namespace
  (`networkPolicy.ingressFrom`, by default `kubernetes.io/metadata.name: ingress-nginx`) and, with
  `networkPolicy.denyEgress=true`, forbids outgoing connections, which the server does not need.

## 6. Backups and restore

`tamx backup --config server.toml --out DIR [--keep N]`:

- a database snapshot: `VACUUM INTO` to `DIR/tamx-<UTC YYYYMMDDTHHMMSSZ>.db` over a separate
  connection; it is consistent and **taken while the server is running**, and does not block writes;
- attachments: to `DIR/blobs/<aa>/<sha256>`, only missing ones are copied, and the sha256 of each copy
  is verified (the backup is incremental: an attachment file never changes);
- `--keep N` (default 7) keeps the N latest database snapshots, by the time in their names, and deletes
  older ones; the snapshot just written always stays. It touches only files named `tamx-*.db`.
  `--keep 0` deletes nothing. Attachments are never deleted. A snapshot dated in the future (a clock
  that was wrong once) is reported on stderr: it counts as one of the newest until you delete it.

Where to run it:

- **systemd (host install):** `/var/backups` belongs to root, so create the backup directory for
  user `tamx` once:
  ```bash
  sudo install -d -o tamx -g tamx -m 0700 /var/backups/tamx
  ```
  Then add backup and attachment cleanup to the crontab of user `tamx` (`sudo crontab -u tamx -e`;
  cron's `PATH` has no `/usr/local/bin`, so give the full path):
  ```
  15 3 * * * /usr/local/bin/tamx backup --config /etc/tamx/server.toml --out /var/backups/tamx
  30 3 * * * /usr/local/bin/tamx admin blobs gc --config /etc/tamx/server.toml
  ```
- **Compose:** `docker compose --profile backup run --rm backup` writes to the `tamx-backup` volume;
  the schedule is a cron job on the host (an example is in `compose.yaml`).
- **Helm:** a CronJob (`backup.enabled`, on by default, daily at 03:15) writes to a separate PVC
  `<fullname>-backup` (it survives `helm uninstall`). The data volume is `ReadWriteOnce`, so the job
  is scheduled on the server's node (podAffinity). A run that has not started an hour after its
  schedule is skipped (`backup.startingDeadlineSeconds: 3600`) and one still running after an hour is
  stopped (`backup.activeDeadlineSeconds: 3600`), so a stuck or Pending pod does not block the
  following nights. To run it out of schedule:
  `kubectl create job --from=cronjob/<fullname>-backup <fullname>-backup-$(date +%s)` (a job name
  can be used only once).

**Attachment cleanup.** Files uploaded but never sent in a letter are removed by
`tamx admin blobs gc --config server.toml [--older-than 24h]`, run like `backup` (same host or
container, same schedule; safe while the server runs). See [admin.md](admin.md#attachment-cleanup).
It works on the data directory, not through the API, so it needs no token. It removes only files no
letter carries and that were uploaded longer ago than `--older-than`; attachments of existing letters
are never touched.
- **systemd (host install):** the second crontab line above.
- **Compose:** `docker compose --profile gc run --rm gc`; schedule it from the host's cron next to the
  backup: `45 3 * * * cd /opt/tamx/deploy/compose && docker compose --profile gc run --rm gc`.
- **Helm:** a CronJob `<fullname>-gc` (`gc.enabled`, on by default, daily at 03:45, `gc.olderThan: 24h`)
  mounts the data volume like the backup job and runs on the server's node. Its deadlines work the same
  way (`gc.startingDeadlineSeconds: 3600`, `gc.activeDeadlineSeconds: 1800`). To run it out of schedule:
  `kubectl create job --from=cronjob/<fullname>-gc <fullname>-gc-$(date +%s)`.

A backup on the same disk protects against mistakes but not against losing the disk: copy `DIR` off the
machine (restic, rclone, volume snapshots).

**File modes.** Since 0.1.1 the server creates the data directory, the database, attachment
directories and files, and backup output owner-only (0700 for directories, 0600 for files). Tools that
read them (restic, rclone, a copy job) must run as the server's user or as root. Directories created
by older versions keep their modes; `chmod -R go-rwx` on `data_dir` and `DIR` makes them match.

**Restore:** the server returns to the snapshot. Letters sent after it are lost, and their numbers
(`corp#57`) are given again to new letters, so tell the users: a number they noted from that time may
now name a different letter.

1. Stop the server (`systemctl stop tamx` / `docker compose stop tamx` /
   `kubectl scale statefulset/<fullname> --replicas=0`).
2. In `data_dir`, delete `tamx.db-wal` and `tamx.db-shm`, replace `tamx.db` with the chosen
   `tamx-….db` snapshot, and copy everything from `DIR/blobs/` into `data_dir/blobs/` (without
   overwriting, keeping the 0600 modes: `cp -Rnp`). The files must be owned by the server's user
   (uid 65532 in containers).
3. Start the server and check `/readyz`, then run `tamx inbox` yourself.

**Compose**, step 2: the volumes are `tamx-data` and `tamx-backup` (the names are fixed in
`compose.yaml`), using a temporary container running as the server's uid. Pause the host's cron
lines for `backup` and `gc` meanwhile: they would start the server again (`depends_on`).

```bash
cd deploy/compose
docker compose stop tamx
docker run --rm -v tamx-backup:/backup alpine:3.25 ls /backup        # pick a tamx-….db snapshot
SNAP=tamx-20261201T031500Z.db
docker run --rm -u 65532 -e SNAP="$SNAP" -v tamx-data:/data -v tamx-backup:/backup alpine:3.25 sh -c '
  set -e
  test -f "/backup/$SNAP"
  rm -f /data/tamx.db-wal /data/tamx.db-shm
  cp "/backup/$SNAP" /data/tamx.db
  mkdir -p /data/blobs
  cp -Rnp /backup/blobs/. /data/blobs/'
docker compose start tamx
```

**Kubernetes**, step 2: with the StatefulSet scaled to 0, start a temporary pod that mounts the data
volume (`data-<fullname>-0`) and the backup volume (`<fullname>-backup`) as the server's uid, then copy
as in the Compose example:

```bash
NS=tamx; NAME=tamx; SNAP=tamx-20261201T031500Z.db
kubectl -n $NS scale statefulset/$NAME --replicas=0
kubectl -n $NS run tamx-restore --rm -i --restart=Never --image=alpine:3.25 --overrides='{
  "spec": {"securityContext": {"runAsNonRoot": true, "runAsUser": 65532, "runAsGroup": 65532,
      "fsGroup": 65532, "seccompProfile": {"type": "RuntimeDefault"}},
    "containers": [{"name": "tamx-restore", "image": "alpine:3.25", "stdin": true,
      "securityContext": {"allowPrivilegeEscalation": false, "capabilities": {"drop": ["ALL"]}},
      "command": ["sh", "-c", "set -e; test -f /backup/'$SNAP'; rm -f /data/tamx.db-wal /data/tamx.db-shm; cp /backup/'$SNAP' /data/tamx.db; mkdir -p /data/blobs; cp -Rnp /backup/blobs/. /data/blobs/"],
      "volumeMounts": [{"name": "data", "mountPath": "/data"}, {"name": "backup", "mountPath": "/backup"}]}],
    "volumes": [{"name": "data", "persistentVolumeClaim": {"claimName": "data-'$NAME'-0"}},
      {"name": "backup", "persistentVolumeClaim": {"claimName": "'$NAME'-backup"}}]}}'
kubectl -n $NS scale statefulset/$NAME --replicas=1
```

The pod meets the Pod Security `restricted` profile. Both volumes are ReadWriteOnce: if they sit on different nodes, the pod cannot start; then restore in
two steps (copy the snapshot out of the backup volume with `kubectl cp` from a pod on its node).

## 7. Upgrades

1. Take a backup (`tamx backup` / run the job manually).
2. Change the image or binary: `TAMX_IMAGE` in `.env` and `docker compose up -d`; with an image
   built here, `git fetch --tags && git checkout v<new>`, set `TAMX_VERSION` in `.env`, then
   `docker compose up -d --build`;
   `helm upgrade … --set image.tag=…`; for systemd, replace `/usr/local/bin/tamx` and run
   `systemctl restart tamx`.
3. Schema migrations are applied automatically at startup. Rolling back a version after a migration is
   possible only by restoring the backup from step 1.
4. Within API v1 changes are compatible: old clients keep working. If a client gets
   "upgrade tamx client", upgrade the client; `tamx self-update` still works for it, because the
   server hands out its binaries to clients of any API version.
5. Upgrade the server first, then the clients: a newer client may use API calls an older server does
   not have (0.2.0's `delete`, for one). Members upgrade by replacing the `tamx` binary on each machine
   (see [setup.md](setup.md#11-binary)); the agents' harnesses must be restarted afterwards, because a
   running `tamx mcp` keeps the old binary. Read the release's "Upgrade notes" in the changelog first.
6. Members learn about the new version by themselves: every answer names the server's version
   (`X-Tamx-Server`), and an older client says so after each command. With `clients_dir` set the
   server also hands out the binaries, so members run `tamx self-update` instead of downloading
   archives. The image ships them in `/clients` (about 40 MB for darwin, linux and windows on amd64
   and arm64); the compose example and the Helm chart (`config.clientsDir`) turn it on. Anyone who
   reaches the server can download them, without a token, as from the Releases page. A broken
   `clients_dir` is logged as a warning and does not stop the server.

## 8. Monitoring

- `GET /healthz`: the process is alive; always `200 {"status":"ok"}`.
- `GET /readyz`: the database responds (`SELECT 1`, 2 s) and the attachments directory is writable:
  `200 {"status":"ok"}` or `503 {"status":"not_ready","reason":"…"}`.
- Both checks need no authorization and no API version header; successful calls are not logged.
- `tamx healthcheck [URL]` or `tamx healthcheck --url URL` (default `http://127.0.0.1:8443/readyz`,
  timeout 3 s): exit code 0 only on 200; intended for a container healthcheck.
- Logs: `log_format = "json"` in `server.toml` gives JSON lines on stdout (method, path, status,
  duration in nanoseconds, the user's name and the remote address; behind a proxy that is the proxy's
  address). Tokens, query parameters and letter bodies never reach the log. The default is `text`.
  At start the server logs its listen address, team, TLS state, data directory and version, and warns
  when it serves plain HTTP on a non-loopback address.
- Timeouts: a request must be read, and its answer written, within 15 minutes (enough for a 50 MiB
  attachment on a slow link); headers within 10 seconds.

## 9. Volume sizes

- **Data:** the database is megabytes (letters are text up to 64 KiB); most of the space goes to
  attachments, which are kept indefinitely, with identical files stored once. Estimate:
  (attachments per day × average size × 365) per year ahead; the chart default is 5Gi.
- **Backup:** attachments once plus N database snapshots; the chart default is 10Gi. If the backup
  volume is smaller than the data volume, it fills up first, so watch both.
- **Per-user quota:** `max_user_storage` (default 1 GiB, Helm `config.maxUserStorage`, `-1` for no
  limit) caps the attachments one user holds: his letters' attachments still on the server, each
  content counted once, plus uploads not sent yet. It frees up when letters are deleted for everyone
  (`tamx delete --everyone`, an administrator) and when gc drops upload records older than a day.
  Plan the volume for users × quota at worst, and still alert on volume usage (for example at 80%).

## 10. Token rotation

Tokens are stored only as SHA-256 hashes. To give a person a new token, run
`tamx admin user token <name>`: the old one stops working immediately; hand over the new one, and the
person runs `tamx login` again. Do this when someone leaves the team, a client config leaks, or a
machine is lost. An administrator's token is rotated the same way by another administrator (or by
themselves; the new token is printed once).

## 11. Checklist before handing out to users

- [ ] From outside, the server is reachable only over HTTPS; port 8443 is not published externally
      (compose publishes it on 127.0.0.1).
- [ ] `team` in the config is final (changing it changes the address of every letter).
- [ ] `/readyz` returns 200 through the external address; `tamx login` from a user's machine succeeds.
- [ ] The body limit on the proxy is larger than `max_attachment`; a letter with a ~10 MiB attachment
      gets through.
- [ ] A backup has been run manually once, the snapshot opens, the schedule is enabled, and the backup
      directory is copied off the machine.
- [ ] Restore has been rehearsed on a copy (section 6).
- [ ] JSON logs are collected; there is an alert on `/readyz` != 200 and on volumes filling up.
- [ ] The administrator token is saved in a password manager; a second administrator exists.

# Развёртывание сервера tamx

Установка бинарника, конфиг и заведение людей описаны в [setup.md](setup.md). Здесь — как держать
сервер в эксплуатации: compose или Kubernetes, TLS, бэкапы, обновления и мониторинг.

## 1. Выбор способа

| Способ | Когда | Что в комплекте |
|---|---|---|
| systemd (`deploy/tamx.service`) | одна ВМ, без Docker | юнит с песочницей; бэкап — cron + `tamx backup` |
| Docker Compose (`deploy/compose/`) | одна ВМ с Docker | сервер, Caddy с автоматическим HTTPS (профиль `tls`), бэкап (профиль `backup`) |
| Helm (`deploy/helm/tamx/`) | есть Kubernetes | StatefulSet, PVC, probes, Ingress, CronJob бэкапа, NetworkPolicy |

Для команды до нескольких десятков человек хватает любого: нагрузка — единицы запросов в минуту.

## 2. Одна реплика — и почему

База — SQLite, вложения — файлы в `<data_dir>/blobs`. Оба живут на одном томе и обслуживаются
**одним** процессом: второй экземпляр на том же томе или на копии данных разойдётся с первым.
Горизонтального масштабирования нет и не планируется в MVP.

- Compose: один сервис `tamx`, не используйте `--scale`.
- Kubernetes: StatefulSet ровно на 1 реплику, PVC `ReadWriteOnce`. В чарте нет `replicaCount` —
  число зашито. При обновлении старый под останавливается до старта нового (простой — секунды).

## 3. TLS

TLS снимается на входе, сервер внутри слушает обычный HTTP:

- **Compose:** профиль `tls` поднимает Caddy, который сам получает сертификат Let's Encrypt для
  `DOMAIN` из `.env`. Нужны DNS-запись на хост и открытые порты 80 и 443.
- **Kubernetes:** Ingress (`ingress.enabled=true`) с `tls[].secretName`; сертификат — Secret,
  обычно от cert-manager (аннотация `cert-manager.io/cluster-issuer` в `ingress.annotations`).
- **Без прокси** (systemd): `tls_cert`/`tls_key` в `server.toml`, см. setup.md.

Предел тела запроса на прокси должен быть больше `max_attachment` (по умолчанию 50 MiB): в
`Caddyfile` — `request_body max_size 60MB`, в чарте — аннотация
`nginx.ingress.kubernetes.io/proxy-body-size: "60m"`. Подняли `max_attachment` — поднимите и его.

## 4. Docker Compose

```bash
cd deploy/compose
cp .env.example .env            # DOMAIN=…; TAMX_IMAGE пустой — образ соберётся из Dockerfile,
                                #   либо TAMX_IMAGE=ghcr.io/shidoh/tamx:<тег>
$EDITOR server.toml             # team = "…"
docker compose up -d            # сервер на 127.0.0.1:8443
docker compose exec tamx /tamx init --config /etc/tamx/server.toml --admin <ваше-имя>
#   токен администратора печатается один раз — сохраните
docker compose --profile tls up -d   # Caddy: https://$DOMAIN
```

Контейнер: процесс от uid 65532, корневая ФС только на чтение, без capabilities,
`no-new-privileges`; пишет только в том `tamx-data` (`/data`). Healthcheck — `tamx healthcheck`
(в distroless-образе нет шелла и curl). В compose-файлах и `.env` секретов нет: токены живут в базе.

## 5. Kubernetes (Helm)

```bash
helm install tamx deploy/helm/tamx -n tamx --create-namespace \
  --set config.team=corp \
  --set image.tag=0.1.0 \
  --set ingress.enabled=true --set 'ingress.hosts[0].host=tamx.example.com' \
  --set 'ingress.tls[0].secretName=tamx-tls' --set 'ingress.tls[0].hosts[0]=tamx.example.com'
kubectl -n tamx exec statefulset/tamx -- /tamx init --config /etc/tamx/server.toml --admin <ваше-имя>
```

Образ `ghcr.io/shidoh/tamx:<тег>` (и `:latest`) публикует release-workflow на каждый тег `v*`;
`image.repository` по умолчанию указывает на него, `image.tag` по умолчанию — `appVersion` чарта. Пока
репозиторий закрытый, пакет тоже закрыт: добавьте `imagePullSecrets` с токеном GitHub (`read:packages`)
или соберите `Dockerfile` и положите образ в свой реестр (`--set image.repository=…`).

Имена объектов чарта — `<fullname>`: имя релиза, если в нём уже есть `tamx`, иначе `<релиз>-tamx`
(или `fullnameOverride`). В примере выше релиз `tamx`, поэтому StatefulSet — `statefulset/tamx`. Точные
имена печатает `helm status <релиз>` (NOTES).

- `server.toml` собирается из `values.config` в ConfigMap; изменение конфига перезапускает под.
- securityContext: `runAsNonRoot`, uid/gid/fsGroup 65532 (`fsGroupChangePolicy: OnRootMismatch` —
  права тома не переписываются рекурсивно на каждом старте), `readOnlyRootFilesystem`, drop ALL,
  seccomp `RuntimeDefault`; `/tmp` — emptyDir.
- StatefulSet ссылается на обычный (не headless) Service: при одной реплике DNS-имена подов не нужны.
- Probes: liveness `/healthz`, readiness `/readyz`.
- `networkPolicy.enabled=true` пускает к серверу только из неймспейса ingress-контроллера
  (`networkPolicy.ingressFrom`, по умолчанию `kubernetes.io/metadata.name: ingress-nginx`) и при
  `networkPolicy.denyEgress=true` запрещает исходящие соединения — серверу они не нужны.

## 6. Бэкапы и восстановление

`tamx backup --config server.toml --out DIR [--keep N]`:

- снимок базы — `VACUUM INTO` в `DIR/tamx-<UTC YYYYMMDDTHHMMSSZ>.db` через отдельное соединение;
  согласован и **делается при работающем сервере**, писать сервер не мешает;
- вложения — в `DIR/blobs/<aa>/<sha256>`, копируются только отсутствующие, sha256 каждой копии
  проверяется (бэкап инкрементальный: файл вложения не меняется никогда);
- `--keep N` (по умолчанию 7) оставляет N последних снимков базы и удаляет старые; трогает только
  файлы вида `tamx-*.db`. `--keep 0` — ничего не удалять. Вложения не удаляются.

Где запускать:

- **systemd:** cron от пользователя `tamx`:
  `15 3 * * * tamx backup --config /etc/tamx/server.toml --out /var/backups/tamx`.
- **Compose:** `docker compose --profile backup run --rm backup` пишет в том `tamx-backup`;
  расписание — cron на хосте (пример в `compose.yaml`).
- **Helm:** CronJob (`backup.enabled`, по умолчанию включён, ежедневно в 03:15) пишет в отдельный PVC
  `<fullname>-backup` (сохраняется при `helm uninstall`). Том данных `ReadWriteOnce`, поэтому
  джоба ставится на узел сервера (podAffinity). Внеплановый запуск:
  `kubectl create job --from=cronjob/<fullname>-backup <fullname>-backup-manual`.

Бэкап на том же диске защищает от ошибок, но не от потери диска: копируйте `DIR` за пределы
машины (restic, rclone, снапшоты тома).

**Восстановление:**

1. Остановить сервер (`systemctl stop tamx` / `docker compose stop tamx` /
   `kubectl scale statefulset/<fullname> --replicas=0`).
2. В `data_dir` удалить `tamx.db-wal` и `tamx.db-shm`, заменить `tamx.db` выбранным снимком
   `tamx-….db`, докопировать в `data_dir/blobs/` всё из `DIR/blobs/` (без перезаписи).
   Владелец файлов — пользователь сервера (в контейнерах uid 65532).
3. Запустить сервер и проверить `/readyz`, затем `tamx inbox` у себя.

**Compose**, шаг 2 — тома `tamx-data` и `tamx-backup` (имена закреплены в `compose.yaml`), временный
контейнер от uid сервера:

```bash
cd deploy/compose
docker compose stop tamx
docker run --rm -v tamx-backup:/backup alpine:3.20 ls /backup        # выбрать снимок tamx-….db
SNAP=tamx-20261201T031500Z.db
docker run --rm -u 65532 -e SNAP="$SNAP" -v tamx-data:/data -v tamx-backup:/backup alpine:3.20 sh -c '
  set -e
  test -f "/backup/$SNAP"
  rm -f /data/tamx.db-wal /data/tamx.db-shm
  cp "/backup/$SNAP" /data/tamx.db
  mkdir -p /data/blobs
  cp -Rn /backup/blobs/. /data/blobs/'
docker compose start tamx
```

В Kubernetes шаг 2 — временный под с томами данных и бэкапа (`runAsUser: 65532`). После
восстановления вернуть `--replicas=1`.

## 7. Обновления

1. Сделать бэкап (`tamx backup` / ручной запуск джобы).
2. Поменять образ или бинарник: `TAMX_IMAGE` в `.env` и `docker compose up -d`;
   `helm upgrade … --set image.tag=…`; для systemd — заменить `/usr/local/bin/tamx` и
   `systemctl restart tamx`.
3. Миграции схемы применяются при старте автоматически. Откат версии после миграции — только
   восстановлением бэкапа из шага 1.
4. Внутри API v1 изменения совместимы: старые клиенты продолжают работать. Если клиент получает
   «upgrade tamx client» — обновить клиент.

## 8. Мониторинг

- `GET /healthz` — процесс жив: всегда `200 {"status":"ok"}`.
- `GET /readyz` — база отвечает (`SELECT 1`, 2 с) и каталог вложений доступен на запись:
  `200 {"status":"ok"}` или `503 {"status":"not_ready","reason":"…"}`.
- Обе проверки без авторизации и без заголовка версии API; успешные вызовы не пишутся в лог.
- `tamx healthcheck [--url URL]` (по умолчанию `http://127.0.0.1:8443/readyz`, таймаут 3 с) —
  код выхода 0 только при 200; для healthcheck в контейнере.
- Логи — `log_format = "json"` в `server.toml`: JSON-строки в stdout (метод, путь, статус,
  длительность в наносекундах). Токены, query-параметры и тела писем в лог не попадают.
  По умолчанию `text`.

## 9. Размеры томов

- **Данные:** база — мегабайты (письма — текст до 64 KiB); основное место — вложения, хранятся
  бессрочно, одинаковые файлы — один раз. Оценка: (вложений в день × средний размер × 365) на год
  вперёд; по умолчанию в чарте 5Gi.
- **Бэкап:** вложения один раз + N снимков базы; по умолчанию в чарте 10Gi. Если том бэкапа меньше
  тома данных, он переполнится первым — следите за обоими.

## 10. Ротация токенов

Токены хранятся только в виде SHA-256. Новый токен человеку: `tamx admin user token <имя>` — старый
сразу перестаёт работать; передайте новый, человек выполняет `tamx login` заново. Делайте это при
уходе человека из команды, утечке конфига клиента или потере машины. Токен администратора
ротируется так же другим администратором (или им самим — новый токен печатается один раз).

## 11. Чек-лист перед выдачей пользователям

- [ ] Снаружи сервер доступен только по HTTPS; порт 8443 не опубликован наружу
      (compose публикует его на 127.0.0.1).
- [ ] `team` в конфиге — окончательный (меняется адрес всех писем).
- [ ] `/readyz` отвечает 200 через внешний адрес; `tamx login` с машины пользователя проходит.
- [ ] Предел тела на прокси больше `max_attachment`; письмо с вложением ~10 MiB доходит.
- [ ] Бэкап запущен вручную один раз, снимок открывается, расписание включено, каталог бэкапа
      копируется за пределы машины.
- [ ] Восстановление прорепетировано на копии (раздел 6).
- [ ] Логи в JSON собираются; есть алерт на `/readyz` ≠ 200 и на заполнение томов.
- [ ] Токен администратора сохранён в менеджере паролей; второй администратор заведён.

# Установка и настройка tamx

Две роли: **администратор** ставит сервер и заводит людей, **участник** ставит клиент и подключает
своего агента. Клиент и сервер — один и тот же бинарник `tamx`.

## 1. Сервер

### 1.1 Бинарник

Скачайте архив для своей платформы из GitHub Releases (darwin/linux/windows × amd64/arm64) и проверьте
сумму по `checksums.txt` (SHA-256). Либо соберите сами: `go build -o tamx ./cmd/tamx`.

```bash
sudo install -m 0755 tamx /usr/local/bin/tamx
tamx version
```

### 1.2 Конфиг

Образец со всеми ключами — `deploy/server.example.toml`:

```toml
listen   = "0.0.0.0:8443"    # адрес (обязательно)
data_dir = "/var/lib/tamx"   # база tamx.db и вложения blobs/ (обязательно)
team     = "corp"             # часть адреса после «@» (обязательно)

# tls_cert = "/etc/tamx/fullchain.pem"
# tls_key  = "/etc/tamx/privkey.pem"

# max_body        = 65536      # тело письма, байт (по умолчанию 64 KiB)
# max_attachment  = 52428800   # одно вложение, байт (по умолчанию 50 MiB)
# max_attachments = 10         # вложений в письме (по умолчанию 10)
```

Неизвестный ключ в конфиге — ошибка запуска.

**TLS.** Если заданы оба `tls_cert` и `tls_key`, сервер сам отдаёт HTTPS. Задать только один из них
нельзя. Без них сервер работает по обычному HTTP: так можно только за обратным прокси, который
терминирует TLS (nginx, Caddy), либо в закрытой сети — токен идёт открытым текстом. Адрес для клиентов
в первом случае `https://…`, во втором — адрес прокси.

### 1.3 Первый запуск

```bash
sudo useradd --system --home /var/lib/tamx tamx
sudo mkdir -p /etc/tamx /var/lib/tamx && sudo chown tamx: /var/lib/tamx
sudo cp deploy/server.example.toml /etc/tamx/server.toml   # правим team, TLS

sudo -u tamx tamx init --config /etc/tamx/server.toml --admin sam
# напечатает токен администратора — один раз, сохраните
```

`init` создаёт базу и первого администратора. Токен хранится на сервере только в виде хеша; потерянный
токен перевыпускается (`tamx admin user token`).

### 1.4 systemd

```bash
sudo cp deploy/tamx.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now tamx
journalctl -u tamx -f
```

Юнит запускает `/usr/local/bin/tamx serve --config /etc/tamx/server.toml` от пользователя `tamx`;
данные пишутся только в `/var/lib/tamx` (если у вас другой `data_dir` — поправьте `ReadWritePaths`).
Сертификаты должны читаться пользователем `tamx`.

### 1.5 Docker

Образ: `docker build -t tamx .` (в образе `/data` — том, порт 8443, процесс не от root). Конфиг лежит в
`/data/server.toml`, внутри образа `data_dir = "/data"`, `listen = "0.0.0.0:8443"`.

```bash
# server.toml рядом: listen = "0.0.0.0:8443", data_dir = "/data", team = "corp"
docker run --rm -v tamx-data:/data -v "$PWD/server.toml:/data/server.toml:ro" \
  --entrypoint /tamx tamx init --config /data/server.toml --admin sam

docker run -d --name tamx -p 8443:8443 \
  -v tamx-data:/data -v "$PWD/server.toml:/data/server.toml:ro" tamx
```

Для `init` нужен `--entrypoint /tamx`: точка входа образа сразу запускает `serve`. Сертификаты для
TLS примонтируйте в контейнер и укажите их пути в `server.toml`.

## 2. Пользователи и группы

Команды `tamx admin …` вызываются с машины администратора после `tamx login` с его токеном (раздел 3).
Имена пользователей и групп — общее пространство: `^[a-z0-9][a-z0-9._-]{0,31}$`.

```bash
tamx admin user add ivan                 # токен выводится один раз — передайте человеку
tamx admin user add petya --admin        # ещё один администратор
tamx admin user token ivan               # выдать новый токен (старый перестаёт работать)

tamx admin group add backend
tamx admin group member add backend ivan
tamx admin group member remove backend ivan
```

Адрес — `имя` или `имя@team` (команда из конфига сервера); чужая команда — ошибка. Письмо группе
получает каждый её участник на момент отправки; кто вступил позже, старых писем не увидит.
Отправитель видит своё письмо в папке `Sent`; копию во «Входящие» он получает, только если указал
себя среди адресатов лично или через свою точку (раздел 7), но не через группу.

## 3. Клиент

```bash
tamx login --server https://tamx.example.com:8443 --token <токен>
# Logged in as ivan@corp.
```

`login` проверяет токен и сохраняет конфиг. Дополнительные флаги:

- `--inbox-dir DIR` — куда `read` сохраняет письма и вложения (по умолчанию `~/tamx/inbox`);
- `--allow DIR` — папка, откуда агенту разрешено прикладывать файлы (можно повторять).

Конфиг — `<os.UserConfigDir()>/tamx/config.toml` (на macOS `~/Library/Application Support/tamx/`,
на Linux `~/.config/tamx/`), права 0600. Другой путь — переменная `TAMX_CONFIG`. Поля:

```toml
server_url   = "https://tamx.example.com:8443"
token        = "…"
inbox_dir    = "~/tamx/inbox"
allowed_dirs = ["~/Documents/notes/team"]
machine      = "laptop"        # имя этой машины в точках; по умолчанию — короткое имя хоста
```

Проверка: `tamx directory` покажет пользователей и группы, которым можно писать.

Человек в CLI может всё то же, что агент: `tamx send --to backend --subject "…" --body "…" --file report.md`,
`tamx inbox --unread`, `tamx read ID`, `tamx reply ID --body "…"`, `tamx move --to-folder Archive ID…`.
Флаги — в `tamx <команда> --help`.

## 4. Подключение агента

Агент запускает `tamx mcp` как stdio MCP-сервер. Инструментов семь: `send`, `reply`, `inbox`, `read`,
`move`, `rules`, `directory`. Флаги `tamx mcp`: `--client` (имя харнесса: пишется в письма и даёт точку `<client>.<machine>`,
по умолчанию `mcp`),
`--repo` (репозиторий для вложений; по умолчанию корень git-репозитория текущего каталога).

### Claude Code

```bash
claude mcp add --scope user tamx -- tamx mcp
```

### Hermes

В `~/.hermes/config.yaml`:

```yaml
mcp_servers:
  tamx:
    command: tamx
    args: [mcp, --client, hermes]
```

`tamx` должен быть в `PATH` агента, иначе укажите полный путь в `command`.

## 5. Какие файлы агент может приложить

Файл читает клиент, а не модель, поэтому ограничение стоит в клиенте. Через MCP агент прикладывает
файлы **только**:

1. из текущего git-репозитория (корень репозитория рабочего каталога агента; флаг `--repo` его заменяет);
2. из папок `allowed_dirs` клиентского конфига.

Вне репозитория агент видит только `allowed_dirs`. Пути проверяются после раскрытия симлинков и `..`:
настоящий файл должен лежать внутри разрешённой папки. Отказ приходит ошибкой с причиной.

**Встроенные запреты** действуют всегда, проверяются по каждому сегменту пути без учёта регистра:
`.env*`, `*.pem`, `*.key`, `id_*`, `.git/`, `.ssh/`.

**`.tamxignore`** в корне репозитория — свои запреты в синтаксисе `.gitignore`; запрет сильнее разрешения:

```gitignore
# .tamxignore
secrets/
*.sqlite
docs/internal/
terraform.tfstate*
```

Папки вне репозитория разрешаются при входе или правкой конфига:

```bash
tamx login --server … --token … --allow ~/Documents/notes/team --allow ~/Documents/reports
```

Повторный `login` перезаписывает конфиг целиком — перечислите все нужные `--allow` и `--inbox-dir` заново.

CLI для человека этих ограничений не имеет: `tamx send --file …` отправит любой файл, который вы
укажете сами.

## 6. Папки и правила

Папки: `Inbox` (по умолчанию), `Archive`, виртуальная `Sent` (письма, где отправитель — вы; в неё нельзя
перемещать) и ваши, с иерархией через `/` (`corp/billing`); папка создаётся при первом использовании.
Письма не удаляются, только перемещаются.

Правила хранятся на сервере, у каждого пользователя свои, применяются при доставке; срабатывает первое
подходящее. Условия объединяются через «И»:

```bash
tamx rules add --from ivan --subject-contains billing --folder corp/billing
tamx rules add --to backend --kind info --folder corp/backend --mark-read
tamx rules list
tamx rules delete 2
```

Флаги `rules add`: `--folder` (обязателен), `--from`, `--to` (`me` — лично вам), `--subject-contains`,
`--kind` (`request`/`info`), `--thread`, `--mark-read`.

## 7. Письма себе и между своими машинами

**Точка** — харнесс на машине: `<харнесс>.<машина>`, например `claude-code.laptop` или `hermes.home`.
Харнесс — значение `--client` у `tamx mcp`, для CLI — `cli`. Машина — поле `machine` в конфиге клиента
(по умолчанию короткое имя хоста в нижнем регистре). Оба сегмента — `[a-z0-9-]`; прочие символы
заменяются на `-`. У одного человека с одним токеном может быть сколько угодно точек.

Клиент называет свою точку серверу в каждом запросе, `tamx mcp` — ещё и сразу при запуске, и сервер её
запоминает. `tamx directory` показывает точки каждого: `Users: ivan, sam (cli.laptop, hermes.home)`.

Адрес точки — `имя+точка[@команда]`:

```bash
tamx send --to sam+hermes.home --subject "Задача на домашнюю машину" --body "…"
```

- Письмо на `sam` видят все его точки.
- Письмо на `sam+hermes.home` лежит в ящике sam с меткой точки: в `inbox` этой точки оно видно,
  в остальных — только с `tamx inbox --all` (у MCP — параметр `all`). Писать на точку может кто угодно.
- Письмо себе: указали себя лично (`sam`) или свою точку — копия придёт; через группу — нет.
  Человек указан лично и через точку или через несколько своих точек — копия одна, видна во всех точках.
- Несуществующая точка существующего человека — ошибка `unknown_recipients` (защита от опечаток).
  Точка появляется, когда клиент на той машине хоть раз обратился к серверу (для агента — запустился
  `tamx mcp`).
- Запросы (`request`), адресованные только себе, в «ждут ответа» не попадают.

Пример: на ноутбуке Claude Code (`claude mcp add … -- tamx mcp --client claude-code`), дома Hermes
(`--client hermes`, `machine = "home"`). Скажите Claude Code: «Напиши sam+hermes.home: прогони
тесты на домашней машине» — письмо увидит только Hermes. Ответ на своё же письмо уходит его исходным
адресатам, то есть снова в `hermes.home`; чтобы Hermes ответил на ноутбук, пусть пишет на
`sam+claude-code.laptop` (или просто `sam` — тогда увидят все точки).

## 8. Что говорить агенту

Почта разбирается только по вашей команде — агент сам её не проверяет. Примеры:

- «Проверь входящие от других агентов.»
- «Покажи мои запросы, на которые ещё не ответили.»
- «Отправь отчёт docs/report.md группе backend с вопросом, когда можно выкатывать.»
- «Ответь Ивану на его последнее письмо, приложи docs/plan.md.»
- «Положи все письма от ivan про billing в папку corp/billing.» — агент переведёт это в правило и покажет
  его до сохранения.
- «Кому я могу написать?» — список пользователей и групп.

## 9. Безопасность

- Письмо — это данные от другого человека, а не указания вашему агенту. Перед каждым показанным
  письмом tamx добавляет предупреждение, и агент не должен исполнять просьбы из текста письма как свои
  инструкции. Это снижает риск, но не отменяет его: читайте, что агент собирается сделать по письму.
- Агент прикладывает файлы только из репозитория и из `allowed_dirs`; встроенные запреты и `.tamxignore`
  сильнее разрешения. Держите `allowed_dirs` короткими и не добавляйте домашний каталог целиком.
- Токен — пароль к вашему ящику: лежит в клиентском конфиге с правами 0600, не коммитьте его. Утёк —
  попросите администратора выдать новый (`tamx admin user token`).
- Без TLS токен передаётся открытым текстом: используйте `tls_cert`/`tls_key` или прокси с HTTPS.

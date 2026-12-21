# Развёртывание на сервере

Проверено на Ubuntu-сервере, где работает nginx с путём `/mail2one/`.
Сейчас три процесса: `mail2one.service` (core: SQLite, крон, action_queue,
внутренний API на `127.0.0.1:8092`), `mail2one-sync.service` (sync: IMAP,
IDLE, очередь действий; управление на `127.0.0.1:8093`; SQLite не открывает) и
`mail2one-web.service` (web: SQLite read-only, публичный API на
`127.0.0.1:8090` и статика на `127.0.0.1:5174`). Web проксирует мутации,
сессии, темы и SSE в core. Nginx по-прежнему отдаёт `/mail2one/api/` на 8090 и
`/mail2one/` на 5174, его конфиг менять не нужно. События пишутся в SQLite
`events`, web отдаёт SSE из своей read-only базы. Все IMAP/SMTP-операции
выполняет sync: проходы, IDLE, action_queue, отправка, черновики, папки,
проверка ящиков, определение серверов. Core в `mode core` почтовые сокеты не
открывает. Черновики, папки, DeleteLabel и отправка local-first: ответ не ждёт
сеть, ошибки приходят событием/тостом или сверяются синком.

Связку трёх процессов проверяет `./scripts/process-smoke.sh` (job
`process-smoke` в CI): sync без файла SQLite, чтение web при остановленном
core, 502 на запись и восстановление после возврата core. Режим `-mode all`
оставлен только для локальной разработки.

## 1. Сборка

```bash
cd <каталог проекта>
go build -trimpath -o bin/mail2one ./cmd/mail2one
cd web && npm ci && npm run build
```

## 2. Первый запуск: база, пароль, ящик

Ядро работает в режиме `setup`: читает JSON с мастер-паролем и первым ящиком,
создаёт базу и шифрует пароли ящиков.

```bash
cat > /tmp/mail2one-setup.json <<'JSON'
{
  "master_password": "замени-на-свой",
  "account": {
    "email": "user@example.org",
    "name": "example.org",
    "imap":   {"host": "mail.example.org", "port": 993, "security": "ssl", "user": "user@example.org", "secret": "пароль"},
    "smtp":   {"host": "mail.example.org", "port": 465, "security": "ssl", "user": "user@example.org", "secret": "пароль"}
  }
}
JSON
chmod 600 /tmp/mail2one-setup.json

./bin/mail2one -mode setup -data ./data -setup /tmp/mail2one-setup.json
rm -f /tmp/mail2one-setup.json
```

Файл настройки содержит пароли в открытом виде: удалить сразу после запуска,
в git он не попадает.

Повторный `setup` с уже заданным паролем не пройдёт: пароль меняется в
настройках интерфейса.

## 3. systemd

Юниты лежат в `deploy/systemd/`. Пути в них заданы через `%h` (домашний каталог
пользователя) и рассчитаны на проект в `~/mail2one`. Если проект лежит в другом
месте, поправьте `WorkingDirectory` и `ExecStart`.

```bash
cp deploy/systemd/mail2one.service deploy/systemd/mail2one-sync.service deploy/systemd/mail2one-web.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now mail2one.service mail2one-sync.service mail2one-web.service
```

`mail2one.service` слушает внутренний `127.0.0.1:8092`, `mail2one-sync.service`
управляется на `127.0.0.1:8093`, `mail2one-web.service` занимает публичные
`8090` (API) и `5174` (статика). Проверка:
`curl -s http://127.0.0.1:8090/api/v1/health` должен вернуть `mode: web`,
`curl -s http://127.0.0.1:8093/health` - `role: sync`.

Переменные окружения задаются в юните:

- `MAIL2ONE_DATA` — каталог базы и вложений, права 0700;
- `MAIL2ONE_BASE_PATH` — внешний путь, по умолчанию `/mail2one`;
- `MAIL2ONE_SYNC_EVERY` — период фоновой синхронизации;
- `MAIL2ONE_WEB_STATIC_ADDR` — адрес статики web (по умолчанию `127.0.0.1:5174`);
- `MAIL2ONE_CORE_URL` — куда web проксирует команды и SSE (по умолчанию
  `http://127.0.0.1:8092`);
- `MAIL2ONE_WEB_DIST` — каталог собранного фронтенда (`web/dist`);
- `MAIL2ONE_SYNC_ADDR` — адрес управления sync-процессом (по умолчанию
  `127.0.0.1:8093`);
- `MAIL2ONE_SYNC_URL` — куда core шлёт команду «запусти проход» (в unit
  `http://127.0.0.1:8093`).

## 3.1. OAuth для Google и Яндекс

OAuth позволяет подключать ящики без пароля приложения. В интерфейсе кнопки
появляются только для настроенных провайдеров. Встроены пресеты Google и
Яндекс; другие провайдеры можно добавить в `data/oauth.json`.

1. Зарегистрируйте OAuth-приложение у провайдера. Redirect URI:
   `https://<ваш-домен>/mail2one/api/v1/oauth/callback`.
   Для Google включите scope `https://mail.google.com/`, `openid`, `email`
   (в тестовом режиме добавьте свой адрес в тестовых пользователей).
   Для Яндекс ID включите права `mail:imap_full`, `mail:smtp`,
   `login:email`, `login:info`.
2. Скопируйте `deploy/oauth.example.json` в `data/oauth.json`, впишите
   `client_id` и `client_secret`, выставьте права:
   `chmod 600 data/oauth.json`. Файл в git не попадает.
   Вместо файла можно задать окружение core:
   `MAIL2ONE_OAUTH_GOOGLE_CLIENT_ID`, `MAIL2ONE_OAUTH_GOOGLE_CLIENT_SECRET`,
   `MAIL2ONE_OAUTH_YANDEX_CLIENT_ID`, `MAIL2ONE_OAUTH_YANDEX_CLIENT_SECRET`.
3. Если внешний адрес приложения отличается от хоста из nginx, задайте
   `MAIL2ONE_PUBLIC_URL=https://<ваш-домен>/mail2one`. По умолчанию core
   собирает адрес из `Host` и `X-Forwarded-Proto`, которые передаёт nginx.
4. Откройте «Настройки → Ящики» и нажмите «Подключить ящик OAuth», выберите
   провайдера. После согласия провайдер вернёт в настройки; ящик появится в
   списке. Для уже подключённого ящика нажмите кнопку `OAuth` в строке ящика
   или «Переподключить OAuth» в форме, чтобы обновить доступ.

Токены хранятся в SQLite зашифрованными мастер-паролем. Core сам обновляет
access token по refresh token; sync получает только свежий токен и
использует XOAUTH2 для IMAP/SMTP. Пароль ящика для OAuth не нужен. Ошибка
обновления токена видна в диагностике ящика; переподключите OAuth.

## 3.2. Плагин «Облако» (файловый сервер)

Плагин встроен, по умолчанию выключен. Включите его в «Настройки → Плагины»;
после этого в левом меню появится «Облако». Файлы лежат в
`data/files/blobs`, метаданные - в SQLite. При выключении плагина данные
сохраняются, доступ к `/api/v1/files` закрывается.

Лимиты по умолчанию: квота 5 ГиБ, максимум одного файла 32 МиБ (влезает в
`client_max_body_size 40m`). Переопределяются переменными core:
`MAIL2ONE_FILES_QUOTA` и `MAIL2ONE_FILES_MAX_FILE` (в байтах). Если
поднимаете лимит файла, поднимите и `client_max_body_size` в nginx, а также
проверьте место на диске. Резервное копирование должно включать `data/files`
вместе с `data/mail2one.db`.

## 4. nginx

```nginx
location /mail2one/api/ {
    proxy_pass http://127.0.0.1:8090/api/;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_buffering off;
    client_max_body_size 40m;
}

location /mail2one/ {
    proxy_pass http://127.0.0.1:5174;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    client_max_body_size 40m;
}
```

TLS завершается на nginx. Cookie сессии ставится с `Secure`, поэтому по http
вход работать не будет.

## 5. Проверка

```bash
curl -s http://127.0.0.1:8090/api/v1/health
curl -s http://127.0.0.1:8093/health
systemctl --user status mail2one.service mail2one-sync.service mail2one-web.service
```

В браузере открыть `https://<host>/mail2one/`, войти мастер-паролем, проверить
список, чтение и отправку письма себе.

## 6. Обновление

```bash
cd <каталог проекта>
go build -trimpath -o bin/mail2one ./cmd/mail2one
cd web && npm run build
systemctl --user restart mail2one.service mail2one-sync.service mail2one-web.service
```

Перезапускать нужно все три юнита: web и sync — отдельные процессы со своей
копией кода, поэтому после изменения backend без рестарта web продолжит
отдавать GET-API по старой логике. Сессии после рестарта core сбрасываются,
нужно войти заново.

Отдельно: при смене пароля в настройках все пароли ящиков перешифровываются
новым ключом, сессии сбрасываются.

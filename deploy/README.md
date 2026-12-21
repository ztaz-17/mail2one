# Развёртывание на сервере

Проверено на Ubuntu-сервере, где работает nginx с путём `/mail2one/`.
Канонический домен может быть и корнем (`https://mail.unr.ru/`): для этого
поднимается второй web-процесс на `/` из сборки `web/dist-root`, а nginx
проксирует корень на его порты. Пока backend остаётся на work, домен
проксирует через скрытый обратный туннель, см. раздел 3.3.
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
# для корневого домена (https://mail.unr.ru/) - отдельная сборка:
cd web && npm run build:root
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

OAuth позволяет подключать ящики без пароля приложения. Встроены пресеты
Google, Яндекс, Mail.ru и Outlook / Microsoft 365; у каждого пресета уже
заполнены имя, OAuth-адреса, scopes, поля email и серверы IMAP/SMTP. В форме
«Добавить поставщика» можно выбрать пресет и поправить любое поле, а для
нового сервиса выбрать «Свой провайдер» и заполнить все поля вручную.

1. Зарегистрируйте OAuth-приложение у провайдера. Redirect URI должен точно
   совпадать с внешним адресом инсталляции: для корня
   `https://<ваш-домен>/api/v1/oauth/callback`, для пути -
   `https://<ваш-домен>/mail2one/api/v1/oauth/callback`. Канонический адрес
   этого сервера: `https://mail.unr.ru/api/v1/oauth/callback`. Точный
   redirect_uri для своей инсталляции показывает форма добавления
   поставщика в интерфейсе.
   Для Google включите scope `https://mail.google.com/`, `openid`, `email`
   (в тестовом режиме добавьте свой адрес в тестовых пользователей).
   Для Яндекс ID включите права `mail:imap_full`, `mail:smtp`,
   `login:email`, `login:info`.
2. Ключи можно сохранить прямо в интерфейсе: «Настройки → Ящики» →
   «Подключить ящик OAuth» → «Добавить поставщика», выбрать пресет (Google,
   Яндекс, Mail.ru, Outlook или «Свой провайдер»), проверить поля, вставить
   Client ID и Client secret и нажать «Сохранить». Форма пишет
   `data/oauth.json` атомарно с правами 0600; файл в git не попадает.
   Альтернатива: скопировать `deploy/oauth.example.json` в `data/oauth.json`
   вручную или задать окружение core:
   `MAIL2ONE_OAUTH_GOOGLE_CLIENT_ID`, `MAIL2ONE_OAUTH_GOOGLE_CLIENT_SECRET`,
   `MAIL2ONE_OAUTH_YANDEX_CLIENT_ID`, `MAIL2ONE_OAUTH_YANDEX_CLIENT_SECRET`.
3. Задайте `MAIL2ONE_PUBLIC_URL` на **core** (OAuth-обработчики живут там) и,
   если корневой web работает отдельно, на нём тоже:
   `MAIL2ONE_PUBLIC_URL=https://<ваш-домен>` для корня или
   `https://<ваш-домен>/mail2one` для пути. Если переменная не задана,
   адрес собирается из `Host` и `X-Forwarded-Proto`, но в разделённой схеме
   core видит свой `/mail2one`, поэтому для корня `MAIL2ONE_PUBLIC_URL`
   обязателен.
4. Откройте «Настройки → Ящики», нажмите «Подключить ящик OAuth» и в
   открывшейся форме выберите провайдера. После согласия провайдер вернёт в
   настройки; ящик появится в списке. Для уже подключённого ящика нажмите
   кнопку `OAuth` в строке ящика или «Переподключить OAuth» в форме, чтобы
   обновить доступ. Кнопки «Подключить ящик» и «Подключить ящик OAuth» стоят
   рядом.

Токены хранятся в SQLite зашифрованными мастер-паролем. Core сам обновляет
access token по refresh token; sync получает только свежий токен и
использует XOAUTH2 для IMAP/SMTP. Пароль ящика для OAuth не нужен. Ошибка
обновления токена видна в диагностике ящика; переподключите OAuth.

Если после подключения Яндекс-ящика XOAUTH2 отвечает
`invalid credentials or IMAP is disabled`, проверьте в Яндекс Почте
«Настройки → Почтовые программы» (https://mail.yandex.ru/?dpda=yes#setup/client):
включены ли «С сервера imap.yandex.ru по протоколу IMAP» и «Пароли приложений
и OAuth-токены», и что в приложении Яндекс ID выбраны права `mail:imap_full` и
`mail:smtp`. После изменения прав переподключите OAuth кнопкой `OAuth` в
строке ящика. Для Яндекс 360 доступ почтовых клиентов может дополнительно
ограничивать администратор организации.

Почему не как в The Bat!: The Bat! - нативный клиент, и OAuth-приложение для
него зарегистрировал вендор, поэтому пользователь просто входит. В открытом
веб-приложении на каждый домен нужен свой redirect_uri, а общий секрет в
репозитории хранить нельзя; поэтому приложение у провайдера регистрирует
владелец инсталляции один раз. После этого все ящики этого провайдера на
инсталляции подключаются кнопкой без пароля.

Поля формы: ID и имя провайдера, Client ID/secret, Auth URL, Token URL,
Userinfo URL, scopes, поля email, способ авторизации token endpoint
(`form` или `basic`), метод userinfo (`GET` или `POST`), дополнительные
параметры авторизации, IMAP/SMTP host, port и security. Для Mail.ru пресет
использует Basic-авторизацию token endpoint, POST userinfo и scopes
`openid email profile mail.imap offline_access` с `prompt=consent`; для
Outlook - `login.microsoftonline.com` и scopes IMAP/SMTP для
`outlook.office.com`. Живой вход Mail.ru и Outlook в этом проекте пока не
проверялся: Mail.ru с 2026 года ограничивает сторонний доступ к почте
подпиской Mail Space и новыми правилами VK ID, а Outlook требует
регистрации приложения в Entra ID. Пресеты можно править под свой случай.

## 3.2. Плагин «Облако» (файловый сервер)

Плагин встроен, по умолчанию выключен. Включите его в «Настройки → Плагины»;
после этого в левом меню появится «Облако». Файлы лежат в
`data/files/blobs`, метаданные - в SQLite. При выключении плагина данные
сохраняются, доступ к `/api/v1/files` закрывается.

Лимиты по умолчанию в коде: квота 5 ГиБ, максимум одного файла 32 МиБ.
Переопределяются `MAIL2ONE_FILES_QUOTA` и `MAIL2ONE_FILES_MAX_FILE` (в байтах)
в core и в обоих web-процессах (web отдаёт `usage` в интерфейс). На рабочем
инстансе стоят 20 ГиБ и 1 ГиБ (`21474836480` и `1073741824`).

Если поднимаете лимит файла, синхронно поднимите в nginx
`client_max_body_size` (для 1 ГиБ - `1100m`), `client_body_timeout` и
`proxy_read_timeout`/`proxy_send_timeout` (например, `2h`), а в API-локациях
включите `proxy_request_buffering off`, чтобы гигабайты не оседали во
временном каталоге nginx. В коде `ReadTimeout`/`WriteTimeout` API уже с
запасом (2 часа): `WriteTimeout` в Go покрывает и чтение тела запроса. Для
multipart-временных файлов core задайте `TMPDIR` на тот же диск, где лежит
`data`; обработчик загрузки сам удаляет временный файл после запроса.

Содержимое облака: `data/files/blobs`, временные файлы: `data/files/tmp`.
Загрузка потоковая: Go не пишет второй multipart-файл, а сервис пишет один
`upload-*.tmp` и убирает его при обрыве. Брошенные `upload-*`/`multipart-*`
чистятся при старте core и раз в 30 минут (старше 2 часов). Страница облака
остаётся смонтированной при переходе в другие разделы приложения, поэтому
загрузка и прогресс не теряются; перед перезагрузкой вкладки браузер
предупреждает, а после неё облако покажет, что загрузка прервалась.
Вся `data` может лежать на отдельном диске: остановите сервисы, перенесите
`data` и сделайте симлинк, например
`/home/ztaz/mail2one/data -> /mnt/backup/cloud/data`. Внутри `data/files`
тогда будут `blobs` и `tmp`; отдельный симлинк на `files` не нужен.
Резервное копирование должно включать `data` целиком (`mail2one.db`,
`oauth.json`, `themes`, `files`).

В интерфейсе облака есть загрузка нескольких файлов, прогрессбар с отменой
и drag-and-drop файлов в окно. Прогресс идёт через XHR (`upload.onprogress`),
поэтому для больших файлов важны согласованные таймауты nginx/API.

Большие вложения писем: если сумма вложений больше 25 МиБ (как у Gmail и
Mail.ru), композер загружает все локальные вложения в облако, в папку
«Вложения» (для английского интерфейса «Attachments»), а в письмо добавляет
отдельный блок со ссылками. Ссылки публичные:
`<MAIL2ONE_PUBLIC_URL>/api/v1/public/files/<token>`; без входа, скачивание
вложением. Общая настройка «Автоматически удалять новые файлы из облака
через» задаёт срок по умолчанию для **новых** загрузок: 30/90/180/360 дней
или «не удалять» (по умолчанию 30). При загрузке срок фиксируется у файла и
при изменении настройки не меняется; в редактировании конкретного файла
можно задать свой срок (30/90/180/360, «Не удалять»), «Как в облаке» у файла
нет. Старые записи с унаследованным сроком при старте core один раз получают
текущее значение общей настройки. В таблице есть колонка «Удаление» с датой.
По сроку файл переносится в корзину облака, публичные ссылки перестают
работать; в корзине файл лежит 30 дней, потом удаляется навсегда (кнопка
«Корзина» в облаке, там же «Восстановить» и «Удалить навсегда»). Ручное
удаление активного файла тоже переносит в корзину.
Восстановление возвращает файл в исходную папку (или в корень), срок
хранения начинается заново, старые ссылки не восстанавливаются. Для ссылок
важен `MAIL2ONE_PUBLIC_URL` на core и обоих web-процессах; nginx уже
пропускает `/api/` и `/mail2one/api/` без изменений. Файлы из неотправленных
черновиков остаются в облаке и живут по тому же сроку.

## 3.3. Канонический домен и скрытый прокси на время разработки

Целевой адрес - корень `https://mail.unr.ru/`, старый Cypht на этом домене
удалён. Пока backend и `web/dist` разрабатываются на `work.unr.ru`, схема
такая:

- на work работают обычные core/sync и `web` для `/mail2one/`, плюс второй
  `web` для корня: `mail2one-web-root.service` (`MAIL2ONE_BASE_PATH=/`,
  `MAIL2ONE_WEB_DIST=web/dist-root`, API 8095, статика 5180, общая база и
  core). Он читает SQLite read-only, как и основной web;
- work держит обратный SSH-туннель до почтового сервера: loopback-порты
  15180 (статика) и 18095 (API) на `unr.ru` ведут на 5180/8095 work
  (`mail2one-mail-tunnel.service`, пример в
  `deploy/systemd/mail2one-mail-tunnel.service.example`);
- nginx на `mail.unr.ru` проксирует `/` на 15180 и `/api/` на 18095.
  Порты туннеля слушают только `127.0.0.1`, наружу не публикуются;
- `MAIL2ONE_PUBLIC_URL=https://mail.unr.ru` задан на core и корневом web,
  поэтому OAuth redirect_uri и возврат после callback сразу канонические:
  `https://mail.unr.ru/api/v1/oauth/callback` → `https://mail.unr.ru/?settings=accounts`;
- core остаётся с `MAIL2ONE_BASE_PATH=/mail2one`, поэтому ставит cookie с
  `Path=/mail2one`; nginx на `mail.unr.ru` переписывает её на `/`
  (`proxy_cookie_path /mail2one /;`), а ссылки вида `/mail2one/api/...`
  (вложения черновиков и т.п.) тоже проксирует в API туннеля;
- старые адреса `/mail/`, `/mail2one/` на `mail.unr.ru` редиректят в `/`.

Когда backend переедет на почтовый сервер, nginx `mail.unr.ru` переключается
с туннеля на локальные 5180/8095, а процессы запускаются с
`MAIL2ONE_BASE_PATH=/` и тем же `data/`. Домен, путь, OAuth redirect_uri и
cookie не меняются; туннель и второй web на work можно убрать.

## 4. nginx

Для корневого домена (`https://<host>/`) nginx отдаёт статику корневого web
и API:

```nginx
location /api/ {
    proxy_pass http://127.0.0.1:8095/api/;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_buffering off;
    proxy_request_buffering off;
    proxy_read_timeout 2h;
    proxy_send_timeout 2h;
    client_body_timeout 2h;
    client_max_body_size 1100m;
}

location / {
    proxy_pass http://127.0.0.1:5180/;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 1h;
    client_max_body_size 40m;
}
```

Для варианта с путём `/mail2one/` используются 8090/5174:

```nginx
location /mail2one/api/ {
    proxy_pass http://127.0.0.1:8090/api/;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_buffering off;
    proxy_request_buffering off;
    proxy_read_timeout 2h;
    proxy_send_timeout 2h;
    client_body_timeout 2h;
    client_max_body_size 1100m;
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

В браузере открыть `https://<host>/` (или `https://<host>/mail2one/` для
пути), войти мастер-паролем, проверить список, чтение и отправку письма себе.

## 6. Обновление

```bash
cd <каталог проекта>
go build -trimpath -o bin/mail2one ./cmd/mail2one
cd web && npm run build
cd web && npm run build:root
systemctl --user restart mail2one.service mail2one-sync.service mail2one-web.service
# если включён корневой домен и скрытый прокси:
systemctl --user restart mail2one-web-root.service mail2one-mail-tunnel.service
```

Перезапускать нужно все три юнита (а при корневом домене ещё
`mail2one-web-root` и туннель): web и sync — отдельные процессы со своей
копией кода, поэтому после изменения backend без рестарта web продолжит
отдавать GET-API по старой логике. Сессии после рестарта core сбрасываются,
нужно войти заново.

Отдельно: при смене пароля в настройках все пароли ящиков перешифровываются
новым ключом, сессии сбрасываются.

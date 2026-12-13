# Развёртывание на сервере

Проверено на Ubuntu-сервере, где работает nginx с путём `/mail2one/`.
Процесс ядра слушает `127.0.0.1:8090`, статика фронтенда — `127.0.0.1:5174`.
Наружу всё отдаёт nginx.

## 1. Сборка

```bash
cd /home/user/mail2one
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
в git и бэкапы он не попадает.

Повторный `setup` с уже заданным паролем не пройдёт: пароль меняется в
настройках интерфейса.

## 3. systemd

Юниты лежат в `deploy/systemd/`. Имена и пути рассчитаны на `/home/user/mail2one`,
для другой машины поправить `WorkingDirectory` и `ExecStart`.

```bash
cp deploy/systemd/mail2one.service deploy/systemd/mail2one-web.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now mail2one.service mail2one-web.service
```

Переменные окружения задаются в юните:

- `MAIL2ONE_DATA` — каталог базы и вложений, права 0700;
- `MAIL2ONE_BASE_PATH` — внешний путь, по умолчанию `/mail2one`;
- `MAIL2ONE_BACKUP_DIR` — каталог бэкапов вне каталога данных;
- `MAIL2ONE_BACKUP_KEEP` — сколько копий хранить;
- `MAIL2ONE_SYNC_EVERY` — период фоновой синхронизации.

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
systemctl --user status mail2one.service mail2one-web.service
```

В браузере открыть `https://<host>/mail2one/`, войти мастер-паролем, проверить
список, чтение и отправку письма себе.

## 6. Обновление

```bash
cd /home/user/mail2one
go build -trimpath -o bin/mail2one ./cmd/mail2one
cd web && npm run build
systemctl --user restart mail2one.service mail2one-web.service
```

Отдельно: при смене пароля в настройках все пароли ящиков перешифровываются
новым ключом, сессии сбрасываются.

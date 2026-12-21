#!/usr/bin/env bash
# Проверка трёх процессов mail2one: core, sync и web.
# Поднимает отдельные процессы на временной базе и проверяет:
# - sync не держит SQLite;
# - web читает базу без core;
# - запись через web без core получает 502;
# - после возврата core сессия и запись снова работают.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="${MAIL2ONE_BIN:-}"
CORE_PORT="${SMOKE_CORE_PORT:-18092}"
WEB_PORT="${SMOKE_WEB_PORT:-18090}"
SYNC_PORT="${SMOKE_SYNC_PORT:-18093}"
STATIC_PORT="${SMOKE_STATIC_PORT:-15174}"
OAUTH_PORT="${SMOKE_OAUTH_PORT:-18094}"

TMP="$(mktemp -d)"
PIDS=()
cleanup() {
  local code=$?
  for pid in "${PIDS[@]:-}"; do
    kill "$pid" 2>/dev/null || true
  done
  for pid in "${PIDS[@]:-}"; do
    wait "$pid" 2>/dev/null || true
  done
  if [ "$code" -ne 0 ]; then
    echo "--- логи ---" >&2
    for f in "$TMP"/*.log; do
      [ -f "$f" ] || continue
      echo "### $f" >&2
      tail -n 40 "$f" >&2 || true
    done
  fi
  rm -rf "$TMP"
  exit "$code"
}
trap cleanup EXIT

if [ -z "$BIN" ]; then
  BIN="$TMP/mail2one"
  (cd "$ROOT" && go build -o "$BIN" ./cmd/mail2one)
fi
mkdir -p "$TMP/data" "$TMP/dist"
echo '<!doctype html><title>smoke</title>' > "$TMP/dist/index.html"

# Мини-провайдер OAuth для проверки всего пути: web -> core -> token -> userinfo.
cat > "$TMP/oauth_mock.py" <<'PY'
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import parse_qs

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send_json(self, data, status=200):
        body = json.dumps(data).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        form = parse_qs(self.rfile.read(length).decode())
        if self.path != "/token" or form.get("client_id") != ["smoke-cid"] or form.get("client_secret") != ["smoke-secret"]:
            self.send_json({"error": "invalid_client"}, 401)
            return
        self.send_json({"access_token": "smoke-access", "refresh_token": "smoke-refresh", "expires_in": 3600})

    def do_GET(self):
        if self.path.startswith("/userinfo") and self.headers.get("Authorization") == "Bearer smoke-access":
            self.send_json({"email": "oauth-smoke@example.org"})
            return
        self.send_json({"error": "unauthorized"}, 401)

HTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
PY
python3 "$TMP/oauth_mock.py" "$OAUTH_PORT" >"$TMP/oauth_mock.log" 2>&1 &
PIDS+=("$!")
for _ in $(seq 1 50); do
  if curl -sS --max-time 1 -o /dev/null "http://127.0.0.1:$OAUTH_PORT/userinfo" 2>/dev/null; then break; fi
  sleep 0.1
done
cat > "$TMP/data/oauth.json" <<JSON
{"providers":{"mock":{"name":"Mock","client_id":"smoke-cid","client_secret":"smoke-secret","auth_url":"http://127.0.0.1:$OAUTH_PORT/authorize","token_url":"http://127.0.0.1:$OAUTH_PORT/token","userinfo_url":"http://127.0.0.1:$OAUTH_PORT/userinfo","scopes":["mail"],"email_fields":["email"],"imap_host":"127.0.0.1","imap_port":1,"imap_security":"ssl","smtp_host":"127.0.0.1","smtp_port":1,"smtp_security":"ssl"}}}
JSON
chmod 600 "$TMP/data/oauth.json"

cat > "$TMP/setup.json" <<JSON
{
  "master_password": "smoke-password",
  "account": {
    "email": "smoke@example.org",
    "name": "Smoke",
    "imap": {"host": "127.0.0.1", "port": 1, "security": "starttls", "user": "smoke@example.org", "secret": "x"},
    "smtp": {"host": "127.0.0.1", "port": 1, "security": "starttls", "user": "smoke@example.org", "secret": "x"}
  }
}
JSON
"$BIN" -mode setup -setup "$TMP/setup.json" -data "$TMP/data" >"$TMP/setup.log" 2>&1

wait_http() {
  local name="$1" url="$2" pid="$3"
  for _ in $(seq 1 100); do
    if curl -fsS --max-time 1 "$url" >/dev/null 2>&1; then
      return 0
    fi
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "$name завершился до готовности" >&2
      return 1
    fi
    sleep 0.1
  done
  echo "$name не ответил: $url" >&2
  return 1
}

# Сначала sync: он не должен зависеть от файла базы.
MAIL2ONE_MODE=sync MAIL2ONE_CORE_URL="http://127.0.0.1:$CORE_PORT" \
  MAIL2ONE_SYNC_ADDR="127.0.0.1:$SYNC_PORT" MAIL2ONE_DATA="$TMP/data" \
  "$BIN" -mode sync -data "$TMP/data" >"$TMP/sync.log" 2>&1 &
SYNC_PID=$!
PIDS+=("$SYNC_PID")
wait_http "sync" "http://127.0.0.1:$SYNC_PORT/health" "$SYNC_PID"

if [ -d "/proc/$SYNC_PID/fd" ]; then
  if ls -l "/proc/$SYNC_PID/fd" 2>/dev/null | grep -q 'mail2one\.db'; then
    echo "sync держит файл SQLite" >&2
    exit 1
  fi
fi
echo "ok: sync работает без SQLite"

MAIL2ONE_MODE=core MAIL2ONE_BASE_PATH=/mail2one MAIL2ONE_SYNC_URL="http://127.0.0.1:$SYNC_PORT" \
  MAIL2ONE_DATA="$TMP/data" MAIL2ONE_SYNC_EVERY=1h \
  "$BIN" -mode core -addr "127.0.0.1:$CORE_PORT" -data "$TMP/data" >"$TMP/core.log" 2>&1 &
CORE_PID=$!
PIDS+=("$CORE_PID")
wait_http "core" "http://127.0.0.1:$CORE_PORT/api/v1/health" "$CORE_PID"

MAIL2ONE_MODE=web MAIL2ONE_BASE_PATH=/mail2one MAIL2ONE_CORE_URL="http://127.0.0.1:$CORE_PORT" \
  MAIL2ONE_WEB_STATIC_ADDR="127.0.0.1:$STATIC_PORT" MAIL2ONE_WEB_DIST="$TMP/dist" \
  MAIL2ONE_DATA="$TMP/data" \
  "$BIN" -mode web -addr "127.0.0.1:$WEB_PORT" -data "$TMP/data" >"$TMP/web.log" 2>&1 &
WEB_PID=$!
PIDS+=("$WEB_PID")
wait_http "web" "http://127.0.0.1:$WEB_PORT/api/v1/health" "$WEB_PID"
echo "ok: core, sync и web подняты"

AUTH=()
login() {
  curl -fsS --max-time 5 -D "$TMP/login.headers" -H 'Content-Type: application/json' \
    -d '{"login":"admin","password":"smoke-password"}' \
    "http://127.0.0.1:$WEB_PORT/api/v1/login" > "$TMP/login.json"
  CSRF="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["csrf"])' "$TMP/login.json")"
  TOKEN="$(grep -i '^set-cookie:' "$TMP/login.headers" | sed -E 's/^[Ss]et-[Cc]ookie: mail2one_session=([^;]+).*/\1/' | tr -d '\r')"
  if [ -z "$CSRF" ] || [ -z "$TOKEN" ]; then echo "не получены сессия/CSRF" >&2; exit 1; fi
  AUTH=(-H "Cookie: mail2one_session=$TOKEN")
}
login
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/folders" >/dev/null

# OAuth end-to-end: старт через web, mock-провайдер, callback через web.
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/oauth/providers" > "$TMP/oauth_providers.json"
grep -q '"mock"' "$TMP/oauth_providers.json"
curl -fsS --max-time 5 "${AUTH[@]}" -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -X POST -d '{"provider":"mock"}' "http://127.0.0.1:$WEB_PORT/api/v1/oauth/start" > "$TMP/oauth_start.json"
AUTH_URL="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["url"])' "$TMP/oauth_start.json")"
STATE="$(python3 -c 'import sys,urllib.parse as u; print(u.parse_qs(u.urlparse(sys.argv[1]).query)["state"][0])' "$AUTH_URL")"
curl -sS --max-time 5 -D "$TMP/oauth_cb.headers" -o /dev/null "${AUTH[@]}" \
  "http://127.0.0.1:$WEB_PORT/api/v1/oauth/callback?code=smoke-code&state=$STATE"
grep -qi '^location:.*oauth=ok' "$TMP/oauth_cb.headers"
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/accounts" > "$TMP/accounts.json"
python3 - "$TMP/accounts.json" <<'PYACC'
import json, sys
accounts = json.load(open(sys.argv[1]))["accounts"]
found = [a for a in accounts if a.get("email") == "oauth-smoke@example.org"]
if not found:
    raise SystemExit("OAuth-ящик не появился")
if found[0].get("auth_type") != "oauth2" or found[0].get("oauth_provider") != "mock":
    raise SystemExit(f"неверные поля OAuth-ящика: {found[0]}")
print("ok: OAuth-ящик подключён через web/core и mock-провайдера")
PYACC

# Плагин «Облако»: включение через web, загрузка, список и скачивание.
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/plugins" > "$TMP/plugins.json"
grep -q '"id":"files"' "$TMP/plugins.json"
curl -fsS --max-time 5 "${AUTH[@]}" -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -X PUT -d '{"enabled":true}' "http://127.0.0.1:$WEB_PORT/api/v1/plugins/files" >/dev/null
curl -fsS --max-time 5 "${AUTH[@]}" -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -X POST -d '{"name":"Документы","parent_id":0}' "http://127.0.0.1:$WEB_PORT/api/v1/files/folders" > "$TMP/cloud_folder.json"
CLOUD_FOLDER="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["id"])' "$TMP/cloud_folder.json")"
printf 'cloud-smoke-content' > "$TMP/cloud.txt"
curl -fsS --max-time 15 "${AUTH[@]}" -H "X-CSRF-Token: $CSRF" \
  -F "folder_id=$CLOUD_FOLDER" -F "file=@$TMP/cloud.txt;type=text/plain" \
  "http://127.0.0.1:$WEB_PORT/api/v1/files/upload" > "$TMP/cloud_upload.json"
CLOUD_FILE="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d["name"]=="cloud.txt", d; print(d["id"])' "$TMP/cloud_upload.json")"
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/files?folder_id=$CLOUD_FOLDER" > "$TMP/cloud_list.json"
python3 - "$TMP/cloud_list.json" <<'PYCLOUD'
import json, sys
data = json.load(open(sys.argv[1]))
names = [f["name"] for f in data.get("files", [])]
if "cloud.txt" not in names:
    raise SystemExit(f"файл не в списке: {names}")
print("ok: плагин «Облако» включён, файл загружен и виден в списке")
PYCLOUD
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/files/$CLOUD_FILE/download" > "$TMP/cloud_download.txt"
grep -q 'cloud-smoke-content' "$TMP/cloud_download.txt"

# Останавливаем core: web должен читать базу сам, запись - получать 502.
kill "$CORE_PID" 2>/dev/null || true
wait "$CORE_PID" 2>/dev/null || true
for _ in $(seq 1 50); do
  if ! kill -0 "$CORE_PID" 2>/dev/null; then break; fi
  sleep 0.1
done
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/folders" >/dev/null
echo "ok: web читает список без core"
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/files?folder_id=$CLOUD_FOLDER" >/dev/null
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/files/$CLOUD_FILE/download" > "$TMP/cloud_download_offline.txt"
grep -q 'cloud-smoke-content' "$TMP/cloud_download_offline.txt"
echo "ok: web читает облако и скачивает файл без core"
CODE="$(curl -sS --max-time 5 -o /dev/null -w '%{http_code}' "${AUTH[@]}" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -X PUT -d '{}' "http://127.0.0.1:$WEB_PORT/api/v1/preferences")"
if [ "$CODE" != "502" ]; then
  echo "запись без core вернула $CODE, ожидался 502" >&2
  exit 1
fi
echo "ok: запись без core вернула 502"

# Возвращаем core: сессия и запись снова работают.
MAIL2ONE_MODE=core MAIL2ONE_BASE_PATH=/mail2one MAIL2ONE_SYNC_URL="http://127.0.0.1:$SYNC_PORT" \
  MAIL2ONE_DATA="$TMP/data" MAIL2ONE_SYNC_EVERY=1h \
  "$BIN" -mode core -addr "127.0.0.1:$CORE_PORT" -data "$TMP/data" >>"$TMP/core.log" 2>&1 &
CORE_PID=$!
PIDS+=("$CORE_PID")
wait_http "core после рестарта" "http://127.0.0.1:$CORE_PORT/api/v1/health" "$CORE_PID"
login
curl -fsS --max-time 5 "${AUTH[@]}" -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -X PUT -d '{}' "http://127.0.0.1:$WEB_PORT/api/v1/preferences" >/dev/null
wait_http "sync после рестарта core" "http://127.0.0.1:$SYNC_PORT/health" "$SYNC_PID"
echo "ok: после возврата core сессия и запись работают"
# Выключение плагина закрывает доступ к облаку.
curl -fsS --max-time 5 "${AUTH[@]}" -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -X PUT -d '{"enabled":false}' "http://127.0.0.1:$WEB_PORT/api/v1/plugins/files" >/dev/null
PLUGIN_CODE="$(curl -sS --max-time 5 -o /dev/null -w '%{http_code}' "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/files")"
if [ "$PLUGIN_CODE" != "403" ]; then
  echo "выключенный плагин вернул $PLUGIN_CODE, ожидался 403" >&2
  exit 1
fi
echo "ok: выключенный плагин «Облако» закрывает файлы"
echo "process-smoke: успешно"

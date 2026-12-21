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

# Останавливаем core: web должен читать базу сам, запись - получать 502.
kill "$CORE_PID" 2>/dev/null || true
wait "$CORE_PID" 2>/dev/null || true
for _ in $(seq 1 50); do
  if ! kill -0 "$CORE_PID" 2>/dev/null; then break; fi
  sleep 0.1
done
curl -fsS --max-time 5 "${AUTH[@]}" "http://127.0.0.1:$WEB_PORT/api/v1/folders" >/dev/null
echo "ok: web читает список без core"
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
echo "process-smoke: успешно"

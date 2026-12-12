#!/usr/bin/env bash
# Сборка и запуск на Ubuntu с локальным data/.
# Локально на Windows скрипт не нужен: там только go build и go vet.
set -euo pipefail
cd "$(dirname "$0")/.."

GO="${GO:-go}"
BIN="bin/mail2one"

mkdir -p data
"$GO" build -trimpath -o "$BIN" ./cmd/mail2one

exec "$BIN" \
  -mode "${MAIL2ONE_MODE:-all}" \
  -addr "${MAIL2ONE_ADDR:-127.0.0.1:8090}" \
  -data "${MAIL2ONE_DATA:-./data}"

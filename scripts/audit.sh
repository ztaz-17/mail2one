#!/usr/bin/env bash
# Повторяемая проверка mail2one перед разбором изменений.
# Запуск: scripts/audit.sh [--live] [путь к mail2one.db]
# Без --live проверяет только код, тесты и шаблоны.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
export PATH="$HOME/.local/go/bin:$HOME/.local/node/bin:$PATH"
export GOPATH=${GOPATH:-/tmp/mail2one-gopath}
export GOCACHE=${GOCACHE:-/tmp/mail2one-gocache}

echo "== go vet"
go vet ./...
echo "== go test"
go test -count=1 ./...
echo "== web typecheck + locales"
(cd web && npm run typecheck && npm run check:locales)
echo "== composer templates"
python3 - <<'PY'
import hashlib
from pathlib import Path
files = [
    'data/themes/variant-a/templates/composer.html',
    'data/themes/standard/templates/composer.html',
    'data/themes/default/templates/composer.html',
    'data/themes/variant-b/templates/composer.html',
    'internal/themes/default/templates/composer.html',
]
hashes = {}
for name in files:
    p = Path(name)
    if not p.exists():
        continue
    s = p.read_text(encoding='utf-8')
    a = s.index('  <form class="compose-pane-form"')
    b = s.index('  </form>', a) + len('  </form>')
    hashes[name] = hashlib.sha256(s[a:b].encode()).hexdigest()[:16]
unique = set(hashes.values())
print('composer forms:', len(hashes), 'unique:', len(unique), hashes)
if len(unique) != 1:
    raise SystemExit('формы композера в темах различаются')
PY

if [ "${1:-}" = "--live" ]; then
  DB=${2:-$ROOT/data/mail2one.db}
  echo "== live db: $DB"
  python3 scripts/audit_live.py "$DB"
fi

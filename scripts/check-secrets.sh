#!/usr/bin/env bash
# Проверяет репозиторий перед публикацией.
# Все правила лежат в security/secret-rules.txt, здесь только исполнение.
set -euo pipefail

GIT_DIR_DEFAULT=$(git rev-parse --absolute-git-dir 2>/dev/null || true)
BARE=${1:-${GIT_DIR_DEFAULT:-.}}
ROOT=$(git rev-parse --show-toplevel 2>/dev/null || dirname "$BARE")
RULES=${RULES:-$ROOT/security/secret-rules.txt}

if [ ! -f "$RULES" ]; then
  echo "Нет файла правил: $RULES" >&2
  exit 2
fi

paths=()
regexes=()
while IFS= read -r line; do
  case "$line" in
    ''|'#'*) continue ;;
  esac
  kind=${line%%:*}
  value=${line#*:}
  case "$kind" in
    path) paths+=("$value") ;;
    regex) regexes+=("$value") ;;
    *) echo "Неизвестное правило: $line" >&2; exit 2 ;;
  esac
done < "$RULES"

if [ "${#paths[@]}" -eq 0 ] || [ "${#regexes[@]}" -eq 0 ]; then
  echo "Правила секретов пустые или битые" >&2
  exit 2
fi

refs=$(git --git-dir="$BARE" for-each-ref --format='%(refname)' refs/heads refs/tags)
fail=0

for ref in $refs; do
  while IFS= read -r f; do
    # Примеры окружения не считаем секретом.
    case "$f" in
      *.env.example) continue ;;
    esac
    for pat in "${paths[@]}"; do
      if [[ "$f" == $pat ]]; then
        echo "ЗАПРЕЩЁННЫЙ ФАЙЛ: $ref:$f (правило path:$pat)" >&2
        fail=1
      fi
    done
  done < <(git --git-dir="$BARE" ls-tree -r --name-only "$ref")
done

combined=$(IFS='|'; echo "${regexes[*]}")
for ref in $refs; do
  if git --git-dir="$BARE" grep -n -I -E "$combined" "$ref" -- . >/tmp/mail2one-secret-scan 2>/dev/null; then
    echo "ПОДОЗРЕНИЕ НА СЕКРЕТ в $ref:" >&2
    cat /tmp/mail2one-secret-scan >&2
    fail=1
  fi
done
rm -f /tmp/mail2one-secret-scan

if [ "$fail" -ne 0 ]; then
  echo "Публикация остановлена: проверь секреты и историю." >&2
  exit 1
fi
echo "Секретов в публикуемых файлах не найдено."

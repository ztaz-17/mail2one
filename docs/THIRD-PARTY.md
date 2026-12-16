# Третьи стороны: зависимости и лицензии

Первый этап использует несколько внешних пакетов. Лицензии проверены по файлам
в модулях: MIT, BSD-2/3, ISC и Apache-2.0, всё проходит
[LICENSE-POLICY.md](LICENSE-POLICY.md). Прямые зависимости зафиксированы в
`go.mod`, транзитивные в `go.sum`; версии не плавают.

## Прямые зависимости

| Компонент | Версия | Лицензия | Зачем | Статус |
|---|---|---|---|---|
| Go stdlib | 1.27 | BSD-3-Clause | основа бэкенда | подключён |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause | драйвер SQLite без cgo | подключён |
| github.com/emersion/go-imap/v2 | v2.0.0-beta.10 | MIT | IMAP-клиент | подключён |
| github.com/emersion/go-message | v0.18.2 | MIT | разбор MIME и писем | подключён |
| golang.org/x/net | v0.65.0 | BSD-3-Clause | разбор и очистка HTML писем | подключён |

## Транзитивные зависимости

| Компонент | Версия | Лицензия | Откуда |
|---|---|---|---|
| github.com/emersion/go-sasl | 2024-10-20 | MIT | go-imap |
| golang.org/x/text | v0.45.0 | BSD-3-Clause | го-message, x/net |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | modernc.org/libc |
| modernc.org/libc, memory, mathutil | v1.80.1, v1.12.1, v1.7.1 | BSD-3-Clause | modernc.org/sqlite |
| github.com/dustin/go-humanize | v1.1.0 | MIT | modernc.org/sqlite |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | modernc.org/sqlite |
| github.com/mattn/go-isatty | v0.0.24 | MIT | modernc.org/sqlite |
| github.com/ncruces/go-strftime | v1.1.0 | ISC | modernc.org/sqlite |
| github.com/remyoudompheng/bigfft | 2023-01-29 | BSD-3-Clause | modernc.org/sqlite |

## Фронтенд

| Компонент | Версия | Лицензия | Зачем |
|---|---|---|---|
| React | 18.3.1 | MIT | интерфейс |
| React DOM | 18.3.1 | MIT | рендер |
| react-router-dom | 6.28.0 | MIT | маршруты |
| Vite | 6.3.5 | MIT | сборка |
| esbuild | 0.25.x | MIT | сборка Vite |
| TypeScript | 5.7.3 | Apache-2.0 | типы |
| Nunito Sans | 2024 | OFL-1.1 | шрифт интерфейса, файлы в web/src/theme/fonts |
| Node.js | 22+ | MIT-подобная | dev-сервер и статика |
| Playwright | 1.55.0 | Apache-2.0 | браузерный смоук `web/e2e` и CI (devDependency) |

Nunito Sans используется в теме `default` (`internal/themes/default/fonts`,
OFL-1.1) и в пакетах тем. DOMPurify не подключён: HTML писем очищается на
сервере, клиентская вторая линия - Shadow DOM и CSP. Tauri не используется,
десктоп-оболочка не начата.

## Правила учёта

- Каждая новая зависимость сразу попадает в эту таблицу с лицензией.
- Перед релизом собирается SBOM (`syft dir:. -o cyclonedx-json`).
- `go-licenses check ./...` и проверка npm-лицензий должны быть зелёными.
- Запрещённые лицензии: GPL, AGPL, SSPL, BUSL, Commons Clause, NonCommercial,
  LGPL без отдельного разбора.

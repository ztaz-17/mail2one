# mail2one web

React + TypeScript + Vite. Один фронтенд для браузера, позже для Tauri-оболочки.

## Разработка

- Vite dev server: `127.0.0.1:5174`, база `/mail2one/`.
- API проксируется на Go-ядро `127.0.0.1:8090`.

```bash
cd web
npm ci
npm run dev        # Vite на 127.0.0.1:5174
npm run typecheck  # проверка типов
npm run build      # типы и production-сборка в dist/
npm run check:locales  # ru покрывает en, лишних ключей нет
```

## Структура

```
src/
  app/App.tsx          провайдеры и маршруты
  theme/               режим темы, tokens, light, dark
  styles/              base (сброс), shell (каркас), sidebar, mail (список)
  components/          общие элементы: icons, layout (AppShell, Sidebar, Topbar)
  features/mail/       модель, демо-данные, выборка, список и строки писем
  lib/                 api (HTTP), format (даты и инициалы)
  i18n/                провайдер и locales/{en,ru}.json
```

## Правила

- Фичи в `src/features/<feature>/`, общие элементы в `src/components/`.
- Строки только через `src/i18n`, ключи в `src/i18n/locales/{en,ru}.json`.
  Английский источник, русский поверх, отсутствующий ключ отдаёт английский.
  Подстановки — `{count}`, а не склейка строк.
- Оформление — только через переменные темы из `src/theme/`, подробности в
  [docs/THEMES.md](../docs/THEMES.md). Литеральных цветов в компонентах нет,
  inline-стилей нет (CSP).
- Данные ходят только через `src/lib/api.ts`. Пока API отдаёт health и version,
  список писем — демо-данные с честной пометкой «Демо».
- Никаких секретов, токенов и адресов в коде и сборке.
- Внешние шрифты и картинки не грузятся: приватность, CSP и офлайн.

Tauri-оболочка появится в отдельном каталоге `desktop/` позже и будет
использовать эту же сборку.

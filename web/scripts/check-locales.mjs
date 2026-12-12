import { readFileSync, readdirSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

// Проверка полноты локалей: en — источник, остальные языки обязаны покрывать
// его ключи один в один. Правило из docs/I18N.md и ADR-005.

const here = dirname(fileURLToPath(import.meta.url))
const localesDir = join(here, '..', 'src', 'i18n', 'locales')

/** @type {Record<string, Record<string, string>>} */
const locales = {}
for (const file of readdirSync(localesDir)) {
  if (!file.endsWith('.json')) continue
  const lang = file.slice(0, -'.json'.length)
  locales[lang] = JSON.parse(readFileSync(join(localesDir, file), 'utf8'))
}

const source = locales.en
if (!source) {
  console.error('check-locales: нет en.json')
  process.exit(2)
}

let failed = false
for (const [lang, dict] of Object.entries(locales)) {
  if (lang === 'en') continue
  const missing = Object.keys(source).filter((key) => !(key in dict))
  const extra = Object.keys(dict).filter((key) => !(key in source))
  const empty = Object.keys(dict).filter((key) => String(dict[key]).trim() === '')
  if (missing.length > 0) {
    console.error(`${lang}: нет ключей (${missing.length}): ${missing.join(', ')}`)
    failed = true
  }
  if (extra.length > 0) {
    console.error(`${lang}: лишние ключи (${extra.length}): ${extra.join(', ')}`)
    failed = true
  }
  if (empty.length > 0) {
    console.error(`${lang}: пустые значения (${empty.length}): ${empty.join(', ')}`)
    failed = true
  }
}

if (failed) process.exit(1)
console.log(`check-locales: языки в порядке (${Object.keys(locales).length})`)

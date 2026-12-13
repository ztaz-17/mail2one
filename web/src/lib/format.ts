// Форматирование значений, которые зависят от локали. Строки интерфейса
// берутся из i18n, а даты и числа собирает Intl, как требует docs/I18N.md.

const INTL_LOCALES: Record<string, string> = { en: 'en-US', ru: 'ru-RU' }

function intlLocale(locale: string): string {
  return INTL_LOCALES[locale] ?? locale
}

/**
 * Время письма в списке: сегодня — часы и минуты, в этом году — день и месяц,
 * иначе — полная дата. Формат задаёт Intl, а не склейка строк.
 */
export function formatListDate(iso: string, locale: string, now: Date = new Date()): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const tag = intlLocale(locale)

  if (date.toDateString() === now.toDateString()) {
    return new Intl.DateTimeFormat(tag, { hour: '2-digit', minute: '2-digit' }).format(date)
  }
  if (date.getFullYear() === now.getFullYear()) {
    return new Intl.DateTimeFormat(tag, { day: 'numeric', month: 'short' }).format(date)
  }
  return new Intl.DateTimeFormat(tag, {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric'
  }).format(date)
}

/** Относительное время для списка: сегодня «5 ч назад», вчера «вчера», дальше дата. */
export function formatRelativeDate(iso: string, locale: string, now: Date = new Date()): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const tag = intlLocale(locale)
  const diff = now.getTime() - date.getTime()
  if (date.toDateString() === now.toDateString()) {
    const hours = Math.floor(diff / 3_600_000)
    if (hours >= 1) return new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }).format(-hours, 'hour')
    const minutes = Math.max(1, Math.floor(diff / 60_000))
    return new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }).format(-minutes, 'minute')
  }
  const yesterday = new Date(now)
  yesterday.setDate(now.getDate() - 1)
  if (date.toDateString() === yesterday.toDateString()) {
    return new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }).format(-1, 'day')
  }
  return formatListDate(iso, locale, now)
}

/** Полная дата и время письма для панели чтения. */
export function formatFullDate(iso: string, locale: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return new Intl.DateTimeFormat(intlLocale(locale), {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  }).format(date)
}

/** Инициалы для аватара: до двух первых букв имени отправителя. */
export function initials(name: string): string {
  const words = name
    .trim()
    .split(/\s+/)
    .filter((word) => word.length > 0)
  if (words.length === 0) return '?'
  const letters = words.slice(0, 2).map((word) => word[0] ?? '')
  return letters.join('').toUpperCase()
}

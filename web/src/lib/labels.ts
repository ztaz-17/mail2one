import type { Label } from './api'

/** Отображаемое имя метки: системные без имени берут перевод. */
export function labelDisplayName(label: Label, t: (key: string) => string): string {
  if (label.system_key && !label.name) return t('label.' + label.system_key)
  return label.name
}

/**
 * Все метки, включая служебные «В ожидании» и «Ошибка». Они обрабатываются
 * как обычные: видны в списке, фильтрах, выборе меток и настройках.
 */
export function userLabels(labels: Label[]): Label[] {
  return labels
}

/** Ключ IMAP: латиница, цифры, дефис и подчёркивание, до 40 символов. */
export function normalizeLabelKeyword(value: string): string {
  return value.trim().toLowerCase()
}

export function isValidLabelKeyword(value: string): boolean {
  return /^[a-z0-9][a-z0-9_-]{0,39}$/.test(value)
}

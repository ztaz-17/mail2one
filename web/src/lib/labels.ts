import type { Label } from './api'

/** Отображаемое имя метки: системные без имени берут перевод. */
export function labelDisplayName(label: Label, t: (key: string) => string): string {
  if (label.system_key && !label.name) return t('label.' + label.system_key)
  return label.name
}

/** Только пользовательские метки: служебные pending/error — не ручные метки. */
export function userLabels(labels: Label[]): Label[] {
  return labels.filter((label) => !label.system_key)
}

// Локальные настройки интерфейса: плотность списка.

export type Density = 'normal' | 'compact' | 'spacious'

const STORAGE_KEY = 'mail2one.density'

function isDensity(value: string | null): value is Density {
  return value === 'normal' || value === 'compact' || value === 'spacious'
}

export function readDensity(): Density {
  const saved = localStorage.getItem(STORAGE_KEY)
  return isDensity(saved) ? saved : 'normal'
}

export function applyDensity(density: Density): void {
  document.documentElement.dataset.density = density
}

export function saveDensity(density: Density): void {
  localStorage.setItem(STORAGE_KEY, density)
  applyDensity(density)
}

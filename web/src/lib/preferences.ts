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

const PAGE_SIZE_KEY = 'mail2one.pageSize'
const PAGE_SIZES = [25, 50, 100, 200]

export function readPageSize(): number {
  const saved = Number(localStorage.getItem(PAGE_SIZE_KEY))
  return PAGE_SIZES.includes(saved) ? saved : 50
}

export function savePageSize(size: number): void {
  if (PAGE_SIZES.includes(size)) localStorage.setItem(PAGE_SIZE_KEY, String(size))
}

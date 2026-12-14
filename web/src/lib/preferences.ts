// Локальные настройки интерфейса.

const PAGE_SIZE_KEY = 'mail2one.pageSize'
const PAGE_SIZES = [25, 50, 100, 200]

export function readPageSize(): number {
  const saved = Number(localStorage.getItem(PAGE_SIZE_KEY))
  return PAGE_SIZES.includes(saved) ? saved : 50
}

export function savePageSize(size: number): void {
  if (PAGE_SIZES.includes(size)) localStorage.setItem(PAGE_SIZE_KEY, String(size))
}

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

const SEND_DELAY_KEY = 'mail2one.sendDelay'

export function readSendDelay(): number {
  const raw = localStorage.getItem(SEND_DELAY_KEY)
  if (raw === null) return 30
  const saved = Number(raw)
  return Number.isFinite(saved) && saved >= 0 ? saved : 30
}

export function saveSendDelay(seconds: number): void {
  localStorage.setItem(SEND_DELAY_KEY, String(Math.max(0, Math.floor(seconds))))
}


const IDLE_LOCK_KEY = 'mail2one.idleLockMinutes'
export const IDLE_LOCK_OPTIONS = [5, 15, 30, 60]

export function readIdleLockMinutes(): number {
  const raw = localStorage.getItem(IDLE_LOCK_KEY)
  if (raw === null) return 15
  const saved = Number(raw)
  return Number.isFinite(saved) && saved > 0 ? saved : 15
}

export function saveIdleLockMinutes(minutes: number): void {
  localStorage.setItem(IDLE_LOCK_KEY, String(minutes))
  window.dispatchEvent(new Event('mail2one:idle-lock'))
}


const ONBOARDED_KEY = 'mail2one.onboarded'

export function readOnboarded(): boolean {
  return localStorage.getItem(ONBOARDED_KEY) === '1'
}

export function saveOnboarded(): void {
  localStorage.setItem(ONBOARDED_KEY, '1')
}


const SIDEBAR_COLLAPSED_KEY = 'mail2one.sidebarCollapsed'

export function readSidebarCollapsed(): boolean {
  return localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
}

export function saveSidebarCollapsed(collapsed: boolean): void {
  localStorage.setItem(SIDEBAR_COLLAPSED_KEY, collapsed ? '1' : '0')
}


const ACCOUNT_DENSITY_KEY = 'mail2one.accountDensity'
export const ACCOUNT_DENSITY_EVENT = 'mail2one:account-density'

export function readAccountDensities(): Record<string, string> {
  try {
    const raw = localStorage.getItem(ACCOUNT_DENSITY_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw) as Record<string, unknown>
    const out: Record<string, string> = {}
    for (const [key, value] of Object.entries(parsed)) {
      if (typeof value === 'string' && ['normal', 'compact', 'spacious'].includes(value)) out[key] = value
    }
    return out
  } catch {
    return {}
  }
}

export function saveAccountDensities(map: Record<string, string>): void {
  localStorage.setItem(ACCOUNT_DENSITY_KEY, JSON.stringify(map))
  window.dispatchEvent(new Event(ACCOUNT_DENSITY_EVENT))
}

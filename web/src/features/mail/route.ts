// Адресное состояние экрана почты.
//
// Раньше URL всегда был /mail2one/, поэтому кнопка «Назад» в браузере
// уводила с сайта, а обновление страницы возвращало на главную. Теперь
// выбранная папка/метка/общая папка, открытое письмо, поиск и настройки
// живут в query-параметрах, поэтому «Назад» и «Обновить» работают как
// обычные ссылки.
//
// Примеры:
//   /mail2one/?virtual=custom%3A7
//   /mail2one/?virtual=custom%3A7&message=123
//   /mail2one/?folder=12&message=123
//   /mail2one/?folder=12&q=%D1%81%D1%87%D1%91%D1%82
//   /mail2one/?folder=12&settings=appearance

export type Selection =
  | { kind: 'folder'; id: number }
  | { kind: 'label'; id: number }
  | { kind: 'virtual'; id: string }

export interface MailRoute {
  selection: Selection | null
  messageId: number | null
  query: string
  settings: string | null
  journal?: boolean
  rules?: boolean
  files?: boolean
}

export const SETTINGS_SECTIONS = [
  'appearance',
  'theme',
  'password',
  'accounts',
  'signatures',
  'templates',
  'autoresponder',
  'reminders',
  'senderlists',
  'labels',
  'virtual',
  'plugins',
  'diagnostics',
  'about'
] as const

function positiveInt(value: string | null): number | null {
  if (!value || !/^\d+$/.test(value)) return null
  const parsed = Number(value)
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : null
}

export function parseMailRoute(search: string): MailRoute {
  const params = new URLSearchParams(search)
  let selection: Selection | null = null
  const folder = positiveInt(params.get('folder'))
  const label = positiveInt(params.get('label'))
  const virtual = params.get('virtual')
  if (folder !== null) selection = { kind: 'folder', id: folder }
  else if (label !== null) selection = { kind: 'label', id: label }
  else if (virtual) selection = { kind: 'virtual', id: virtual }

  let settings: string | null = null
  if (params.has('settings')) {
    const raw = params.get('settings') || 'appearance'
    // «Хранилище» переехало в «О программе»; старые ссылки ведут туда же.
    const value = raw === 'storage' ? 'about' : raw
    settings = (SETTINGS_SECTIONS as readonly string[]).includes(value) ? value : 'appearance'
  }

  return {
    selection,
    messageId: positiveInt(params.get('message')),
    query: params.get('q') ?? '',
    settings,
    journal: params.get('journal') === '1',
    rules: params.get('rules') === '1',
    files: params.get('files') === '1'
  }
}

export function mailRouteUrl(route: MailRoute): string {
  const params = new URLSearchParams()
  if (route.selection) {
    const id = route.selection.kind === 'virtual' ? route.selection.id : String(route.selection.id)
    params.set(route.selection.kind, id)
  }
  if (route.messageId !== null) params.set('message', String(route.messageId))
  if (route.query) params.set('q', route.query)
  if (route.settings) params.set('settings', route.settings)
  if (route.journal) params.set('journal', '1')
  if (route.rules) params.set('rules', '1')
  if (route.files) params.set('files', '1')
  const query = params.toString()
  return query ? '/?' + query : '/'
}

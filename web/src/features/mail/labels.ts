import type { FolderRole, ViewId } from './types'

// Ключи переводов для дерева и заголовка панели. Подписи берутся из i18n,
// здесь только маппинг смысла на ключ, чтобы не дублировать его в компонентах.

export const VIEW_LABELS: Record<ViewId, string> = {
  all: 'nav.views.all',
  unread: 'nav.views.unread',
  starred: 'nav.views.starred',
  drafts: 'nav.views.drafts',
  sent: 'nav.views.sent'
}

export const FOLDER_LABELS: Record<FolderRole, string> = {
  inbox: 'folder.inbox',
  sent: 'folder.sent',
  drafts: 'folder.drafts',
  trash: 'folder.trash',
  junk: 'folder.junk'
}

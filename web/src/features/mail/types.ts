// Модель почты для первого экрана. Пока данные демонстрационные:
// синхронизация и база появятся отдельными шагами (docs/FEATURES.md).

export type FolderRole = 'inbox' | 'sent' | 'drafts' | 'trash' | 'junk'

/** Быстрые виды над списком всех ящиков. */
export type ViewId = 'all' | 'unread' | 'starred' | 'drafts' | 'sent'

/** Что показано в списке: общий вид или папка конкретного ящика. */
export type Selection = { kind: 'view'; view: ViewId } | { kind: 'folder'; folderId: string }

export interface MailAccount {
  id: string
  /** Имя в дереве ящиков, это данные пользователя, а не строка интерфейса. */
  name: string
  address: string
  /** CSS-класс цвета ящика из палитры темы. */
  colorClass: string
}

export interface MailFolder {
  /** Идентификатор папки в виде "<accountId>:<role>". */
  id: string
  accountId: string
  role: FolderRole
  unread: number
}

export interface MailMessage {
  id: string
  accountId: string
  folderId: string
  fromName: string
  fromAddress: string
  subject: string
  snippet: string
  /** ISO-время получения или сохранения. */
  at: string
  unread: boolean
  starred: boolean
  hasAttachment: boolean
}

/** Счётчики для дерева и быстрых видов. */
export interface MailCounts {
  all: number
  unread: number
  starred: number
  drafts: number
  sent: number
}

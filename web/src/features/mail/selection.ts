import type { MailAccount, MailCounts, MailFolder, MailMessage, Selection } from './types'
import { FOLDER_ROLES } from './folderRoles'

/** Собирает папки ящиков и считает непрочитанные для дерева. */
export function buildFolders(accounts: MailAccount[], messages: MailMessage[]): MailFolder[] {
  const unreadByFolder = new Map<string, number>()
  for (const message of messages) {
    if (!message.unread) continue
    unreadByFolder.set(message.folderId, (unreadByFolder.get(message.folderId) ?? 0) + 1)
  }
  return accounts.flatMap((account) =>
    FOLDER_ROLES.map((role) => {
      const id = `${account.id}:${role}`
      return {
        id,
        accountId: account.id,
        role,
        unread: unreadByFolder.get(id) ?? 0
      }
    })
  )
}

function isRole(message: MailMessage, role: MailFolder['role']): boolean {
  return message.folderId.endsWith(`:${role}`)
}

/** Счётчики быстрых видов: «Все входящие» считает непрочитанное во всех ящиках. */
export function countViews(messages: MailMessage[]): MailCounts {
  const inbox = messages.filter((message) => isRole(message, 'inbox'))
  return {
    all: inbox.filter((message) => message.unread).length,
    unread: inbox.filter((message) => message.unread).length,
    starred: messages.filter((message) => message.starred).length,
    drafts: messages.filter((message) => isRole(message, 'drafts')).length,
    sent: messages.filter((message) => isRole(message, 'sent')).length
  }
}

/** Отбирает письма под выбранный вид и поисковый запрос. */
export function filterMessages(
  messages: MailMessage[],
  selection: Selection,
  query: string
): MailMessage[] {
  const base = messages.filter((message) => {
    if (selection.kind === 'folder') return message.folderId === selection.folderId
    switch (selection.view) {
      case 'all':
        return isRole(message, 'inbox')
      case 'unread':
        return isRole(message, 'inbox') && message.unread
      case 'starred':
        return message.starred
      case 'drafts':
        return isRole(message, 'drafts')
      case 'sent':
        return isRole(message, 'sent')
    }
  })

  const needle = query.trim().toLowerCase()
  if (!needle) return base
  return base.filter((message) =>
    [message.fromName, message.fromAddress, message.subject, message.snippet].some((value) =>
      value.toLowerCase().includes(needle)
    )
  )
}

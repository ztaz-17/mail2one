import type { FolderRole } from './types'

// Роли папок одинаковы у любого ящика: так задаёт протокол IMAP, а не провайдер.
export const FOLDER_ROLES: FolderRole[] = ['inbox', 'sent', 'drafts', 'trash', 'junk']

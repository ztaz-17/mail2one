import type { Account, Folder } from './api'

// Общие правила для папок: названия, порядок и группировка по ящикам.
// Используются деревом, меню перемещения в тулбаре и меню в письме, чтобы
// списки папок везде совпадали.

const FOLDER_ROLE_ORDER = ['inbox', 'sent', 'drafts', 'archive', 'junk', 'trash']

export function folderLabel(folder: Folder, t: (key: string) => string): string {
  if (folder.role && folder.role !== 'other') {
    const key = 'folder.' + folder.role
    const label = t(key)
    if (label !== key) return label
  }
  return folder.name
}

function folderOrder(folder: Folder): number {
  const index = FOLDER_ROLE_ORDER.indexOf(folder.role)
  return index === -1 ? FOLDER_ROLE_ORDER.length : index
}

export function compareFolders(a: Folder, b: Folder): number {
  return folderOrder(a) - folderOrder(b) || a.name.localeCompare(b.name)
}

export interface FolderOption {
  id: number
  name: string
}

export interface FolderGroup {
  account: string
  folders: FolderOption[]
}

interface FolderGroupOptions {
  onlyAccountId?: number
  excludeFolderId?: number
}

export function groupFoldersByAccount(
  accounts: Account[],
  folders: Folder[],
  t: (key: string) => string,
  options: FolderGroupOptions = {}
): FolderGroup[] {
  return accounts
    .filter((account) => options.onlyAccountId === undefined || account.id === options.onlyAccountId)
    .map((account) => ({
      account: account.email,
      folders: folders
        .filter((folder) => folder.account_id === account.id && folder.id !== options.excludeFolderId)
        .sort(compareFolders)
        .map((folder) => ({ id: folder.id, name: folderLabel(folder, t) }))
    }))
    .filter((group) => group.folders.length > 0)
}

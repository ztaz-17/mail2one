import type { Folder } from '../../lib/api'

/** Спам ли это письмо: по роли папки, а если роль не пришла — по имени. */
export function messageIsJunk(
  message: { folder_id?: number; folder_role?: string },
  folders: Folder[]
): boolean {
  if (message.folder_role === 'junk') return true
  const folder = folders.find((item) => item.id === message.folder_id)
  if (!folder) return false
  if (folder.role === 'junk') return true
  return /^(спам|junk|spam)$/i.test(folder.name.trim())
}

import { useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { ApiError, api } from '../../lib/api'
import type { Account, Folder } from '../../lib/api'

interface FoldersDialogProps {
  account: Account
  folders: Folder[]
  onClose: () => void
  onMessage: (message: string) => void
  onChanged: () => void
}

/** Папки ящика: создание и переименование. Удаление папок не делаем. */
export function FoldersDialog({ account, folders, onClose, onMessage, onChanged }: FoldersDialogProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [editing, setEditing] = useState<number | null>(null)
  const [editName, setEditName] = useState('')
  const [error, setError] = useState('')

  const ownFolders = folders
    .filter((folder) => folder.account_id === account.id)
    .sort((a, b) => a.name.localeCompare(b.name, 'ru'))

  const create = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!name.trim() || busy) return
    setBusy(true)
    setError('')
    try {
      await api.createFolder(account.id, name.trim())
      setName('')
      onMessage(t('folders.created'))
      onChanged()
      window.setTimeout(onChanged, 2500)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'folder.exists') setError(t('folder.exists'))
      else setError(t('common.error'))
    } finally {
      setBusy(false)
    }
  }

  const remove = async (folder: Folder) => {
    let confirmText = t('folders.delete_confirm') + ' ' + folder.name + '?'
    if (folder.total > 0) {
      confirmText = t('folders.delete_nonempty', { count: folder.total }) + ' ' + folder.name + '?'
    }
    if (!window.confirm(confirmText)) return
    if (folder.total > 0 && !window.confirm(t('folders.delete_second'))) return
    try {
      await api.deleteFolder(folder.id, folder.total > 0)
      onMessage(t('folders.deleted'))
      onChanged()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'folder.not_empty') setError(t('folders.not_empty'))
      else setError(t('common.error'))
    }
  }

  const rename = async (folder: Folder) => {
    const value = editName.trim()
    if (!value || value === folder.name) {
      setEditing(null)
      return
    }
    try {
      await api.renameFolder(folder.id, value)
      setEditing(null)
      onMessage(t('folders.renamed'))
      onChanged()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'folder.exists') setError(t('folder.exists'))
      else setError(t('common.error'))
    }
  }

  if (templates.folders) {
    return (
      <ThemeTemplate
        html={templates.folders}
        t={t}
        data={{
          email: account.email,
          name,
          error,
          createDisabled: busy || !name.trim(),
          roleOptions: [
            { optValue: '', label: t('folders.role.none') },
            { optValue: 'inbox', label: t('folder.inbox') },
            { optValue: 'sent', label: t('folder.sent') },
            { optValue: 'drafts', label: t('folder.drafts') },
            { optValue: 'archive', label: t('folder.archive') },
            { optValue: 'junk', label: t('folder.junk') },
            { optValue: 'trash', label: t('folder.trash') }
          ],
          folders: ownFolders.map((folder) => ({
            id: folder.id,
            name: folder.name,
            role: folder.role,
            total: folder.total,
            editable: !folder.role,
            icon: folder.role === 'inbox' ? 'inbox' : folder.role === 'trash' ? 'trash' : 'folder'
          }))
        }}
        models={{ name: { value: name, onChange: setName } }}
        actions={{
          backdrop: (event) => {
            if (event.target === event.currentTarget) onClose()
          },
          close: () => onClose(),
          create: (event) => void create(event as React.FormEvent),
          renameFolder: (event, id) => {
            const folder = ownFolders.find((item) => item.id === Number(id))
            const value = (event.target as HTMLInputElement).value.trim()
            if (!folder || !value || value === folder.name) return
            api.renameFolder(folder.id, value)
              .then(() => { onMessage(t('folders.renamed')); onChanged() })
              .catch((err) => {
                if (err instanceof ApiError && err.code === 'folder.exists') setError(t('folder.exists'))
                else setError(t('common.error'))
              })
          },
          changeRole: (event, id) => {
            const folder = ownFolders.find((item) => item.id === Number(id))
            if (!folder) return
            const role = (event.target as HTMLSelectElement).value
            api.setFolderRole(folder.id, role)
              .then(() => { onMessage(t('folders.role_saved')); onChanged() })
              .catch(() => onMessage(t('common.error')))
          },
          deleteFolder: (_event, id) => {
            const folder = ownFolders.find((item) => item.id === Number(id))
            if (folder) void remove(folder)
          }
        }}
      />
    )
  }

  return (
    <div className="dialog-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose()
    }}>
      <div className="dialog folders-dialog">
        <header className="dialog-head">
          <h2>{t('folders.title')} · {account.email}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>

        <form className="folder-create" onSubmit={create}>
          <input
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder={t('folders.name')}
            aria-label={t('folders.name')}
          />
          <button type="submit" className="primary-button" disabled={busy || !name.trim()}>
            {t('folders.create')}
          </button>
        </form>
        {error ? <p className="dialog-error" role="alert">{error}</p> : null}

        <ul className="folder-list">
          {ownFolders.map((folder) => (
            <li className="folder-row" key={folder.id}>
              <Icon name={folder.role === 'inbox' ? 'inbox' : folder.role === 'trash' ? 'trash' : 'folder'} size={16} />
              {editing === folder.id ? (
                <input
                  autoFocus
                  value={editName}
                  onChange={(event) => setEditName(event.target.value)}
                  onBlur={() => void rename(folder)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter') void rename(folder)
                    if (event.key === 'Escape') setEditing(null)
                  }}
                />
              ) : (
                <span className="folder-row-name">{folder.name}</span>
              )}
              <select
                className="folder-role-select"
                value={folder.role}
                aria-label={t('folders.role')}
                onChange={(event) => {
                  const role = event.target.value
                  api.setFolderRole(folder.id, role)
                    .then(() => {
                      onMessage(t('folders.role_saved'))
                      onChanged()
                    })
                    .catch(() => onMessage(t('common.error')))
                }}
              >
                <option value="">{t('folders.role.none')}</option>
                <option value="inbox">{t('folder.inbox')}</option>
                <option value="sent">{t('folder.sent')}</option>
                <option value="drafts">{t('folder.drafts')}</option>
                <option value="archive">{t('folder.archive')}</option>
                <option value="junk">{t('folder.junk')}</option>
                <option value="trash">{t('folder.trash')}</option>
              </select>
              {folder.role ? (
                <span className="folder-row-system">{t('folders.system')}</span>
              ) : (
                <>
                  <button
                    type="button"
                    className="ghost-button folder-row-action"
                    onClick={() => {
                      setEditing(folder.id)
                      setEditName(folder.name)
                    }}
                  >
                    {t('folders.rename')}
                  </button>
                  <button
                    type="button"
                    className="icon-button"
                    title={t('folders.delete')}
                    aria-label={t('folders.delete')}
                    onClick={() => void remove(folder)}
                  >
                    <Icon name="trash" size={14} />
                  </button>
                </>
              )}
              <span className="folder-row-count">{folder.total}</span>
            </li>
          ))}
        </ul>
        <p className="dialog-hint">{t('folders.hint')}</p>
        <footer className="dialog-foot">
          <button type="button" className="ghost-button" onClick={onClose}>{t('actions.close')}</button>
        </footer>
      </div>
    </div>
  )
}

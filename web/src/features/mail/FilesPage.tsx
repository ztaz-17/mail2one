import { useCallback, useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { ApiError, api, type FilesFile, type FilesFolder, type FilesList } from '../../lib/api'
import { useI18n } from '../../i18n'

interface FilesPageProps {
  onClose: () => void
  onOpenPlugins: () => void
  onMessage: (message: string) => void
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0) + ' KB'
  if (bytes < 1024 * 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
  return (bytes / (1024 * 1024 * 1024)).toFixed(2) + ' GB'
}

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    if (err.code === 'files.quota') return err.message || 'Закончилось место в облаке'
    if (err.code === 'files.too_large') return err.message || 'Файл слишком большой'
    if (err.code === 'files.exists') return err.message || 'Файл или папка с таким именем уже есть'
    if (err.code === 'files.folder_not_empty') return err.message || 'Папка не пуста'
    if (err.code === 'files.invalid_name') return err.message || 'Недопустимое имя'
    if (err.message) return err.message
  }
  return fallback
}

/** Файловый сервер «Облако»: папки, загрузка, скачивание, переименование, удаление. */
export function FilesPage({ onClose, onOpenPlugins, onMessage }: FilesPageProps) {
  const { t, locale } = useI18n()
  const [folderId, setFolderId] = useState(0)
  const [data, setData] = useState<FilesList | null>(null)
  const [loading, setLoading] = useState(true)
  const [disabled, setDisabled] = useState(false)
  const [error, setError] = useState('')
  const [uploading, setUploading] = useState(false)
  const [newFolderOpen, setNewFolderOpen] = useState(false)
  const [newFolderName, setNewFolderName] = useState('')
  const [rename, setRename] = useState<{ kind: 'file' | 'folder'; id: number; name: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const uploadRef = useRef<HTMLInputElement>(null)
  const folderInputRef = useRef<HTMLInputElement>(null)

  const load = useCallback(async (id: number) => {
    setLoading(true)
    setError('')
    setDisabled(false)
    try {
      const result = await api.filesList(id)
      setData(result)
      setFolderId(id)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'files.disabled') {
        setDisabled(true)
        setData(null)
      } else {
        setError(errorText(err, t('common.error')))
      }
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void load(0)
  }, [load])

  const reload = useCallback(() => load(folderId), [load, folderId])

  const openFolder = (id: number) => {
    setRename(null)
    setNewFolderOpen(false)
    void load(id)
  }

  const uploadFiles = async (files: FileList | null) => {
    if (!files || files.length === 0 || uploading) return
    setUploading(true)
    setError('')
    let done = 0
    let firstError = ''
    for (const file of Array.from(files)) {
      try {
        await api.filesUpload(folderId, file)
        done += 1
      } catch (err) {
        if (!firstError) firstError = errorText(err, t('common.error'))
      }
    }
    if (uploadRef.current) uploadRef.current.value = ''
    setUploading(false)
    await reload()
    if (firstError) setError(firstError)
    if (done > 0) onMessage(t('files.uploaded', { count: done }))
  }

  const createFolder = async (event: React.FormEvent) => {
    event.preventDefault()
    const name = newFolderName.trim()
    if (!name || busy) return
    setBusy(true)
    setError('')
    try {
      await api.filesCreateFolder(name, folderId)
      setNewFolderName('')
      setNewFolderOpen(false)
      await reload()
      onMessage(t('files.folder_created'))
    } catch (err) {
      setError(errorText(err, t('common.error')))
    } finally {
      setBusy(false)
    }
  }

  const saveRename = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!rename || busy) return
    const name = rename.name.trim()
    if (!name) return
    setBusy(true)
    setError('')
    try {
      if (rename.kind === 'folder') await api.filesRenameFolder(rename.id, name)
      else await api.filesRename(rename.id, name)
      setRename(null)
      await reload()
    } catch (err) {
      setError(errorText(err, t('common.error')))
    } finally {
      setBusy(false)
    }
  }

  const deleteFile = async (file: FilesFile) => {
    if (!window.confirm(t('files.delete_file_confirm', { name: file.name }))) return
    try {
      await api.filesDelete(file.id)
      await reload()
    } catch (err) {
      setError(errorText(err, t('common.error')))
    }
  }

  const deleteFolder = async (folder: FilesFolder) => {
    if (!window.confirm(t('files.delete_folder_confirm', { name: folder.name }))) return
    try {
      await api.filesDeleteFolder(folder.id)
      await reload()
    } catch (err) {
      setError(errorText(err, t('common.error')))
    }
  }

  const dateText = (raw: string) => {
    const date = new Date(raw)
    if (Number.isNaN(date.getTime())) return ''
    return date.toLocaleDateString(locale, { day: 'numeric', month: 'short', year: 'numeric' })
  }

  const usage = data?.usage
  const usedPercent = usage && usage.quota > 0 ? Math.min(100, Math.round((usage.used / usage.quota) * 100)) : 0

  return (
    <div className="files-page">
      <header className="files-head">
        <div className="files-head-text">
          <h1>{t('files.title')}</h1>
          <p>{t('files.subtitle')}</p>
        </div>
        <button type="button" className="ghost-button" onClick={onClose}>{t('actions.back_to_mail')}</button>
      </header>

      {disabled ? (
        <div className="files-state">
          <Icon name="cloud" size={28} />
          <p>{t('files.disabled')}</p>
          <button type="button" className="primary-button" onClick={onOpenPlugins}>{t('files.open_plugins')}</button>
        </div>
      ) : (
        <>
          <div className="files-toolbar">
            <nav className="files-breadcrumbs" aria-label={t('files.path')}>
              <button type="button" className={folderId === 0 ? 'is-current' : ''} onClick={() => openFolder(0)}>
                {t('files.root')}
              </button>
              {(data?.path ?? []).map((folder) => (
                <span key={folder.id} className="files-crumb">
                  <span aria-hidden="true">/</span>
                  <button type="button" className={folder.id === folderId ? 'is-current' : ''} onClick={() => openFolder(folder.id)}>
                    {folder.name}
                  </button>
                </span>
              ))}
            </nav>
            <div className="files-actions">
              <input
                ref={uploadRef}
                className="files-upload-input"
                type="file"
                multiple
                aria-label={t('files.upload')}
                onChange={(event) => void uploadFiles(event.target.files)}
              />
              <button type="button" className="primary-button files-upload-button" disabled={uploading} onClick={() => uploadRef.current?.click()}>
                <Icon name="download" size={15} />
                {uploading ? t('files.uploading') : t('files.upload')}
              </button>
              <button type="button" className="ghost-button" onClick={() => { setNewFolderOpen(true); setNewFolderName(''); requestAnimationFrame(() => folderInputRef.current?.focus()) }}>
                <Icon name="folder" size={15} />
                {t('files.new_folder')}
              </button>
            </div>
          </div>

          {usage ? (
            <div className="files-usage">
              <div className="files-usage-text">
                <span>{t('files.usage', { used: formatBytes(usage.used), quota: formatBytes(usage.quota) })}</span>
                <span className="files-usage-limit">{t('files.max_file', { size: formatBytes(usage.max_file) })}</span>
              </div>
              <div className="files-usage-bar" aria-hidden="true"><span style={{ width: usedPercent + '%' }} /></div>
            </div>
          ) : null}

          {newFolderOpen ? (
            <form className="files-inline-form" onSubmit={(event) => void createFolder(event)}>
              <input
                ref={folderInputRef}
                value={newFolderName}
                onChange={(event) => setNewFolderName(event.target.value)}
                placeholder={t('files.folder_name')}
                aria-label={t('files.folder_name')}
                maxLength={200}
              />
              <button type="submit" className="primary-button" disabled={busy || !newFolderName.trim()}>{t('files.create')}</button>
              <button type="button" className="ghost-button" onClick={() => setNewFolderOpen(false)}>{t('actions.cancel')}</button>
            </form>
          ) : null}

          {error ? (
            <div className="files-error" role="alert">
              <span>{error}</span>
              <button type="button" className="ghost-button" onClick={() => setError('')}>{t('actions.close')}</button>
            </div>
          ) : null}

          {loading && !data ? (
            <div className="files-state"><p>{t('common.loading')}</p></div>
          ) : data ? (
            <div className="files-body">
              {data.folders.length === 0 && data.files.length === 0 ? (
                <div className="files-state">
                  <Icon name="cloud" size={28} />
                  <p>{t('files.empty')}</p>
                </div>
              ) : null}
              {data.folders.length > 0 ? (
                <ul className="files-list">
                  {data.folders.map((folder) => (
                    <li className="files-row files-folder-row" key={'d' + folder.id}>
                      <button type="button" className="files-open" onClick={() => openFolder(folder.id)}>
                        <span className="files-icon"><Icon name="folder" size={18} /></span>
                        <span className="files-name">{folder.name}</span>
                      </button>
                      <span className="files-meta">{dateText(folder.created_at ?? '')}</span>
                      {rename && rename.kind === 'folder' && rename.id === folder.id ? (
                        <form className="files-rename-form" onSubmit={(event) => void saveRename(event)}>
                          <input
                            autoFocus
                            value={rename.name}
                            onChange={(event) => setRename({ ...rename, name: event.target.value })}
                            aria-label={t('files.rename')}
                            maxLength={200}
                          />
                          <button type="submit" className="primary-button" disabled={busy || !rename.name.trim()}>{t('actions.save')}</button>
                          <button type="button" className="ghost-button" onClick={() => setRename(null)}>{t('actions.cancel')}</button>
                        </form>
                      ) : (
                        <span className="files-row-actions">
                          <button type="button" className="icon-button" title={t('files.rename')} aria-label={t('files.rename')} onClick={() => setRename({ kind: 'folder', id: folder.id, name: folder.name })}>
                            <Icon name="edit" size={15} />
                          </button>
                          <button type="button" className="icon-button" title={t('files.delete')} aria-label={t('files.delete')} onClick={() => void deleteFolder(folder)}>
                            <Icon name="trash" size={15} />
                          </button>
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
              ) : null}
              {data.files.length > 0 ? (
                <ul className="files-list">
                  {data.files.map((file) => (
                    <li className="files-row files-file-row" key={'f' + file.id}>
                      <span className="files-open is-file">
                        <span className="files-icon"><Icon name="file" size={18} /></span>
                        <span className="files-name" title={file.name}>{file.name}</span>
                      </span>
                      <span className="files-meta files-size">{formatBytes(file.size)}</span>
                      <span className="files-meta files-date">{dateText(file.created_at)}</span>
                      {rename && rename.kind === 'file' && rename.id === file.id ? (
                        <form className="files-rename-form" onSubmit={(event) => void saveRename(event)}>
                          <input
                            autoFocus
                            value={rename.name}
                            onChange={(event) => setRename({ ...rename, name: event.target.value })}
                            aria-label={t('files.rename')}
                            maxLength={200}
                          />
                          <button type="submit" className="primary-button" disabled={busy || !rename.name.trim()}>{t('actions.save')}</button>
                          <button type="button" className="ghost-button" onClick={() => setRename(null)}>{t('actions.cancel')}</button>
                        </form>
                      ) : (
                        <span className="files-row-actions">
                          <a className="icon-button" href={api.filesDownloadURL(file.id)} download={file.name} title={t('files.download')} aria-label={t('files.download')}>
                            <Icon name="download" size={15} />
                          </a>
                          <button type="button" className="icon-button" title={t('files.rename')} aria-label={t('files.rename')} onClick={() => setRename({ kind: 'file', id: file.id, name: file.name })}>
                            <Icon name="edit" size={15} />
                          </button>
                          <button type="button" className="icon-button" title={t('files.delete')} aria-label={t('files.delete')} onClick={() => void deleteFile(file)}>
                            <Icon name="trash" size={15} />
                          </button>
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
              ) : null}
            </div>
          ) : null}
        </>
      )}
    </div>
  )
}

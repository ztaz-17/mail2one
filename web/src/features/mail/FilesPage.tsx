import { useCallback, useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { ApiError, api, type FilesFile, type FilesFolder, type FilesList } from '../../lib/api'
import { useI18n } from '../../i18n'

interface FilesPageProps {
  active: boolean
  onClose: () => void
  onOpenPlugins: () => void
  onMessage: (message: string) => void
}

const UPLOAD_MARKER = 'm2o.cloud.upload'

function formatBytes(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0) + ' KB'
  if (bytes < 1024 * 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
  return (bytes / (1024 * 1024 * 1024)).toFixed(2) + ' GB'
}

interface UploadTask {
  name: string
  index: number
  count: number
  loaded: number
  total: number
  percent: number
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
export function FilesPage({ active, onClose, onOpenPlugins, onMessage }: FilesPageProps) {
  const { t, locale } = useI18n()
  const [folderId, setFolderId] = useState(0)
  const [data, setData] = useState<FilesList | null>(null)
  const [loading, setLoading] = useState(true)
  const [disabled, setDisabled] = useState(false)
  const [error, setError] = useState('')
  const [uploading, setUploading] = useState(false)
  const [newFolderOpen, setNewFolderOpen] = useState(false)
  const [newFolderName, setNewFolderName] = useState('')
  const [rename, setRename] = useState<{ kind: 'file' | 'folder'; id: number; name: string; retention?: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [uploadTask, setUploadTask] = useState<UploadTask | null>(null)
  const [dragActive, setDragActive] = useState(false)
  const [retention, setRetention] = useState(30)
  const [retentionSaving, setRetentionSaving] = useState(false)
  const [trashView, setTrashView] = useState(false)
  const [trashFiles, setTrashFiles] = useState<FilesFile[]>([])
  const [trashQuarantine, setTrashQuarantine] = useState(30)
  const [trashLoading, setTrashLoading] = useState(false)
  const dragDepth = useRef(0)
  const uploadAbort = useRef<AbortController | null>(null)
  const uploadRef = useRef<HTMLInputElement>(null)
  const folderInputRef = useRef<HTMLInputElement>(null)
  const wasActive = useRef(active)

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

  const loadTrash = useCallback(async () => {
    setTrashLoading(true)
    setError('')
    setDisabled(false)
    try {
      const result = await api.filesTrash()
      setTrashFiles(result.files)
      setTrashQuarantine(result.quarantine_days)
      setTrashView(true)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'files.disabled') {
        setDisabled(true)
      } else {
        setError(errorText(err, t('common.error')))
      }
    } finally {
      setTrashLoading(false)
    }
  }, [t])

  useEffect(() => {
    void load(0)
    api.filesSettings().then((result) => setRetention(result.retention_days)).catch(() => undefined)
  }, [load])

  // Вернулись в облако из другой вкладки приложения: обновляем список, но
  // не сбрасываем состояние загрузки (FilesPage всё это время остаётся смонтирован).
  useEffect(() => {
    if (active && !wasActive.current) {
      if (trashView) void loadTrash()
      else void load(folderId)
    }
    wasActive.current = active
  }, [active, folderId, load, trashView, loadTrash])

  // Если вкладку браузера всё-таки перезагрузили/выгрузили посреди загрузки,
  // говорим об этом прямо, а не оставляем пользователя с пустым экраном.
  useEffect(() => {
    try {
      const raw = sessionStorage.getItem(UPLOAD_MARKER)
      if (!raw) return
      sessionStorage.removeItem(UPLOAD_MARKER)
      const saved = JSON.parse(raw) as { names?: string[]; at?: number }
      if (Array.isArray(saved.names) && saved.names.length > 0 && saved.at && Date.now() - saved.at < 2 * 60 * 60 * 1000) {
        setError(t('files.upload_interrupted', { names: saved.names.join(', ') }))
      }
    } catch {
      // sessionStorage может быть недоступен
    }
  }, [t])

  useEffect(() => {
    if (!uploading) return
    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [uploading])

  const reload = useCallback(() => load(folderId), [load, folderId])

  const openFolder = (id: number) => {
    if (uploading) return
    setRename(null)
    setNewFolderOpen(false)
    setTrashView(false)
    void load(id)
  }

  const openTrash = () => {
    if (uploading) return
    setRename(null)
    setNewFolderOpen(false)
    void loadTrash()
  }

  const saveRetention = async (days: number) => {
    if (retentionSaving) return
    setRetentionSaving(true)
    setError('')
    try {
      const result = await api.saveFilesSettings(days)
      setRetention(result.retention_days)
      if (result.removed > 0) onMessage(t('files.retention_removed', { count: result.removed }))
      const purged = result.purged ?? 0
      if (purged > 0) onMessage(t('files.retention_purged', { count: purged }))
      await reload()
    } catch (err) {
      setError(errorText(err, t('common.error')))
    } finally {
      setRetentionSaving(false)
    }
  }

  const uploadFiles = async (files: FileList | File[] | null) => {
    if (!files || files.length === 0 || uploading || trashView) return
    const list = Array.from(files)
    const totalBytes = list.reduce((sum, file) => sum + file.size, 0)
    setUploading(true)
    setError('')
    try {
      sessionStorage.setItem(UPLOAD_MARKER, JSON.stringify({ names: list.map((file) => file.name), at: Date.now() }))
    } catch {
      // без sessionStorage просто не будет предупреждения после перезагрузки
    }
    const controller = new AbortController()
    uploadAbort.current = controller
    let done = 0
    let completedBytes = 0
    let firstError = ''
    let cancelled = false
    const report = (file: File, index: number, fileLoaded: number) => {
      const loaded = Math.min(file.size, Math.max(0, fileLoaded))
      const overall = Math.min(totalBytes, completedBytes + loaded)
      const percent = totalBytes > 0 ? Math.min(100, Math.round((overall / totalBytes) * 100)) : 100
      setUploadTask({ name: file.name, index, count: list.length, loaded: overall, total: totalBytes, percent })
    }
    for (let index = 0; index < list.length; index += 1) {
      const file = list[index]
      report(file, index + 1, 0)
      let lastAt = 0
      try {
        await api.filesUpload(folderId, file, (loaded) => {
          const now = performance.now()
          // XHR шлёт события очень часто; обновляем прогресс не чаще ~12 раз в секунду.
          if (loaded < file.size && now - lastAt < 80) return
          lastAt = now
          report(file, index + 1, loaded)
        }, controller.signal)
        completedBytes += file.size
        done += 1
        report(file, index + 1, file.size)
      } catch (err) {
        if (err instanceof ApiError && err.code === 'files.cancelled') {
          cancelled = true
          break
        }
        if (!firstError) firstError = errorText(err, t('common.error'))
      }
    }
    uploadAbort.current = null
    if (uploadRef.current) uploadRef.current.value = ''
    try {
      sessionStorage.removeItem(UPLOAD_MARKER)
    } catch {
      // ignore
    }
    setUploading(false)
    setUploadTask(null)
    await reload()
    if (firstError) setError(firstError)
    if (done > 0) onMessage(t('files.uploaded', { count: done }))
    if (cancelled) onMessage(t('files.upload_cancelled'))
  }

  const cancelUpload = () => {
    uploadAbort.current?.abort()
  }

  const hasDraggedFiles = (event: React.DragEvent) => {
    return Array.from(event.dataTransfer?.types ?? []).includes('Files')
  }

  const handleDragEnter = (event: React.DragEvent) => {
    if (!hasDraggedFiles(event) || uploading || trashView) return
    event.preventDefault()
    dragDepth.current += 1
    setDragActive(true)
  }

  const handleDragOver = (event: React.DragEvent) => {
    if (!hasDraggedFiles(event) || uploading || trashView) return
    event.preventDefault()
    event.dataTransfer.dropEffect = 'copy'
  }

  const handleDragLeave = (event: React.DragEvent) => {
    if (!hasDraggedFiles(event)) return
    event.preventDefault()
    dragDepth.current = Math.max(0, dragDepth.current - 1)
    if (dragDepth.current === 0) setDragActive(false)
  }

  const handleDrop = (event: React.DragEvent) => {
    if (!hasDraggedFiles(event)) return
    event.preventDefault()
    dragDepth.current = 0
    setDragActive(false)
    if (uploading || trashView) return
    const dropped = event.dataTransfer.files
    if (dropped && dropped.length > 0) void uploadFiles(dropped)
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
      else await api.filesRename(rename.id, name, rename.retention === undefined ? undefined : Number(rename.retention))
      setRename(null)
      await reload()
    } catch (err) {
      setError(errorText(err, t('common.error')))
    } finally {
      setBusy(false)
    }
  }

  const deleteFile = async (file: FilesFile) => {
    if (!window.confirm(t('files.trash_file_confirm', { name: file.name }))) return
    try {
      const result = await api.filesDelete(file.id)
      await reload()
      onMessage(result.trashed === false ? t('files.purged') : t('files.moved_to_trash'))
    } catch (err) {
      setError(errorText(err, t('common.error')))
    }
  }

  const restoreFile = async (file: FilesFile) => {
    try {
      await api.filesRestore(file.id)
      await loadTrash()
      onMessage(t('files.restored'))
    } catch (err) {
      setError(errorText(err, t('common.error')))
    }
  }

  const purgeFile = async (file: FilesFile) => {
    if (!window.confirm(t('files.purge_file_confirm', { name: file.name }))) return
    try {
      await api.filesDelete(file.id)
      await loadTrash()
      onMessage(t('files.purged'))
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

  const effectiveRetention = (file: FilesFile) => {
    if (file.retention_days !== undefined && file.retention_days >= 0) return file.retention_days
    return retention
  }

  const deleteAtText = (file: FilesFile) => {
    const days = effectiveRetention(file)
    if (days <= 0) return t('files.never_deleted')
    const created = new Date(file.created_at)
    if (Number.isNaN(created.getTime())) return ''
    created.setDate(created.getDate() + days)
    return dateText(created.toISOString())
  }

  const usage = data?.usage
  const usedPercent = usage && usage.quota > 0 ? Math.min(100, Math.round((usage.used / usage.quota) * 100)) : 0

  return (
    <div
      className={'files-page' + (dragActive ? ' is-dragging' : '')}
      onDragEnter={handleDragEnter}
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
    >
      {dragActive ? (
        <div className="files-dropzone" role="status">
          <Icon name="download" size={30} />
          <span>{t('files.upload_drop')}</span>
        </div>
      ) : null}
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
              <button type="button" className={!trashView && folderId === 0 ? 'is-current' : ''} onClick={() => openFolder(0)}>
                {t('files.root')}
              </button>
              {trashView ? (
                <span className="files-crumb">
                  <span aria-hidden="true">/</span>
                  <button type="button" className="is-current">{t('files.trash')}</button>
                </span>
              ) : (data?.path ?? []).map((folder) => (
                <span key={folder.id} className="files-crumb">
                  <span aria-hidden="true">/</span>
                  <button type="button" className={folder.id === folderId ? 'is-current' : ''} onClick={() => openFolder(folder.id)}>
                    {folder.name}
                  </button>
                </span>
              ))}
            </nav>
            <div className="files-actions">
              {trashView ? (
                <button type="button" className="ghost-button" onClick={() => openFolder(0)}>
                  <Icon name="folder" size={15} />
                  {t('files.back_to_files')}
                </button>
              ) : (
                <>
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
                  <button type="button" className="ghost-button" onClick={openTrash}>
                    <Icon name="trash" size={15} />
                    {t('files.trash')}
                  </button>
                </>
              )}
            </div>
          </div>

          {!trashView && usage ? (
            <div className="files-usage">
              <div className="files-usage-text">
                <span>{t('files.usage', { used: formatBytes(usage.used), quota: formatBytes(usage.quota) })}</span>
                <span className="files-usage-limit">{t('files.max_file', { size: formatBytes(usage.max_file) })}</span>
              </div>
              <div className="files-usage-bar" aria-hidden="true"><span style={{ width: usedPercent + '%' }} /></div>
            </div>
          ) : null}

          {!trashView ? (
          <div className="files-retention">
            <label className="files-retention-label" htmlFor="files-retention-select">{t('files.retention_label')}</label>
            <select
              id="files-retention-select"
              value={retention}
              disabled={retentionSaving}
              onChange={(event) => void saveRetention(Number(event.target.value))}
            >
              {[30, 90, 180, 360].map((days) => (
                <option key={days} value={days}>{t('files.retention_days', { days })}</option>
              ))}
              <option value={0}>{t('files.retention_never')}</option>
            </select>
          </div>
          ) : null}
          {!trashView ? <p className="files-retention-hint">{t('files.retention_hint')}</p> : null}

          {trashView ? (
            <p className="files-trash-hint">{t('files.trash_hint', { days: trashQuarantine })}</p>
          ) : (
            <p className="files-drop-hint">{t('files.upload_drop_hint')}</p>
          )}

          {uploadTask ? (
            <div className="files-upload-progress" role="status" aria-live="polite">
              <div className="files-upload-progress-head">
                <span className="files-upload-progress-name">
                  {uploadTask.count > 1
                    ? t('files.uploading_file_of', { index: uploadTask.index, count: uploadTask.count, name: uploadTask.name })
                    : t('files.uploading_file', { name: uploadTask.name })}
                </span>
                <span className="files-upload-progress-meta">
                  {formatBytes(uploadTask.loaded)} / {formatBytes(uploadTask.total)} · {uploadTask.percent}%
                </span>
                <button type="button" className="ghost-button files-upload-cancel" onClick={cancelUpload}>
                  {t('actions.cancel')}
                </button>
              </div>
              <div
                className="files-upload-progress-bar"
                role="progressbar"
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={uploadTask.percent}
              >
                <span style={{ width: uploadTask.percent + '%' }} />
              </div>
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

          {trashView ? (
            <div className="files-body">
              {trashLoading ? (
                <div className="files-state"><p>{t('common.loading')}</p></div>
              ) : trashFiles.length === 0 ? (
                <div className="files-state">
                  <Icon name="trash" size={28} />
                  <p>{t('files.trash_empty')}</p>
                </div>
              ) : (
                <>
                  <div className="files-table-head files-trash-head" aria-hidden="true">
                    <span className="files-th-name">{t('files.column_name')}</span>
                    <span className="files-th-size">{t('files.column_size')}</span>
                    <span className="files-th-date">{t('files.column_deleted')}</span>
                    <span className="files-th-delete">{t('files.column_delete_after')}</span>
                    <span className="files-th-actions" />
                  </div>
                  <ul className="files-list">
                    {trashFiles.map((file) => (
                      <li className="files-row files-file-row files-trash-row" key={'t' + file.id}>
                        <span className="files-open is-file">
                          <span className="files-icon"><Icon name="file" size={18} /></span>
                          <span className="files-name" title={file.name}>{file.name}</span>
                        </span>
                        <span className="files-meta files-size">{formatBytes(file.size)}</span>
                        <span className="files-meta files-date">{dateText(file.deleted_at ?? '')}</span>
                        <span className="files-meta files-delete-at">{dateText(file.delete_after ?? '')}</span>
                        <span className="files-row-actions">
                          <button type="button" className="ghost-button files-restore" onClick={() => void restoreFile(file)}>
                            {t('files.restore')}
                          </button>
                          <button type="button" className="icon-button files-purge" title={t('files.delete_forever')} aria-label={t('files.delete_forever')} onClick={() => void purgeFile(file)}>
                            <Icon name="trash" size={15} />
                          </button>
                        </span>
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </div>
          ) : loading && !data ? (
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
                <div className="files-table-head" aria-hidden="true">
                  <span className="files-th-name">{t('files.column_name')}</span>
                  <span className="files-th-size">{t('files.column_size')}</span>
                  <span className="files-th-date">{t('files.column_created')}</span>
                  <span className="files-th-delete">{t('files.column_delete_at')}</span>
                  <span className="files-th-actions" />
                </div>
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
                      <span className="files-meta files-delete-at" title={t('files.column_delete_at')}>{deleteAtText(file)}</span>
                      {rename && rename.kind === 'file' && rename.id === file.id ? (
                        <form className="files-rename-form" onSubmit={(event) => void saveRename(event)}>
                          <input
                            autoFocus
                            value={rename.name}
                            onChange={(event) => setRename({ ...rename, name: event.target.value })}
                            aria-label={t('files.rename')}
                            maxLength={200}
                          />
                          <select
                            value={rename.retention ?? '-1'}
                            onChange={(event) => setRename({ ...rename, retention: event.target.value })}
                            aria-label={t('files.retention_label')}
                          >
                            <option value="-1">{t('files.retention_inherit')}</option>
                            {[30, 90, 180, 360].map((days) => (
                              <option key={days} value={String(days)}>{t('files.retention_days', { days })}</option>
                            ))}
                            <option value="0">{t('files.retention_never')}</option>
                          </select>
                          <button type="submit" className="primary-button" disabled={busy || !rename.name.trim()}>{t('actions.save')}</button>
                          <button type="button" className="ghost-button" onClick={() => setRename(null)}>{t('actions.cancel')}</button>
                        </form>
                      ) : (
                        <span className="files-row-actions">
                          <a className="icon-button" href={api.filesDownloadURL(file.id)} download={file.name} title={t('files.download')} aria-label={t('files.download')}>
                            <Icon name="download" size={15} />
                          </a>
                          <button type="button" className="icon-button" title={t('files.edit')} aria-label={t('files.edit')} onClick={() => setRename({ kind: 'file', id: file.id, name: file.name, retention: String(file.retention_days ?? -1) })}>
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

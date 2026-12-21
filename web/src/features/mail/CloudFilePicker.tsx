import { useCallback, useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { ApiError, api, type CloudAttachment, type FilesFile, type FilesList } from '../../lib/api'
import { useI18n } from '../../i18n'

interface CloudFilePickerProps {
  onClose: () => void
  onPick: (links: CloudAttachment[]) => void
}

function sizeText(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB'
  if (bytes < 1024 * 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
  return (bytes / (1024 * 1024 * 1024)).toFixed(2) + ' GB'
}

/** Модальное окно выбора файлов из облака для вставки ссылкой в письмо. */
export function CloudFilePicker({ onClose, onPick }: CloudFilePickerProps) {
  const { t, locale } = useI18n()
  const [folderId, setFolderId] = useState(0)
  const [data, setData] = useState<FilesList | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [selected, setSelected] = useState<FilesFile[]>([])
  const [busy, setBusy] = useState(false)

  const load = useCallback(async (id: number) => {
    setLoading(true)
    setError('')
    try {
      const result = await api.filesList(id)
      setData(result)
      setFolderId(id)
      setSelected([])
    } catch (err) {
      if (err instanceof ApiError && err.message) setError(err.message)
      else setError(t('common.error'))
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void load(0)
  }, [load])

  const toggle = (file: FilesFile) => {
    setSelected((current) => current.some((item) => item.id === file.id)
      ? current.filter((item) => item.id !== file.id)
      : [...current, file])
  }

  const insert = async () => {
    if (busy || selected.length === 0) return
    setBusy(true)
    setError('')
    try {
      const links: CloudAttachment[] = []
      for (const file of selected) {
        links.push(await api.filesCreateLink(file.id))
      }
      onPick(links)
      onClose()
    } catch (err) {
      if (err instanceof ApiError && err.message) setError(err.message)
      else setError(t('common.error'))
    } finally {
      setBusy(false)
    }
  }

  const dateText = (raw: string) => {
    const date = new Date(raw)
    if (Number.isNaN(date.getTime())) return ''
    return date.toLocaleDateString(locale, { day: 'numeric', month: 'short', year: 'numeric' })
  }

  return (
    <div className="cloud-picker-backdrop" role="presentation" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose() }}>
      <div className="cloud-picker" role="dialog" aria-modal="true" aria-label={t('compose.cloud_picker_title')}>
        <header className="cloud-picker-head">
          <div>
            <h3>{t('compose.cloud_picker_title')}</h3>
            <p>{t('compose.cloud_picker_hint')}</p>
          </div>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>
        <nav className="files-breadcrumbs cloud-picker-crumbs" aria-label={t('files.path')}>
          <button type="button" className={folderId === 0 ? 'is-current' : ''} onClick={() => void load(0)}>
            {t('files.root')}
          </button>
          {(data?.path ?? []).map((folder) => (
            <span key={folder.id} className="files-crumb">
              <span aria-hidden="true">/</span>
              <button type="button" className={folder.id === folderId ? 'is-current' : ''} onClick={() => void load(folder.id)}>
                {folder.name}
              </button>
            </span>
          ))}
        </nav>
        <div className="cloud-picker-body">
          {loading ? (
            <p className="cloud-picker-empty">{t('common.loading')}</p>
          ) : data?.folders.length === 0 && data?.files.length === 0 ? (
            <p className="cloud-picker-empty">{t('compose.cloud_picker_empty')}</p>
          ) : (
            <ul className="cloud-picker-list">
              {(data?.folders ?? []).map((folder) => (
                <li key={'d' + folder.id}>
                  <button type="button" className="cloud-picker-row is-folder" onClick={() => void load(folder.id)}>
                    <Icon name="folder" size={17} />
                    <span className="cloud-picker-name">{folder.name}</span>
                    <span className="cloud-picker-meta">{dateText(folder.created_at ?? '')}</span>
                  </button>
                </li>
              ))}
              {(data?.files ?? []).map((file) => {
                const checked = selected.some((item) => item.id === file.id)
                return (
                  <li key={'f' + file.id}>
                    <button type="button" className={'cloud-picker-row' + (checked ? ' is-selected' : '')} onClick={() => toggle(file)} aria-pressed={checked}>
                      <span className="cloud-picker-check">{checked ? '✓' : ''}</span>
                      <Icon name="file" size={17} />
                      <span className="cloud-picker-name">{file.name}</span>
                      <span className="cloud-picker-meta">{sizeText(file.size)}</span>
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
        </div>
        {error ? <p className="dialog-error" role="alert">{error}</p> : null}
        <footer className="cloud-picker-foot">
          <button type="button" className="ghost-button" onClick={onClose}>{t('actions.cancel')}</button>
          <button type="button" className="primary-button" disabled={busy || selected.length === 0} onClick={() => void insert()}>
            {selected.length > 0 ? t('compose.cloud_picker_insert', { count: selected.length }) : t('compose.cloud_picker_insert_empty')}
          </button>
        </footer>
      </div>
    </div>
  )
}

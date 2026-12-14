import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { api } from '../../lib/api'
import type { JournalEntry } from '../../lib/api'
import { formatFullDate } from '../../lib/format'

const KINDS = ['', 'auth', 'sync', 'action', 'rule', 'send', 'system']

interface JournalDialogProps {
  onClose: () => void
}

/** Журнал: вход, синхронизация, отправка, системные события. */
export function JournalDialog({ onClose }: JournalDialogProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const [kind, setKind] = useState('')
  const [entries, setEntries] = useState<JournalEntry[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let alive = true
    setLoading(true)
    api
      .journal(200, kind)
      .then((data) => {
        if (alive) setEntries(data.entries)
      })
      .catch(() => {
        if (alive) setError(t('common.error'))
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [kind, t])

  const kindLabel = (value: string): string => {
    if (value === '') return t('journal.all')
    const key = 'journal.kind.' + value
    const label = t(key)
    return label === key ? value : label
  }

  if (templates.journal) {
    const data = {
      kinds: KINDS.map((item) => ({ value: item, label: kindLabel(item), active: kind === item })),
      entries: entries.map((entry) => ({
        id: entry.id,
        kindClass: 'journal-kind journal-kind-' + entry.kind,
        kindLabel: kindLabel(entry.kind),
        time: formatFullDate(entry.at, locale),
        message: entry.message,
        detail: entry.detail
      })),
      loading,
      error,
      empty: !loading && entries.length === 0,
      exportURL: api.journalExportURL(kind)
    }
    return (
      <ThemeTemplate
        html={templates.journal}
        t={t}
        data={data}
        actions={{
          close: () => onClose(),
          selectKind: (_event, value) => setKind(value)
        }}
      />
    )
  }

  return (
    <div className="dialog-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose()
    }}>
      <div className="dialog journal-dialog">
        <header className="dialog-head">
          <h2>{t('journal.title')}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>

        <a className="ghost-button journal-export" href={api.journalExportURL(kind)}>{t('journal.export')}</a>
        <div className="journal-filter segmented" role="group" aria-label={t('journal.title')}>
          {KINDS.map((item) => (
            <button
              key={item || 'all'}
              type="button"
              className={'mode-button' + (kind === item ? ' is-active' : '')}
              onClick={() => setKind(item)}
            >
              {kindLabel(item)}
            </button>
          ))}
        </div>

        {loading ? <p className="dialog-hint">{t('common.loading')}</p> : null}
        {error ? <p className="dialog-error">{error}</p> : null}
        {!loading && entries.length === 0 ? <p className="dialog-hint">{t('journal.empty')}</p> : null}

        <ul className="journal-list">
          {entries.map((entry) => (
            <li className="journal-entry" key={entry.id}>
              <div className="journal-entry-top">
                <span className={'journal-kind journal-kind-' + entry.kind}>{kindLabel(entry.kind)}</span>
                <time>{formatFullDate(entry.at, locale)}</time>
              </div>
              <div className="journal-message">{entry.message}</div>
              {entry.detail ? <div className="journal-detail">{entry.detail}</div> : null}
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}

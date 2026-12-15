import { useEffect, useState } from 'react'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { api } from '../../lib/api'
import type { JournalEntry } from '../../lib/api'
import { formatFullDate } from '../../lib/format'

const KINDS = ['', 'auth', 'sync', 'action', 'rule', 'send', 'system']

interface JournalPageProps {
  onClose: () => void
  onMessage?: (message: string) => void
}

/** Журнал — полноэкранная страница, как настройки: вход, синхронизация, отправка. */
export function JournalPage({ onClose, onMessage }: JournalPageProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const [kind, setKind] = useState('')
  const [entries, setEntries] = useState<JournalEntry[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [clearing, setClearing] = useState(false)

  useEffect(() => {
    let alive = true
    setLoading(true)
    setError('')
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

  const clearJournal = async () => {
    if (clearing || loading || entries.length === 0) return
    if (!window.confirm(t('journal.clear_confirm'))) return
    setClearing(true)
    try {
      await api.clearJournal()
      setEntries([])
      setError('')
      onMessage?.(t('journal.cleared'))
    } catch {
      setError(t('common.error'))
    } finally {
      setClearing(false)
    }
  }

  const kindLabel = (value: string): string => {
    if (value === '') return t('journal.all')
    const key = 'journal.kind.' + value
    const label = t(key)
    return label === key ? value : label
  }

  if (templates.journal) {
    const data = {
      subtitle: t('journal.subtitle'),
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
      clearing,
      clearDisabled: clearing || loading || entries.length === 0,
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
          selectKind: (_event, value) => setKind(value),
          clear: () => void clearJournal()
        }}
      />
    )
  }

  return (
    <div className="settings-page journal-page">
      <header className="settings-page-head">
        <div className="settings-page-top">
          <div className="settings-page-titles">
            <h1>{t('journal.title')}</h1>
            <p>{t('journal.subtitle')}</p>
          </div>
          <button type="button" className="ghost-button settings-back" onClick={onClose}>{t('actions.back_to_mail')}</button>
        </div>
        <nav className="settings-tabs journal-tabs" role="tablist" aria-label={t('journal.title')}>
          {KINDS.map((item) => (
            <button
              key={item || 'all'}
              type="button"
              role="tab"
              aria-selected={kind === item}
              className={kind === item ? 'is-active' : ''}
              onClick={() => setKind(item)}
            >
              {kindLabel(item)}
            </button>
          ))}
        </nav>
      </header>
      <div className="settings-page-scroll">
        <div className="settings-content journal-content">
          <div className="journal-toolbar">
            <button
              type="button"
              className="ghost-button journal-clear"
              disabled={clearing || loading || entries.length === 0}
              onClick={() => void clearJournal()}
            >
              {t('journal.clear')}
            </button>
            <a className="ghost-button journal-export" href={api.journalExportURL(kind)}>{t('journal.export')}</a>
          </div>
          {loading ? <p className="dialog-hint">{t('common.loading')}</p> : null}
          {error ? <p className="dialog-error">{error}</p> : null}
          {!loading && !error && entries.length === 0 ? <p className="dialog-hint">{t('journal.empty')}</p> : null}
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
    </div>
  )
}

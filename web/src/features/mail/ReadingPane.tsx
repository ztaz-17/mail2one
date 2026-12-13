import { useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { absoluteURL } from '../../lib/api'
import type { Label, MessageFull } from '../../lib/api'
import { formatFullDate } from '../../lib/format'
import { HtmlBody } from './HtmlBody'

type Mode = 'html' | 'text' | 'headers'

interface ReadingPaneProps {
  message: MessageFull | null
  loading: boolean
  labels: Label[]
  onBack: () => void
  onToggleSeen: (seen: boolean) => void
  onToggleFlagged: (flagged: boolean) => void
  onSetLabels: (add: number[], remove: number[]) => void
}

/** Панель чтения: тема, отправитель, режимы, метки, вложения. */
export function ReadingPane({
  message,
  loading,
  labels,
  onBack,
  onToggleSeen,
  onToggleFlagged,
  onSetLabels
}: ReadingPaneProps) {
  const { t, locale } = useI18n()
  const [mode, setMode] = useState<Mode>('html')
  const pickerRef = useRef<HTMLDetailsElement>(null)

  useEffect(() => {
    setMode('html')
  }, [message?.id])

  if (loading) {
    return (
      <section className="reading-pane">
        <div className="reading-empty">{t('read.loading')}</div>
      </section>
    )
  }
  if (!message) {
    return (
      <section className="reading-pane">
        <div className="reading-empty">
          <span className="mail-empty-icon" aria-hidden="true">
            <Icon name="mail" size={24} />
          </span>
          <p className="mail-empty-title">{t('read.empty.title')}</p>
          <p className="mail-empty-hint">{t('read.empty.hint')}</p>
        </div>
      </section>
    )
  }

  const attached = new Set(message.labels.map((label) => label.id))
  const from = message.from_name ? `${message.from_name} <${message.from_addr}>` : message.from_addr

  return (
    <section className="reading-pane">
      <button type="button" className="reading-back" onClick={onBack}>
        {t('read.back')}
      </button>
      <header className="reading-head">
        <h1 className="reading-subject">{message.subject || t('list.no_subject')}</h1>
        <dl className="reading-meta">
          <div>
            <dt>From</dt>
            <dd>{from}</dd>
          </div>
          {message.to ? (
            <div>
              <dt>To</dt>
              <dd>{message.to}</dd>
            </div>
          ) : null}
          <div>
            <dt>{formatFullDate(message.date, locale)}</dt>
          </div>
        </dl>
        <div className="reading-toolbar">
          <div className="segmented" role="group" aria-label={t('read.mode.html')}>
            {(['html', 'text', 'headers'] as Mode[]).map((item) => (
              <button
                key={item}
                type="button"
                className={'mode-button' + (mode === item ? ' is-active' : '')}
                aria-pressed={mode === item}
                onClick={() => setMode(item)}
              >
                {t('read.mode.' + item)}
              </button>
            ))}
          </div>

          <button
            type="button"
            className={'icon-button' + (message.flagged ? ' is-starred' : '')}
            title={message.flagged ? t('actions.unstar') : t('actions.star')}
            aria-label={message.flagged ? t('actions.unstar') : t('actions.star')}
            aria-pressed={message.flagged}
            onClick={() => onToggleFlagged(!message.flagged)}
          >
            <Icon name="star" size={17} filled={message.flagged} />
          </button>
          <button
            type="button"
            className="icon-button"
            title={message.seen ? t('actions.mark_unread') : t('actions.mark_read')}
            aria-label={message.seen ? t('actions.mark_unread') : t('actions.mark_read')}
            onClick={() => onToggleSeen(!message.seen)}
          >
            <Icon name={message.seen ? 'circle' : 'inbox'} size={17} />
          </button>

          <details className="label-picker" ref={pickerRef}>
            <summary className="ghost-button label-picker-toggle">
              <Icon name="folder" size={14} />
              {t('labels.add')}
            </summary>
            <div className="label-picker-list">
              {labels.length === 0 ? <p className="sidebar-hint">{t('labels.empty')}</p> : null}
              {labels.map((label) => {
                const on = attached.has(label.id)
                return (
                  <button
                    key={label.id}
                    type="button"
                    className={'label-picker-item' + (on ? ' is-on' : '')}
                    onClick={() => {
                      if (on) onSetLabels([], [label.id])
                      else onSetLabels([label.id], [])
                      if (pickerRef.current) pickerRef.current.open = false
                    }}
                  >
                    <span className={'label-dot color-' + label.color} aria-hidden="true" />
                    <span>{label.name}</span>
                    {on ? <Icon name="x" size={13} /> : null}
                  </button>
                )
              })}
            </div>
          </details>

          {!message.images_allowed ? <span className="reading-note">{t('read.images_blocked')}</span> : null}
        </div>

        {message.labels.length > 0 ? (
          <div className="reading-labels">
            {message.labels.map((label) => (
              <span className="label-chip" key={label.id}>
                <span className={'label-dot color-' + label.color} aria-hidden="true" />
                {label.name}
                <button
                  type="button"
                  className="label-chip-remove"
                  aria-label={t('labels.remove')}
                  onClick={() => onSetLabels([], [label.id])}
                >
                  <Icon name="x" size={11} />
                </button>
              </span>
            ))}
          </div>
        ) : null}
      </header>

      {message.attachments.length > 0 ? (
        <div className="reading-attachments">
          <span className="reading-attachments-title">{t('read.attachments')}</span>
          <ul>
            {message.attachments.map((attachment) => (
              <li key={attachment.index}>
                <a
                  className="attachment-link"
                  href={absoluteURL(attachment.url)}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <Icon name="paperclip" size={14} />
                  <span>{attachment.filename || attachment.content_type}</span>
                  <Icon name="download" size={14} />
                </a>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <div className="reading-body">
        {mode === 'html' ? (
          message.html ? (
            <HtmlBody html={message.html} />
          ) : (
            <pre className="mail-text">{message.text}</pre>
          )
        ) : null}
        {mode === 'text' ? <pre className="mail-text">{message.text}</pre> : null}
        {mode === 'headers' ? (
          <table className="headers-table">
            <tbody>
              {message.headers.map((header, index) => (
                <tr key={index}>
                  <th scope="row">{header.name}</th>
                  <td>{header.value}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : null}
      </div>
    </section>
  )
}

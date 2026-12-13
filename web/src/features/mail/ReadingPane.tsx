import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { absoluteURL } from '../../lib/api'
import type { MessageFull } from '../../lib/api'
import { formatFullDate } from '../../lib/format'
import { HtmlBody } from './HtmlBody'

type Mode = 'html' | 'text' | 'headers'

interface ReadingPaneProps {
  message: MessageFull | null
  loading: boolean
  onBack: () => void
}

/** Панель чтения: тема, отправитель, режимы HTML/текст/заголовки, вложения. */
export function ReadingPane({ message, loading, onBack }: ReadingPaneProps) {
  const { t, locale } = useI18n()
  const [mode, setMode] = useState<Mode>('html')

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
          {!message.images_allowed ? <span className="reading-note">{t('read.images_blocked')}</span> : null}
        </div>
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

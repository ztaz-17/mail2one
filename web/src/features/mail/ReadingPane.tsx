import { useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { labelDisplayName } from '../../lib/labels'
import { absoluteURL, api } from '../../lib/api'
import type { Draft, Folder, Label, MessageFull } from '../../lib/api'
import { formatFullDate } from '../../lib/format'
import { HtmlBody } from './HtmlBody'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

type Mode = 'html' | 'text' | 'headers'

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

function unsubscribeLinks(message: MessageFull): { url: string; mailto: string } {
  const header = message.headers.find((item) => item.name.toLowerCase() === 'list-unsubscribe')?.value ?? ''
  let url = ''
  let mailto = ''
  for (const match of header.matchAll(/<([^>]+)>/g)) {
    const link = match[1].trim()
    if (/^https?:\/\//i.test(link) && !url) url = link
    else if (/^mailto:/i.test(link) && !mailto) mailto = link.replace(/^mailto:/i, '')
  }
  return { url, mailto }
}

function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  return parts.slice(0, 2).map((part) => part[0] ?? '').join('').toUpperCase()
}

function folderLabel(folder: Folder, t: (key: string) => string): string {
  const key = 'folder.' + folder.role
  const label = t(key)
  return label === key ? folder.name : label
}

interface ReadingPaneProps {
  message: MessageFull | null
  loading: boolean
  labels: Label[]
  folders: Folder[]
  onBack: () => void
  onToggleSeen: (seen: boolean) => void
  onToggleFlagged: (flagged: boolean) => void
  onSetLabels: (add: number[], remove: number[]) => void
  onMove: (folderId: number) => void
  onDelete: (permanent: boolean) => void
  onReply: (message: MessageFull) => void
  onReplyAll: (message: MessageFull) => void
  onForward: (message: MessageFull) => void
  onUnsubscribe: (message: MessageFull, url: string, mailto: string) => void
  draft?: Draft
  onEditDraft: (draft: Draft) => void
  onCancelDraftSend: (draft: Draft) => void
  onSendDraft: (draft: Draft) => void
  onDeleteDraft: (draft: Draft) => void
}

/** Панель чтения: тема, отправитель, режимы, метки, вложения. */
export function ReadingPane({
  message,
  loading,
  labels,
  folders,
  onBack,
  onToggleSeen,
  onToggleFlagged,
  onSetLabels,
  onMove,
  onDelete,
  onReply,
  onReplyAll,
  onForward,
  onUnsubscribe,
  draft,
  onEditDraft,
  onCancelDraftSend,
  onSendDraft,
  onDeleteDraft
}: ReadingPaneProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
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
  const moveTargets = folders.filter(
    (folder) => folder.id !== message.folder_id
  )

  if (templates.reading) {
    const labelPicker = (
      <details className="label-picker" ref={pickerRef}>
        <summary className="icon-button label-picker-toggle" title={t('labels.add')} aria-label={t('labels.add')}>
          <Icon name="tag" size={17} />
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
                <span>{labelDisplayName(label, t)}</span>
                {on ? <Icon name="x" size={13} /> : null}
              </button>
            )
          })}
        </div>
      </details>
    )
    const movePicker = (
      <details className="label-picker">
        <summary className="icon-button label-picker-toggle" title={t('actions.move_to')} aria-label={t('actions.move_to')}>
          <Icon name="folder" size={16} />
        </summary>
        <div className="label-picker-list">
          {moveTargets.map((folder) => (
            <button key={folder.id} type="button" className="label-picker-item" onClick={() => onMove(folder.id)}>
              <Icon name="folder" size={14} />
              <span>{folderLabel(folder, t)}</span>
            </button>
          ))}
        </div>
      </details>
    )
    const body = (
      <>
        {mode === 'html' ? (
          message.html ? <HtmlBody html={message.html} /> : <pre className="mail-text">{message.text}</pre>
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
      </>
    )
    const attachmentCards = (
      <div className="attachment-grid-wrap">
        {message.attachments.length > 0 ? (
          <a className="ghost-button attachment-all" href={absoluteURL(api.messageAttachmentsURL(message.id))}>
            <Icon name="download" size={14} />
            {t('read.download_all')}
          </a>
        ) : null}
        <div className="attachment-grid">
        {message.attachments.map((attachment) => (
          <a
            key={attachment.index}
            className="attachment-card"
            href={absoluteURL(attachment.url)}
            target="_blank"
            rel="noopener noreferrer"
            download={attachment.filename || undefined}
          >
            <span className="attachment-card-icon" aria-hidden="true">
              <Icon name="file" size={17} />
            </span>
            <span className="attachment-card-info">
              <span className="attachment-card-name">{attachment.filename || attachment.content_type}</span>
              <span className="attachment-card-size">{formatFileSize(attachment.size)}</span>
            </span>
            <Icon name="download" size={15} className="attachment-card-dl" />
          </a>
        ))}
        </div>
      </div>
    )
    const recipients = message.to
      .split(',')
      .map((item) => item.trim())
      .filter(Boolean)
      .map((value) => ({ value }))
    const data = {
      subject: message.subject || t('list.no_subject'),
      fromName: message.from_name || message.from_addr,
      fromAddr: message.from_name && message.from_addr ? '<' + message.from_addr + '>' : '',
      initials: initialsOf(message.from_name || message.from_addr),
      date: formatFullDate(message.date, locale),
      to: message.to,
      recipients,
      hasRecipients: recipients.length > 0,
      imagesBlocked: !message.images_allowed,
      flagged: message.flagged,
      starClass: message.flagged ? 'is-starred' : '',
      seenIcon: message.seen ? 'circle' : 'inbox',
      labels: message.labels.map((label) => ({ id: label.id, name: labelDisplayName(label, t), colorClass: 'color-' + label.color })),
      hasLabels: message.labels.length > 0,
      hasAttachments: message.attachments.length > 0,
      canReply: true,
      emlURL: absoluteURL(api.messageRawURL(message.id)),
      canUnsubscribe: Boolean(unsubscribeLinks(message).url || unsubscribeLinks(message).mailto),
      isDraft: Boolean(draft),
      draftStatusText: draft ? t('draft.status.' + (draft.status || 'saved')) : '',
      draftError: Boolean(draft?.last_error),
      draftLastError: draft?.last_error ?? '',
      canCancelDraft: Boolean(draft && (draft.status === 'pending' || draft.status === 'manual')),
      modes: (['html', 'text', 'headers'] as Mode[]).map((item) => ({
        id: item,
        label: t('read.mode.' + item),
        active: mode === item
      }))
    }
    return (
      <ThemeTemplate
        html={templates.reading}
        t={t}
        data={data}
        actions={{
          back: () => onBack(),
          reply: () => onReply(message),
          replyAll: () => onReplyAll(message),
          forward: () => onForward(message),
          unsubscribe: () => {
            const links = unsubscribeLinks(message)
            onUnsubscribe(message, links.url, links.mailto)
          },
          editDraft: () => { if (draft) onEditDraft(draft) },
          cancelDraft: () => { if (draft) onCancelDraftSend(draft) },
          sendDraft: () => { if (draft) onSendDraft(draft) },
          deleteDraft: () => { if (draft) onDeleteDraft(draft) },
          toggleStar: () => onToggleFlagged(!message.flagged),
          toggleSeen: () => onToggleSeen(!message.seen),
          delete: () => onDelete(message.folder_role === 'trash'),
          setMode: (_event, arg) => setMode(arg as Mode),
          removeLabel: (_event, arg) => onSetLabels([], [Number(arg)])
        }}
        slots={{ labelPicker, movePicker, body, attachments: attachmentCards }}
      />
    )
  }

  return (
    <section className="reading-pane">
      <button type="button" className="reading-back" onClick={onBack}>
        {t('read.back')}
      </button>
      <header className="reading-head">
        <h1 className="reading-subject">{message.subject || t('list.no_subject')}</h1>
        <div className="reading-actions">
          <button type="button" className="ghost-button reading-reply" onClick={() => onReply(message)}>{t('read.reply')}</button>
          <button type="button" className="ghost-button" onClick={() => onReplyAll(message)}>{t('read.reply_all')}</button>
          <button type="button" className="ghost-button" onClick={() => onForward(message)}>{t('read.forward')}</button>
          <a className="ghost-button" href={absoluteURL(api.messageRawURL(message.id))}>{t('read.download_eml')}</a>
          {unsubscribeLinks(message).url || unsubscribeLinks(message).mailto ? (
            <button
              type="button"
              className="ghost-button"
              onClick={() => {
                const links = unsubscribeLinks(message)
                onUnsubscribe(message, links.url, links.mailto)
              }}
            >
              {t('read.unsubscribe')}
            </button>
          ) : null}
        </div>
        <div className="reading-sender">
          <span className="reading-avatar" aria-hidden="true">
            {initialsOf(message.from_name || message.from_addr)}
          </span>
          <span className="reading-sender-info">
            <span className="reading-sender-line">
              <strong>{message.from_name || message.from_addr}</strong>
              {message.from_name && message.from_addr ? (
                <span className="reading-sender-addr">&lt;{message.from_addr}&gt;</span>
              ) : null}
            </span>
            <span className="reading-meta-line">{formatFullDate(message.date, locale)}</span>
            {message.to ? (
              <details className="reading-recipients">
                <summary>{t('read.recipients')}: {message.to}</summary>
                <div className="reading-recipients-list">
                  {message.to.split(',').map((item) => item.trim()).filter(Boolean).map((item) => (
                    <span key={item}>{item}</span>
                  ))}
                </div>
              </details>
            ) : null}
          </span>
        </div>
        <div className="reading-toolbar">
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
            <summary
              className="icon-button label-picker-toggle"
              title={t('labels.add')}
              aria-label={t('labels.add')}
            >
              <Icon name="tag" size={17} />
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
                    <span>{labelDisplayName(label, t)}</span>
                    {on ? <Icon name="x" size={13} /> : null}
                  </button>
                )
              })}
            </div>
          </details>

          {!message.images_allowed ? <span className="reading-note">{t('read.images_blocked')}</span> : null}

          <span className="reading-toolbar-spacer" />

          <details className="label-picker">
            <summary
              className="icon-button label-picker-toggle"
              title={t('actions.move_to')}
              aria-label={t('actions.move_to')}
            >
              <Icon name="folder" size={16} />
            </summary>
            <div className="label-picker-list">
              {moveTargets.map((folder) => (
                <button
                  key={folder.id}
                  type="button"
                  className="label-picker-item"
                  onClick={() => onMove(folder.id)}
                >
                  <Icon name="folder" size={14} />
                  <span>{folderLabel(folder, t)}</span>
                </button>
              ))}
            </div>
          </details>

          <button
            type="button"
            className="icon-button delete-button"
            title={message.folder_role === 'trash' ? t('actions.delete_forever') : t('actions.delete')}
            aria-label={message.folder_role === 'trash' ? t('actions.delete_forever') : t('actions.delete')}
            onClick={() => onDelete(message.folder_role === 'trash')}
          >
            <Icon name="trash" size={16} />
          </button>

          <div className="segmented reading-modes" role="group" aria-label={t('read.mode.html')}>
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

      {message.attachments.length > 0 ? (
        <div className="reading-attachments">
          <span className="reading-attachments-title">
            <Icon name="paperclip" size={14} />
            {t('read.attachments')}
          </span>
          {message.attachments.length > 0 ? (
            <a className="ghost-button attachment-all" href={absoluteURL(api.messageAttachmentsURL(message.id))}>
              <Icon name="download" size={14} />
              {t('read.download_all')}
            </a>
          ) : null}
          <div className="attachment-grid">
            {message.attachments.map((attachment) => (
              <a
                key={attachment.index}
                className="attachment-card"
                href={absoluteURL(attachment.url)}
                target="_blank"
                rel="noopener noreferrer"
                download={attachment.filename || undefined}
              >
                <span className="attachment-card-icon" aria-hidden="true">
                  <Icon name="file" size={17} />
                </span>
                <span className="attachment-card-info">
                  <span className="attachment-card-name">{attachment.filename || attachment.content_type}</span>
                  <span className="attachment-card-size">{formatFileSize(attachment.size)}</span>
                </span>
                <Icon name="download" size={15} className="attachment-card-dl" />
              </a>
            ))}
          </div>
        </div>
      ) : null}
    </section>
  )
}

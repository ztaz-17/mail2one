import { useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { labelDisplayName } from '../../lib/labels'
import { absoluteURL, api } from '../../lib/api'
import type { Draft, Folder, Label, MessageFull, MessageSummary } from '../../lib/api'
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

function splitQuote(message: MessageFull): {
  htmlHas: boolean
  htmlHead: string
  textHas: boolean
  textHead: string
} {
  const lines = message.text.split(/\r?\n/)
  const quoteIndex = lines.findIndex((line) => /^\s*>\s*\S/.test(line))
  const textHas = quoteIndex >= 0
  const textHead = textHas ? lines.slice(0, quoteIndex).join('\n').trimEnd() : message.text
  const match = /<blockquote\b/i.exec(message.html)
  const htmlHas = Boolean(match && match.index !== undefined)
  const htmlHead = htmlHas && match?.index !== undefined ? message.html.slice(0, match.index) : message.html
  return { htmlHas, htmlHead, textHas, textHead }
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

function oneClickUnsubscribeURL(message: MessageFull): string {
  const post = message.headers.find((item) => item.name.toLowerCase() === 'list-unsubscribe-post')?.value ?? ''
  if (!/list-unsubscribe\s*=\s*one-click/i.test(post)) return ''
  return unsubscribeLinks(message).url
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
  onOneClickUnsubscribe: (message: MessageFull, url: string) => Promise<void>
  thread?: MessageSummary[]
  onOpenThreadMessage: (id: number) => void
  onSnooze: (message: MessageFull, until: number) => void
  onLoadImages: (message: MessageFull) => void
  onSaveAsTemplate: (message: MessageFull) => Promise<void>
  onForwardAttachment: (message: MessageFull) => void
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
  onOneClickUnsubscribe,
  thread,
  onOpenThreadMessage,
  onSnooze,
  onLoadImages,
  onSaveAsTemplate,
  onForwardAttachment,
  draft,
  onEditDraft,
  onCancelDraftSend,
  onSendDraft,
  onDeleteDraft
}: ReadingPaneProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const [mode, setMode] = useState<Mode>('html')
  const [quoteCollapsed, setQuoteCollapsed] = useState(true)
  const [oneClickBusy, setOneClickBusy] = useState(false)
  const [oneClickDone, setOneClickDone] = useState(false)
  const [templateBusy, setTemplateBusy] = useState(false)
  const pickerRef = useRef<HTMLDetailsElement>(null)

  // Выпадающие списки в письме (метки, папка, отложить) закрываются по клику
  // вне, Escape и при смене письма. Нативный <details> сам по себе этого не
  // делает и оставался открытым.
  useEffect(() => {
    const closeAll = () => {
      document
        .querySelectorAll<HTMLDetailsElement>('.reading-pane details.label-picker, .reading-pane details.snooze-menu')
        .forEach((details) => {
          if (details.open) details.open = false
        })
    }
    const onPointer = (event: PointerEvent) => {
      const target = event.target as Node
      document
        .querySelectorAll<HTMLDetailsElement>('.reading-pane details.label-picker, .reading-pane details.snooze-menu')
        .forEach((details) => {
          if (details.open && !details.contains(target)) details.open = false
        })
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      const open = document.querySelectorAll('.reading-pane details.label-picker[open], .reading-pane details.snooze-menu[open]')
      if (open.length === 0) return
      // Escape сначала закрывает список, а не всё письмо.
      event.preventDefault()
      event.stopPropagation()
      closeAll()
    }
    document.addEventListener('pointerdown', onPointer, true)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      document.removeEventListener('keydown', onKey)
    }
  }, [])

  useEffect(() => {
    document
      .querySelectorAll<HTMLDetailsElement>('.reading-pane details.label-picker, .reading-pane details.snooze-menu')
      .forEach((details) => {
        if (details.open) details.open = false
      })
  }, [message?.id])

  useEffect(() => {
    setOneClickDone(false)
    setOneClickBusy(false)
    setTemplateBusy(false)
  }, [message?.id])

  useEffect(() => {
    setMode('html')
    setQuoteCollapsed(true)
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

  // В письме в списке меток только пользовательские: служебные
  // «В ожидании»/«Ошибка» — состояние черновика, а не ручная метка.
  const pickerLabels = labels.filter((label) => !label.system_key)

  if (templates.reading) {
    const labelPicker = (
      <details className="label-picker" ref={pickerRef}>
        <summary className="icon-button label-picker-toggle" title={t('labels.add')} aria-label={t('labels.add')}>
          <Icon name="tag" size={17} />
        </summary>
        <div className="label-picker-list">
          {pickerLabels.length === 0 ? <p className="sidebar-hint">{t('labels.empty')}</p> : null}
          {pickerLabels.map((label) => {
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
            <button
              key={folder.id}
              type="button"
              className="label-picker-item"
              onClick={(event) => {
                const details = (event.currentTarget as HTMLElement).closest('details')
                if (details) details.open = false
                onMove(folder.id)
              }}
            >
              <Icon name="folder" size={14} />
              <span>{folderLabel(folder, t)}</span>
            </button>
          ))}
        </div>
      </details>
    )
    const quote = splitQuote(message)
    const hasQuote = mode === 'html' ? quote.htmlHas : mode === 'text' ? quote.textHas : false
    const body = (
      <>
        {mode === 'html' ? (
          message.html ? (
            <HtmlBody html={hasQuote && quoteCollapsed ? quote.htmlHead : message.html} />
          ) : (
            <pre className="mail-text">{quote.textHas && quoteCollapsed ? quote.textHead : message.text}</pre>
          )
        ) : null}
        {mode === 'text' ? <pre className="mail-text">{quote.textHas && quoteCollapsed ? quote.textHead : message.text}</pre> : null}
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
        {message.attachments.some((attachment) => !attachment.blocked) ? (
          <a className="ghost-button attachment-all" href={absoluteURL(api.messageAttachmentsURL(message.id))}>
            <Icon name="download" size={14} />
            {t('read.download_all')}
          </a>
        ) : null}
        <div className="attachment-grid">
        {message.attachments.map((attachment) => (
          attachment.blocked ? (
            <div key={attachment.index} className="attachment-card is-blocked">
              <span className="attachment-card-icon" aria-hidden="true">
                <Icon name="alert" size={17} />
              </span>
              <span className="attachment-card-info">
                <span className="attachment-card-name">{attachment.filename || attachment.content_type}</span>
                <span className="attachment-card-size">{formatFileSize(attachment.size)}</span>
                <span className="attachment-card-blocked">{t('read.attachment_blocked')}</span>
              </span>
            </div>
          ) : (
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
          )
        ))}
        </div>
      </div>
    )
    const now = new Date()
    const hour = new Date(now.getTime() + 60 * 60 * 1000)
    const evening = new Date(now)
    evening.setHours(18, 0, 0, 0)
    if (evening <= now) evening.setDate(evening.getDate() + 1)
    const tomorrow = new Date(now)
    tomorrow.setDate(tomorrow.getDate() + 1)
    tomorrow.setHours(9, 0, 0, 0)
    const week = new Date(now)
    week.setDate(week.getDate() + 7)
    week.setHours(9, 0, 0, 0)
    const snoozeOptions = [
      { id: 'hour', label: t('read.snooze.hour'), until: Math.floor(hour.getTime() / 1000) },
      { id: 'evening', label: t('read.snooze.evening'), until: Math.floor(evening.getTime() / 1000) },
      { id: 'tomorrow', label: t('read.snooze.tomorrow'), until: Math.floor(tomorrow.getTime() / 1000) },
      { id: 'week', label: t('read.snooze.week'), until: Math.floor(week.getTime() / 1000) }
    ]
    const threadItems = (thread ?? []).map((item) => ({
      id: item.id,
      from: item.from_name || item.from_addr,
      date: formatFullDate(item.date, locale),
      subject: item.subject || t('list.no_subject'),
      current: item.id === message.id
    }))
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
      imagesBlocked: !message.images_allowed && Boolean(message.has_remote_images),
      flagged: message.flagged,
      starClass: message.flagged ? 'is-starred' : '',
      starTitle: t(message.flagged ? 'actions.unstar' : 'actions.star'),
      // Иконка показывает действие: закрытый конверт — пометить непрочитанным,
      // открытый — пометить прочитанным.
      seenIcon: message.seen ? 'mail' : 'mail-open',
      seenTitle: t(message.seen ? 'actions.mark_unread' : 'actions.mark_read'),
      deleteTitle: t(message.folder_role === 'trash' ? 'actions.delete_forever' : 'actions.delete'),
      labels: message.labels.map((label) => ({ id: label.id, name: labelDisplayName(label, t), colorClass: 'color-' + label.color })),
      hasLabels: message.labels.length > 0,
      hasAttachments: message.attachments.length > 0,
      canReply: true,
      emlURL: absoluteURL(api.messageRawURL(message.id)),
      hasThread: threadItems.length > 1,
      threadItems,
      snoozeOptions,
      hasQuote,
      quoteToggleLabel: quoteCollapsed ? t('read.show_quote') : t('read.hide_quote'),
      canUnsubscribe: Boolean(unsubscribeLinks(message).url || unsubscribeLinks(message).mailto),
      canOneClickUnsubscribe: Boolean(oneClickUnsubscribeURL(message)) && !oneClickDone,
      oneClickBusy,
      canSaveTemplate: Boolean(message.text.trim()),
      templateBusy,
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
          forwardAttachment: () => onForwardAttachment(message),
          unsubscribe: () => {
            const links = unsubscribeLinks(message)
            onUnsubscribe(message, links.url, links.mailto)
          },
          saveTemplate: async () => {
            if (templateBusy || !message.text.trim()) return
            setTemplateBusy(true)
            try {
              await onSaveAsTemplate(message)
            } catch {
              // ошибку показывает родитель
            } finally {
              setTemplateBusy(false)
            }
          },
          unsubscribeOneClick: async () => {
            const link = oneClickUnsubscribeURL(message)
            if (!link || oneClickBusy) return
            setOneClickBusy(true)
            try {
              await onOneClickUnsubscribe(message, link)
              setOneClickDone(true)
            } catch {
              // ошибку показывает родитель
            } finally {
              setOneClickBusy(false)
            }
          },
          editDraft: () => { if (draft) onEditDraft(draft) },
          cancelDraft: () => { if (draft) onCancelDraftSend(draft) },
          sendDraft: () => { if (draft) onSendDraft(draft) },
          deleteDraft: () => { if (draft) onDeleteDraft(draft) },
          toggleQuote: () => setQuoteCollapsed((value) => !value),
          openThread: (_event, id) => onOpenThreadMessage(Number(id)),
          snooze: (_event, until) => onSnooze(message, Number(until)),
          loadImages: () => onLoadImages(message),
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
        <button type="button" className="reading-collapse icon-button" title={t('read.collapse')} aria-label={t('read.collapse')} onClick={onBack}>
          <Icon name="chevron-right" size={18} />
        </button>
        <h1 className="reading-subject">{message.subject || t('list.no_subject')}</h1>
        {(thread?.length ?? 0) > 1 ? (
          <div className="reading-thread">
            <span className="reading-thread-title">{t('read.thread')}</span>
            <div className="reading-thread-list">
              {thread?.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  className={'reading-thread-item' + (item.id === message.id ? ' is-current' : '')}
                  onClick={() => onOpenThreadMessage(item.id)}
                >
                  <span className="reading-thread-from">{item.from_name || item.from_addr}</span>
                  <span className="reading-thread-date">{formatFullDate(item.date, locale)}</span>
                  <span className="reading-thread-subj">{item.subject || t('list.no_subject')}</span>
                </button>
              ))}
            </div>
          </div>
        ) : null}
        <div className="reading-actions">
          <button type="button" className="ghost-button reading-reply" onClick={() => onReply(message)}>{t('read.reply')}</button>
          <button type="button" className="ghost-button" onClick={() => onReplyAll(message)}>{t('read.reply_all')}</button>
          <button type="button" className="ghost-button" onClick={() => onForward(message)}>{t('read.forward')}</button>
          <a className="ghost-button" href={absoluteURL(api.messageRawURL(message.id))}>{t('read.download_eml')}</a>
          {oneClickUnsubscribeURL(message) && !oneClickDone ? (
            <button
              type="button"
              className="ghost-button"
              disabled={oneClickBusy}
              onClick={() => {
                const link = oneClickUnsubscribeURL(message)
                if (!link || oneClickBusy) return
                setOneClickBusy(true)
                onOneClickUnsubscribe(message, link).then(() => setOneClickDone(true)).catch(() => undefined).finally(() => setOneClickBusy(false))
              }}
            >
              {t('read.unsubscribe_one_click')}
            </button>
          ) : null}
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
          {message.text.trim() ? (
            <button type="button" className="ghost-button" disabled={templateBusy} onClick={() => {
              if (templateBusy) return
              setTemplateBusy(true)
              onSaveAsTemplate(message).catch(() => undefined).finally(() => setTemplateBusy(false))
            }}>
              {t('read.save_template')}
            </button>
          ) : null}
          <details className="snooze-menu">
            <summary className="ghost-button">{t('read.snooze')}</summary>
            <div className="snooze-list">
              <button type="button" className="ghost-button" onClick={() => onSnooze(message, Math.floor(new Date(Date.now() + 3600_000).getTime() / 1000))}>{t('read.snooze.hour')}</button>
              <button type="button" className="ghost-button" onClick={() => {
                const at = new Date()
                at.setHours(18, 0, 0, 0)
                if (at <= new Date()) at.setDate(at.getDate() + 1)
                onSnooze(message, Math.floor(at.getTime() / 1000))
              }}>{t('read.snooze.evening')}</button>
              <button type="button" className="ghost-button" onClick={() => {
                const at = new Date()
                at.setDate(at.getDate() + 1)
                at.setHours(9, 0, 0, 0)
                onSnooze(message, Math.floor(at.getTime() / 1000))
              }}>{t('read.snooze.tomorrow')}</button>
              <button type="button" className="ghost-button" onClick={() => {
                const at = new Date()
                at.setDate(at.getDate() + 7)
                at.setHours(9, 0, 0, 0)
                onSnooze(message, Math.floor(at.getTime() / 1000))
              }}>{t('read.snooze.week')}</button>
            </div>
          </details>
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

          {!message.images_allowed && message.has_remote_images ? (
            <span className="reading-note">
              {t('read.images_blocked')}
              <button type="button" className="ghost-button" onClick={() => onLoadImages(message)}>{t('read.load_images')}</button>
            </span>
          ) : null}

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
            <HtmlBody html={splitQuote(message).htmlHas && quoteCollapsed ? splitQuote(message).htmlHead : message.html} />
          ) : (
            <pre className="mail-text">{splitQuote(message).textHas && quoteCollapsed ? splitQuote(message).textHead : message.text}</pre>
          )
        ) : null}
        {mode === 'text' ? <pre className="mail-text">{splitQuote(message).textHas && quoteCollapsed ? splitQuote(message).textHead : message.text}</pre> : null}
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
      {(mode === 'html' ? splitQuote(message).htmlHas : mode === 'text' ? splitQuote(message).textHas : false) ? (
        <div className="reading-quote-toggle">
          <button type="button" className="ghost-button" onClick={() => setQuoteCollapsed((value) => !value)}>
            {quoteCollapsed ? t('read.show_quote') : t('read.hide_quote')}
          </button>
        </div>
      ) : null}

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
              attachment.blocked ? (
                <div key={attachment.index} className="attachment-card is-blocked">
                  <span className="attachment-card-icon" aria-hidden="true"><Icon name="alert" size={17} /></span>
                  <span className="attachment-card-info">
                    <span className="attachment-card-name">{attachment.filename || attachment.content_type}</span>
                    <span className="attachment-card-size">{formatFileSize(attachment.size)}</span>
                    <span className="attachment-card-blocked">{t('read.attachment_blocked')}</span>
                  </span>
                </div>
              ) : (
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
              )
            ))}
          </div>
        </div>
      ) : null}
    </section>
  )
}

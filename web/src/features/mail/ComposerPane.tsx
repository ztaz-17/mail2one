import { useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { ApiError, api } from '../../lib/api'
import type { Account, Contact, Draft, MailTemplate, Signature } from '../../lib/api'
import { readSendDelay, readSendShortcut } from '../../lib/preferences'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { RichTextEditor, appendPlainHTML, plainTextToHTML, removePlainHTMLSuffix } from './RichTextEditor'

export interface ComposerInitial {
  message_id: string
  account_id: number
  from_name: string
  from_addr: string
  to: string
  cc?: string
  subject: string
  text: string
  html?: string
  attachments?: { filename: string; url: string; content_type: string }[]
}

interface ComposerPaneProps {
  accounts: Account[]
  initial?: ComposerInitial
  onClose: () => void
  onScheduled: (draft: Draft) => void
}

/** Композер в окне чтения: автосохранение, отправка сразу или позже. */
export function ComposerPane({ accounts, initial, onClose, onScheduled }: ComposerPaneProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const available = accounts.filter((item) => item.enabled)
  const [accountID, setAccountID] = useState(initial?.account_id ?? (available[0] ?? accounts[0])?.id ?? 0)
  const account = accounts.find((item) => item.id === accountID) ?? available[0] ?? accounts[0]
  const [fromName, setFromName] = useState(initial?.from_name ?? account?.name ?? account?.email ?? '')
  const [fromAddr, setFromAddr] = useState(initial?.from_addr ?? account?.email ?? '')
  const [to, setTo] = useState(initial?.to ?? '')
  const [cc, setCc] = useState(initial?.cc ?? '')
  const [subject, setSubject] = useState(initial?.subject ?? '')
  const [text, setText] = useState(initial?.text ?? '')
  const [html, setHTML] = useState(initial?.html ?? plainTextToHTML(initial?.text ?? ''))
  const [files, setFiles] = useState<File[]>([])
  const [draftID, setDraftID] = useState(initial?.message_id ?? '')
  const [busy, setBusy] = useState(false)
  const [saving, setSaving] = useState(false)
  const [savedAt, setSavedAt] = useState('')
  const [error, setError] = useState('')
  const [inheritedLoading, setInheritedLoading] = useState(Boolean(initial?.attachments?.length))
  const inheritedRef = useRef(false)
  const [sendLater, setSendLater] = useState('')
  const [signatures, setSignatures] = useState<Signature[]>([])
  const [suggestions, setSuggestions] = useState<Contact[]>([])
  const [mailTemplates, setMailTemplates] = useState<MailTemplate[]>([])
  const [signatureID, setSignatureID] = useState('')
  const signatureAppliedRef = useRef(false)
  const appliedSignatureRef = useRef('')
  const contactsTimer = useRef<number | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const stateRef = useRef({ accountID, fromName, fromAddr, to, cc, subject, text, html, files, draftID })
  stateRef.current = { accountID, fromName, fromAddr, to, cc, subject, text, html, files, draftID }
  const dirtyRef = useRef(false)

  const markDirty = () => {
    dirtyRef.current = true
    setSavedAt('')
  }

  const hasContent = (subject !== '' || text !== '' || html !== '' || to !== '' || cc !== '' || files.length > 0)

  const saveNow = async (): Promise<string> => {
    const current = stateRef.current
    if (!current.accountID) return ''
    if (!current.draftID && !current.subject && !current.text && !current.to && !current.cc && current.files.length === 0) return ''
    setSaving(true)
    setError('')
    const form = new FormData()
    form.append('account_id', String(current.accountID))
    form.append('from_name', current.fromName)
    form.append('from_addr', current.fromAddr)
    form.append('to', current.to)
    form.append('cc', current.cc)
    form.append('subject', current.subject)
    form.append('text', current.text)
    form.append('html', current.html)
    if (current.draftID) form.append('draft_id', current.draftID)
    for (const file of current.files) form.append('files', file)
    try {
      const draft = await api.saveDraft(form)
      setDraftID(draft.message_id)
      dirtyRef.current = false
      setSavedAt(new Date().toLocaleTimeString())
      return draft.message_id
    } catch (err) {
      if (err instanceof ApiError) setError(t('compose.failed', { error: err.message }))
      else setError(t('common.error'))
      throw err
    } finally {
      setSaving(false)
    }
  }

  useEffect(() => {
    const timer = window.setInterval(() => {
      if (dirtyRef.current) {
        void saveNow().catch(() => undefined)
      }
    }, 5000)
    return () => window.clearInterval(timer)
  }, [])

  // Если композер закрывают переходом в настройки или другой раздел,
  // не теряем несохранённый текст: сохраняем черновик при размонтировании.
  useEffect(() => {
    return () => {
      if (dirtyRef.current) {
        void saveNow().catch(() => undefined)
      }
    }
  }, [])

  useEffect(() => {
    let alive = true
    api
      .templates()
      .then((data) => {
        if (alive) setMailTemplates(data.templates)
      })
      .catch(() => undefined)
    api
      .signatures()
      .then((data) => {
        if (!alive) return
        setSignatures(data.signatures)
        if (initial?.message_id || signatureAppliedRef.current) return
        const address = fromAddr.trim().toLowerCase()
        const matches = data.signatures.filter((sig) => {
          if (!sig.default) return false
          if (sig.account_id && sig.account_id !== accountID) return false
          if (sig.address && sig.address.toLowerCase() !== address) return false
          if (sig.language && sig.language !== locale) return false
          return true
        })
        const chosen = matches.find((sig) => sig.address) ?? matches.find((sig) => sig.account_id) ?? matches[0]
        if (!chosen) return
        signatureAppliedRef.current = true
        appliedSignatureRef.current = chosen.body
        setSignatureID(chosen.id)
        setText((current) => (current ? current + '\n\n' + chosen.body : chosen.body))
        setHTML((current) => appendPlainHTML(current, chosen.body))
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [])

  // Перенесённые вложения (пересылка): скачиваем по ссылке и кладём в файлы.
  useEffect(() => {
    const list = initial?.attachments ?? []
    if (inheritedRef.current || list.length === 0) return
    inheritedRef.current = true
    let alive = true
    const load = async () => {
      const loaded: File[] = []
      for (const item of list) {
        try {
          const response = await fetch(item.url)
          if (!response.ok) continue
          const blob = await response.blob()
          loaded.push(new File([blob], item.filename || 'attachment', {
            type: item.content_type || blob.type || 'application/octet-stream'
          }))
        } catch {
          // вложение не скачалось, сообщим ниже
        }
      }
      if (!alive) return
      if (loaded.length > 0) {
        setFiles((current) => [...current, ...loaded])
        markDirty()
      }
      if (loaded.length < list.length) setError(t('compose.attachments_partial'))
      setInheritedLoading(false)
    }
    void load()
    return () => {
      alive = false
    }
  }, [])

  const handleToChange = (value: string) => {
    setTo(value)
    markDirty()
    const fragment = value.split(/[,;]/).pop()?.trim() ?? ''
    if (contactsTimer.current) window.clearTimeout(contactsTimer.current)
    if (fragment.length < 2) {
      setSuggestions([])
      return
    }
    contactsTimer.current = window.setTimeout(() => {
      api
        .contacts(fragment, 8)
        .then((result) => setSuggestions(result.contacts))
        .catch(() => undefined)
    }, 200)
  }

  const pickContact = (address: string) => {
    const contact = suggestions.find((item) => item.address === address)
    if (!contact) return
    const parts = to.split(/[,;]/)
    parts.pop()
    const prefix = parts.map((part) => part.trim()).filter(Boolean).join(', ')
    const formatted = contact.name ? contact.name + ' <' + contact.address + '>' : contact.address
    setTo(prefix ? prefix + ', ' + formatted : formatted)
    setSuggestions([])
    markDirty()
  }

  const applyTemplate = (id: string) => {
    const chosen = mailTemplates.find((item) => item.id === id)
    if (!chosen) return
    setText((current) => (current ? current + '\n\n' + chosen.body : chosen.body))
    setHTML((current) => appendPlainHTML(current, chosen.body))
    markDirty()
  }

  const applySignature = (id: string) => {
    const chosen = signatures.find((sig) => sig.id === id)
    const nextBody = chosen?.body ?? ''
    const previous = appliedSignatureRef.current
    setSignatureID(id)
    setText((current) => {
      let next = current
      if (previous) {
        const suffix = '\n\n' + previous
        if (next.endsWith(suffix)) next = next.slice(0, next.length - suffix.length)
        else if (next.endsWith(previous)) next = next.slice(0, next.length - previous.length)
      }
      if (nextBody) next = next ? next + '\n\n' + nextBody : nextBody
      return next
    })
    setHTML((current) => {
      const withoutPrevious = removePlainHTMLSuffix(current, previous)
      return appendPlainHTML(withoutPrevious, nextBody)
    })
    appliedSignatureRef.current = nextBody
    markDirty()
  }

  const close = async () => {
    if (dirtyRef.current) {
      try {
        await saveNow()
      } catch {
        return
      }
    }
    onClose()
  }

  const schedule = async (at: Date) => {
    if (busy) return
    if (!to.trim()) {
      setError(t('compose.need_recipient'))
      return
    }
    setBusy(true)
    setError('')
    try {
      let id = draftID
      if (dirtyRef.current || !id) id = await saveNow()
      if (!id) id = stateRef.current.draftID
      if (!id) throw new Error('draft')
      const draft = await api.sendDraft(id, Math.floor(at.getTime() / 1000))
      onScheduled(draft)
    } catch (err) {
      if (err instanceof ApiError) setError(t('compose.failed', { error: err.message }))
      else setError(t('common.error'))
    } finally {
      setBusy(false)
    }
  }

  const sendNow = async () => {
    if (busy) return
    const delay = readSendDelay()
    const at = new Date(Date.now() + delay * 1000)
    await schedule(at)
  }
  const sendNowRef = useRef(sendNow)
  sendNowRef.current = sendNow

  const send = async (event: React.FormEvent) => {
    event.preventDefault()
    await sendNowRef.current()
  }

  // Отправка с клавиатуры: Ctrl+Enter или Enter по настройке; Shift+Enter — перенос строки.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Enter' || event.isComposing) return
      const target = event.target as HTMLElement | null
      if (!target || !target.closest('.compose-pane')) return
      const isTextarea = target.tagName === 'TEXTAREA'
      const isEditor = Boolean(target.closest('[data-rich-editor]'))
      if (!isTextarea && !isEditor) return
      const shortcut = readSendShortcut()
      const modifier = event.ctrlKey || event.metaKey
      if (shortcut === 'enter') {
        if (event.shiftKey || modifier || event.altKey) return
      } else if (!modifier || event.shiftKey || event.altKey) {
        return
      }
      event.preventDefault()
      void sendNowRef.current()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const sendAt = async () => {
    if (!sendLater) return
    const at = new Date(sendLater)
    if (Number.isNaN(at.getTime())) return
    if (at.getTime() < Date.now() + 5000) {
      setError(t('compose.later_in_past'))
      return
    }
    await schedule(at)
  }

  if (templates.composer) {
    const data = {
      multiAccount: available.length > 1,
      accounts: available.map((item) => ({ id: item.id, email: item.email })),
      fromName,
      fromAddr,
      to,
      subject,
      text,
      error,
      saveState: saving ? t('compose.saving') : savedAt ? t('compose.saved_at', { time: savedAt }) : '',
      sendDisabled: busy || !hasContent || inheritedLoading,
      sendLabel: busy ? t('common.loading') : t('actions.send'),
      attachLabel: t('compose.files'),
      hasFiles: files.length > 0,
      files: files.map((file, index) => ({
        index,
        name: file.name,
        sizeText: file.size > 1024 * 1024
          ? (file.size / (1024 * 1024)).toFixed(1) + ' MB'
          : Math.max(1, Math.round(file.size / 1024)) + ' KB'
      })),
      sendLater,
      minDateTime: new Date(Date.now() + 60_000).toISOString().slice(0, 16),
      hasSuggestions: suggestions.length > 0,
      suggestions: suggestions.map((item) => ({ address: item.address, name: item.name })),
      hasTemplates: mailTemplates.length > 0,
      templateOptions: mailTemplates.map((item) => ({ id: item.id, title: item.title })),
      hasSignatures: signatures.length > 0,
      signatureOptions: signatures.map((sig) => ({
        id: sig.id,
        title: sig.title || sig.body.split('\n')[0] || t('signatures.untitled')
      }))
    }
    const models = {
      accountID: {
        value: String(accountID),
        onChange: (value: string) => {
          const id = Number(value)
          setAccountID(id)
          const next = accounts.find((item) => item.id === id)
          if (next) {
            setFromName(next.name || next.email)
            setFromAddr(next.email)
          }
          markDirty()
        }
      },
      fromName: { value: fromName, onChange: (value: string) => { setFromName(value); markDirty() } },
      fromAddr: { value: fromAddr, onChange: (value: string) => { setFromAddr(value); markDirty() } },
      to: { value: to, onChange: handleToChange },
      cc: { value: cc, onChange: (value: string) => { setCc(value); markDirty() } },
      subject: { value: subject, onChange: (value: string) => { setSubject(value); markDirty() } },
      text: { value: text, onChange: (value: string) => { setText(value); markDirty() } },
      sendLater: { value: sendLater, onChange: setSendLater },
      signatureID: { value: signatureID, onChange: (value: string) => applySignature(value) },
      templateID: { value: '', onChange: (value: string) => applyTemplate(value) }
    }
    return (
      <ThemeTemplate
        html={templates.composer}
        t={t}
        data={data}
        models={models}
        actions={{
          close: () => void close(),
          send: (event) => void send(event as React.FormEvent),
          pickFiles: (event) => {
            const input = event.target as HTMLInputElement
            setFiles(Array.from(input.files ?? []))
            input.value = ''
            markDirty()
          },
          removeFile: (_event, index) => {
            setFiles((current) => current.filter((_, i) => i !== Number(index)))
            markDirty()
          },
          sendLater: () => void sendAt(),
          pickContact: (_event, address) => pickContact(address)
        }}
        slots={{
          editor: (
            <RichTextEditor
              value={html}
              onChange={(nextHtml, nextText) => {
                setHTML(nextHtml)
                setText(nextText)
                markDirty()
              }}
              placeholder={t('compose.body')}
            />
          )
        }}
      />
    )
  }

  return (
    <section className="reading-pane compose-pane" aria-label={t('compose.title')}>
      <header className="compose-pane-head">
        <h2>{t('compose.title')}</h2>
        <span className="compose-save-state">
          {saving ? t('compose.saving') : savedAt ? t('compose.saved_at', { time: savedAt }) : ''}
        </span>
        <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={() => void close()}>
          <Icon name="x" size={18} />
        </button>
      </header>
      <form className="compose-pane-form" onSubmit={(event) => void send(event)}>
        {available.length > 1 ? (
          <label className="field">
            <span>{t('compose.from')}</span>
            <select
              value={accountID}
              onChange={(event) => {
                const id = Number(event.target.value)
                setAccountID(id)
                const next = accounts.find((item) => item.id === id)
                if (next) {
                  setFromName(next.name || next.email)
                  setFromAddr(next.email)
                }
                markDirty()
              }}
            >
              {available.map((item) => <option key={item.id} value={item.id}>{item.email}</option>)}
            </select>
          </label>
        ) : null}
        <div className="compose-row">
          <label className="field">
            <span>{t('compose.from_name')}</span>
            <input value={fromName} onChange={(event) => { setFromName(event.target.value); markDirty() }} />
          </label>
          <label className="field">
            <span>{t('compose.from_addr')}</span>
            <input type="email" value={fromAddr} onChange={(event) => { setFromAddr(event.target.value); markDirty() }} />
          </label>
        </div>
        <label className="field">
          <span>{t('compose.to')}</span>
          <input value={to} onChange={(event) => { setTo(event.target.value); markDirty() }} required />
        </label>
        <label className="field">
          <span>{t('compose.cc')}</span>
          <input value={cc} onChange={(event) => { setCc(event.target.value); markDirty() }} />
        </label>
        <label className="field">
          <span>{t('compose.subject')}</span>
          <input value={subject} onChange={(event) => { setSubject(event.target.value); markDirty() }} />
        </label>
        <div className="field field-text">
          <span>{t('compose.body')}</span>
          <RichTextEditor
            value={html}
            onChange={(nextHtml, nextText) => {
              setHTML(nextHtml)
              setText(nextText)
              markDirty()
            }}
            placeholder={t('compose.body')}
          />
        </div>
        {signatures.length > 0 ? (
          <label className="field">
            <span>{t('compose.signature')}</span>
            <select value={signatureID} onChange={(event) => applySignature(event.target.value)}>
              <option value="">{t('compose.no_signature')}</option>
              {signatures.map((sig) => (
                <option key={sig.id} value={sig.id}>{sig.title || sig.body.split('\n')[0] || t('signatures.untitled')}</option>
              ))}
            </select>
          </label>
        ) : null}
        {mailTemplates.length > 0 ? (
          <label className="field">
            <span>{t('compose.template')}</span>
            <select value="" onChange={(event) => { applyTemplate(event.target.value); event.target.value = '' }}>
              <option value="">{t('compose.no_template')}</option>
              {mailTemplates.map((item) => (
                <option key={item.id} value={item.id}>{item.title}</option>
              ))}
            </select>
          </label>
        ) : null}
        <div className="field">
          <span>{t('compose.files')}</span>
          <div className="file-row">
            <button type="button" className="ghost-button" onClick={() => fileInput.current?.click()}>
              <Icon name="paperclip" size={15} />
              {t('compose.files')}
            </button>
            <input
              ref={fileInput}
              type="file"
              multiple
              hidden
              onChange={(event) => {
                const selected = Array.from(event.target.files ?? [])
                setFiles(selected)
                markDirty()
              }}
            />
          </div>
          {files.length > 0 ? (
            <ul className="compose-files">
              {files.map((file, index) => (
                <li className="compose-file" key={file.name + index}>
                  <Icon name="file" size={13} />
                  <span className="compose-file-name">{file.name}</span>
                  <span className="compose-file-size">
                    {file.size > 1024 * 1024
                      ? (file.size / (1024 * 1024)).toFixed(1) + ' MB'
                      : Math.max(1, Math.round(file.size / 1024)) + ' KB'}
                  </span>
                  <button
                    type="button"
                    className="icon-button"
                    aria-label={t('actions.remove')}
                    onClick={() => {
                      setFiles((current) => current.filter((_, i) => i !== index))
                      markDirty()
                    }}
                  >
                    <Icon name="x" size={12} />
                  </button>
                </li>
              ))}
            </ul>
          ) : null}
        </div>
        {error ? <p className="dialog-error" role="alert">{error}</p> : null}
        <footer className="compose-pane-foot">
          <button type="button" className="ghost-button" onClick={() => void close()}>
            {t('actions.cancel')}
          </button>
          <div className="send-actions">
            <details className="send-later">
              <summary className="icon-button" title={t('compose.send_later')} aria-label={t('compose.send_later')}>
                <Icon name="calendar" size={16} />
              </summary>
              <div className="send-later-popup">
                <label className="field">
                  <span>{t('compose.send_later')}</span>
                  <input
                    type="datetime-local"
                    value={sendLater}
                    min={new Date(Date.now() + 60_000).toISOString().slice(0, 16)}
                    onChange={(event) => setSendLater(event.target.value)}
                  />
                </label>
                <button type="button" className="primary-button" onClick={() => void sendAt()}>
                  {t('compose.schedule')}
                </button>
              </div>
            </details>
            <button type="submit" className="primary-button" disabled={busy || !hasContent}>
              {busy ? t('common.loading') : t('actions.send')}
            </button>
          </div>
        </footer>
      </form>
    </section>
  )
}

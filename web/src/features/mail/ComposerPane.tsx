import { useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { ApiError, api } from '../../lib/api'
import type { Account, CloudAttachment, Contact, Draft, MailTemplate, Signature } from '../../lib/api'
import { readSendDelay, readSendShortcut } from '../../lib/preferences'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { RichTextEditor, appendPlainHTML, plainTextToHTML, removePlainHTMLSuffix } from './RichTextEditor'
import { CloudFilePicker } from './CloudFilePicker'

const MAX_ATTACHMENT_BYTES = 25 * 1024 * 1024

function fileSizeText(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return Math.max(1, Math.round(bytes / 1024)) + ' KB'
  if (bytes < 1024 * 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
  return (bytes / (1024 * 1024 * 1024)).toFixed(2) + ' GB'
}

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
  cloud_attachments?: CloudAttachment[]
}

interface ComposerPaneProps {
  accounts: Account[]
  initial?: ComposerInitial
  cloudEnabled: boolean
  onClose: () => void
  onScheduled: (draft: Draft) => void
}

/** Композер в окне чтения: автосохранение, отправка сразу или позже. */
export function ComposerPane({ accounts, initial, cloudEnabled, onClose, onScheduled }: ComposerPaneProps) {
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
  const [cloudFiles, setCloudFiles] = useState<CloudAttachment[]>(initial?.cloud_attachments ?? [])
  const [cloudBusy, setCloudBusy] = useState(false)
  const [cloudProgress, setCloudProgress] = useState('')
  const [cloudPickerOpen, setCloudPickerOpen] = useState(false)
  const cloudBusyRef = useRef(false)
  const cloudUploadRef = useRef<Promise<{ uploaded: CloudAttachment[]; failed: File[] }> | null>(null)
  const saveInFlightRef = useRef<Promise<string> | null>(null)
  const dirtySeqRef = useRef(0)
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
  const stateRef = useRef({ accountID, fromName, fromAddr, to, cc, subject, text, html, files, cloudFiles, draftID })
  stateRef.current = { accountID, fromName, fromAddr, to, cc, subject, text, html, files, cloudFiles, draftID }
  const dirtyRef = useRef(false)

  const markDirty = () => {
    dirtyRef.current = true
    dirtySeqRef.current += 1
    setSavedAt('')
  }

  // Загружает локальные файлы в облако и заменяет их плашками-ссылками.
  const startOffload = (localFiles: File[]): Promise<{ uploaded: CloudAttachment[]; failed: File[] }> => {
    if (cloudUploadRef.current) return cloudUploadRef.current
    const task = (async () => {
      cloudBusyRef.current = true
      setCloudBusy(true)
      setError('')
      const uploaded: CloudAttachment[] = []
      const uploadedLocal: File[] = []
      const failed: File[] = []
      let firstError = ''
      for (let index = 0; index < localFiles.length; index += 1) {
        const file = localFiles[index]
        setCloudProgress(t('compose.cloud_uploading', { index: index + 1, count: localFiles.length, name: file.name, percent: 0 }))
        try {
          const result = await api.filesAttachmentsUpload(file, locale, (loaded) => {
            const percent = file.size > 0 ? Math.min(100, Math.round((Math.min(loaded, file.size) / file.size) * 100)) : 100
            setCloudProgress(t('compose.cloud_uploading', { index: index + 1, count: localFiles.length, name: file.name, percent }))
          })
          uploaded.push(result.link)
          uploadedLocal.push(file)
        } catch (err) {
          failed.push(file)
          if (!firstError) firstError = err instanceof ApiError && err.message ? err.message : t('common.error')
        }
      }
      if (uploaded.length > 0) {
        // Обновляем stateRef сразу: иначе автосохранение, проснувшееся во
        // время загрузки, увидит старые files и запустит вторую выгрузку.
        const remainingFiles = stateRef.current.files.filter((file) => !uploadedLocal.includes(file))
        const nextCloud = [...stateRef.current.cloudFiles, ...uploaded]
        stateRef.current = { ...stateRef.current, files: remainingFiles, cloudFiles: nextCloud }
        setCloudFiles(nextCloud)
        setFiles(remainingFiles)
        markDirty()
      }
      if (firstError) setError(t('compose.cloud_failed', { error: firstError }))
      cloudBusyRef.current = false
      setCloudBusy(false)
      setCloudProgress('')
      return { uploaded, failed }
    })()
    cloudUploadRef.current = task.finally(() => { cloudUploadRef.current = null })
    return cloudUploadRef.current
  }

  const addLocalFiles = (selected: File[]) => {
    if (cloudBusyRef.current || selected.length === 0) return
    const next = [...stateRef.current.files, ...selected]
    setFiles(next)
    markDirty()
    const total = next.reduce((sum, file) => sum + file.size, 0) + stateRef.current.cloudFiles.reduce((sum, file) => sum + file.size, 0)
    if (total > MAX_ATTACHMENT_BYTES) {
      if (!cloudEnabled) {
        setError(t('compose.cloud_needed'))
        return
      }
      void startOffload(next)
    }
  }

  const addCloudLinks = (links: CloudAttachment[]) => {
    if (links.length === 0) return
    const fresh = links.filter((link) => !cloudFiles.some((item) => item.file_id === link.file_id))
    if (fresh.length === 0) return
    const nextCloud = [...cloudFiles, ...fresh]
    stateRef.current = { ...stateRef.current, cloudFiles: nextCloud }
    setCloudFiles(nextCloud)
    markDirty()
    const total = files.reduce((sum, file) => sum + file.size, 0) + nextCloud.reduce((sum, file) => sum + file.size, 0)
    if (total > MAX_ATTACHMENT_BYTES && files.length > 0) {
      if (!cloudEnabled) setError(t('compose.cloud_needed'))
      else void startOffload(files)
    }
  }

  const hasContent = (subject !== '' || text !== '' || html !== '' || to !== '' || cc !== '' || files.length > 0 || cloudFiles.length > 0)

  const performSave = async (): Promise<string> => {
    if (cloudUploadRef.current) {
      try { await cloudUploadRef.current } catch { /* ошибка уже показана */ }
    }
    let current = stateRef.current
    if (!current.accountID) return ''
    if (!current.draftID && !current.subject && !current.text && !current.to && !current.cc && current.files.length === 0 && current.cloudFiles.length === 0) return ''
    const currentTotal = current.files.reduce((sum, file) => sum + file.size, 0) + current.cloudFiles.reduce((sum, file) => sum + file.size, 0)
    if (current.files.length > 0 && currentTotal > MAX_ATTACHMENT_BYTES) {
      if (!cloudEnabled) {
        setError(t('compose.cloud_needed'))
        throw new Error('cloud_needed')
      }
      const result = await startOffload(current.files)
      if (result.failed.length > 0) {
        setError(t('compose.cloud_failed', { error: t('common.error') }))
        throw new Error('cloud_failed')
      }
      // Все локальные файлы ушли в облако: в черновик/письмо они попадут ссылками.
      current = { ...current, files: [], cloudFiles: [...current.cloudFiles, ...result.uploaded] }
    }
    setSaving(true)
    setError('')
    const saveSeq = dirtySeqRef.current
    const form = new FormData()
    form.append('account_id', String(current.accountID))
    form.append('from_name', current.fromName)
    form.append('from_addr', current.fromAddr)
    form.append('to', current.to)
    form.append('cc', current.cc)
    form.append('subject', current.subject)
    form.append('text', current.text)
    form.append('html', current.html)
    form.append('locale', locale)
    form.append('cloud_attachments', JSON.stringify(current.cloudFiles.map((file) => ({ file_id: file.file_id, token: file.token }))))
    if (current.draftID) form.append('draft_id', current.draftID)
    for (const file of current.files) form.append('files', file)
    try {
      const draft = await api.saveDraft(form)
      // draftID обновляем и в ref, чтобы следующие сохранения не создали
      // второй черновик, пока React не перерисовал состояние.
      stateRef.current = { ...stateRef.current, draftID: draft.message_id }
      setDraftID(draft.message_id)
      if (dirtySeqRef.current === saveSeq) dirtyRef.current = false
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

  // Сохранения идут строго по очереди: автосохранение, закрытие и отправка
  // не должны параллельно создавать несколько черновиков.
  const saveNow = (): Promise<string> => {
    const previous = saveInFlightRef.current
    const run = (async () => {
      if (previous) {
        try { await previous } catch { /* предыдущая ошибка уже показана */ }
      }
      if (!dirtyRef.current && stateRef.current.draftID) return stateRef.current.draftID
      return performSave()
    })()
    saveInFlightRef.current = run
    void run.finally(() => {
      if (saveInFlightRef.current === run) saveInFlightRef.current = null
    }).catch(() => undefined)
    return run
  }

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
        const total = files.reduce((sum, file) => sum + file.size, 0) + loaded.reduce((sum, file) => sum + file.size, 0) + cloudFiles.reduce((sum, file) => sum + file.size, 0)
        if (total > MAX_ATTACHMENT_BYTES) {
          if (!cloudEnabled) setError(t('compose.cloud_needed'))
          else void startOffload(loaded)
        }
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

  // «Сохранить» сохраняет черновик и закрывает форму.
  const saveAndClose = async () => {
    if (busy || saving || inheritedLoading || cloudBusy || !hasContent) return
    try {
      await saveNow()
      onClose()
    } catch {
      // ошибка уже показана в форме, оставляем её открытой
    }
  }

  // Меню «Отправить позже» закрывается по клику вне его и по Esc.
  useEffect(() => {
    const closeMenus = (event: Event) => {
      const target = event.target instanceof Element ? event.target : null
      document.querySelectorAll<HTMLDetailsElement>('.compose-pane details.send-later[open]').forEach((details) => {
        if (!target || !details.contains(target)) details.open = false
      })
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      document.querySelectorAll<HTMLDetailsElement>('.compose-pane details.send-later[open]').forEach((details) => {
        details.open = false
      })
    }
    document.addEventListener('pointerdown', closeMenus, true)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', closeMenus, true)
      document.removeEventListener('keydown', onKey)
    }
  }, [])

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

  const cloudExpiresText = (file: CloudAttachment) => {
    if (!file.expires_at) return t('compose.cloud_never')
    const date = new Date(file.expires_at)
    if (Number.isNaN(date.getTime())) return t('compose.cloud_never')
    return t('compose.cloud_expires', { date: date.toLocaleDateString(locale, { day: 'numeric', month: 'short', year: 'numeric' }) })
  }
  const attachmentTotalBytes = files.reduce((sum, file) => sum + file.size, 0) + cloudFiles.reduce((sum, file) => sum + file.size, 0)
  const needsOffload = files.length > 0 && attachmentTotalBytes > MAX_ATTACHMENT_BYTES
  const sendDisabled = busy || !hasContent || inheritedLoading || cloudBusy || (needsOffload && !cloudEnabled)
  const picker = cloudPickerOpen ? (
    <CloudFilePicker onClose={() => setCloudPickerOpen(false)} onPick={addCloudLinks} />
  ) : null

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
      sendDisabled,
      sendLabel: busy ? t('common.loading') : t('actions.send'),
      saveDisabled: saving || busy || inheritedLoading || cloudBusy || !hasContent,
      saveLabel: saving ? t('compose.saving') : t('compose.save'),
      attachLabel: t('compose.files'),
      hasFiles: files.length > 0,
      files: files.map((file, index) => ({
        index,
        name: file.name,
        sizeText: fileSizeText(file.size)
      })),
      cloudEnabled,
      hasCloudFiles: cloudFiles.length > 0,
      cloudFiles: cloudFiles.map((file, index) => ({
        index,
        name: file.name,
        sizeText: fileSizeText(file.size),
        expiresText: cloudExpiresText(file),
        openTitle: t('compose.cloud_open'),
        url: file.url
      })),
      cloudBusy,
      cloudProgress,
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
      <>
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
            addLocalFiles(Array.from(input.files ?? []))
            input.value = ''
          },
          pickCloudFiles: () => setCloudPickerOpen(true),
          saveDraft: () => { void saveAndClose() },
          removeCloudFile: (_event, index) => {
            setCloudFiles((current) => current.filter((_, i) => i !== Number(index)))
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
      {picker}
      </>
    )
  }

  return (
    <>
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
            {cloudEnabled ? (
              <button type="button" className="ghost-button" onClick={() => setCloudPickerOpen(true)}>
                <Icon name="cloud" size={15} />
                {t('compose.from_cloud')}
              </button>
            ) : null}
            <input
              ref={fileInput}
              type="file"
              multiple
              hidden
              onChange={(event) => {
                const selected = Array.from(event.target.files ?? [])
                event.target.value = ''
                addLocalFiles(selected)
              }}
            />
          </div>
          <p className="compose-files-hint">{t('compose.attachments_hint')}</p>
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
          {cloudFiles.length > 0 ? (
            <ul className="compose-files compose-cloud-files">
              {cloudFiles.map((file, index) => (
                <li className="compose-file is-cloud" key={'cloud' + file.file_id + file.token}>
                  <Icon name="cloud" size={13} />
                  <span className="compose-file-name">{file.name}</span>
                  <span className="compose-file-size">{fileSizeText(file.size)}</span>
                  <span className="compose-cloud-expiry">{cloudExpiresText(file)}</span>
                  <a className="icon-button" href={file.url} target="_blank" rel="noopener noreferrer" title={t('compose.cloud_open')} aria-label={t('compose.cloud_open')}>
                    <Icon name="download" size={13} />
                  </a>
                  <button
                    type="button"
                    className="icon-button"
                    aria-label={t('actions.remove')}
                    onClick={() => {
                      setCloudFiles((current) => current.filter((_, i) => i !== index))
                      markDirty()
                    }}
                  >
                    <Icon name="x" size={12} />
                  </button>
                </li>
              ))}
            </ul>
          ) : null}
          {cloudBusy ? <p className="compose-cloud-state" role="status">{cloudProgress}</p> : null}
        </div>
        {error ? <p className="dialog-error" role="alert">{error}</p> : null}
        <footer className="compose-pane-foot">
          <button type="button" className="ghost-button" onClick={() => void close()}>
            {t('actions.cancel')}
          </button>
          <div className="send-actions">
            <button type="button" className="ghost-button" disabled={saving || busy || inheritedLoading || cloudBusy || !hasContent} onClick={() => { void saveAndClose() }}>
              {saving ? t('compose.saving') : t('compose.save')}
            </button>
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
    {picker}
    </>
  )
}

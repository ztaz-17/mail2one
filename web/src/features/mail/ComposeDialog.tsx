import { useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { ApiError, api } from '../../lib/api'
import type { Account } from '../../lib/api'

interface ComposeDialogProps {
  accounts: Account[]
  onClose: () => void
  onSent: () => void
}

const MAX_TOTAL = 25 * 1024 * 1024

/** Форма нового письма: ящик, редактируемый отправитель, получатели. */
export function ComposeDialog({ accounts, onClose, onSent }: ComposeDialogProps) {
  const { t } = useI18n()
  const available = accounts.filter((item) => item.enabled)
  const [accountID, setAccountID] = useState((available[0] ?? accounts[0])?.id ?? 0)
  const account = accounts.find((item) => item.id === accountID) ?? available[0] ?? accounts[0]
  const [fromName, setFromName] = useState(account?.name || account?.email || '')
  const [fromAddr, setFromAddr] = useState(account?.email ?? '')
  const [to, setTo] = useState(account?.email ?? '')
  const [subject, setSubject] = useState('')
  const [text, setText] = useState('')
  const [files, setFiles] = useState<File[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)

  const send = async (event: React.FormEvent) => {
    event.preventDefault()
    if (busy) return
    const total = files.reduce((sum, file) => sum + file.size, 0)
    if (total > MAX_TOTAL) {
      setError(t('compose.too_large'))
      return
    }
    setBusy(true)
    setError('')
    const form = new FormData()
    form.append('account_id', String(accountID))
    form.append('from_name', fromName)
    form.append('from_addr', fromAddr)
    form.append('to', to)
    form.append('subject', subject)
    form.append('text', text)
    for (const file of files) form.append('files', file)
    try {
      await api.send(form)
      onSent()
    } catch (err) {
      if (err instanceof ApiError) {
        setError(t('compose.failed', { error: err.message }))
      } else {
        setError(t('common.error'))
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="dialog-backdrop compose-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose()
    }}>
      <form className="dialog compose-dialog" onSubmit={send}>
        <header className="dialog-head">
          <h2>{t('compose.title')}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>
        {accounts.length > 1 ? (
          <label className="field">
            <span>{t('compose.from')}</span>
            <select value={accountID} onChange={(event) => {
              const id = Number(event.target.value)
              setAccountID(id)
              const next = accounts.find((item) => item.id === id)
              if (next) {
                if (to === account?.email) setTo(next.email)
                if (fromAddr === account?.email) setFromAddr(next.email)
                if (fromName === (account?.name || account?.email)) setFromName(next.name || next.email)
              }
            }}>
              {available.map((item) => (
                <option key={item.id} value={item.id}>{item.email}</option>
              ))}
            </select>
          </label>
        ) : null}
        <label className="field">
          <span>{t('compose.from_name')}</span>
          <input value={fromName} onChange={(event) => setFromName(event.target.value)} />
        </label>
        <label className="field">
          <span>{t('compose.from_addr')}</span>
          <input type="email" value={fromAddr} onChange={(event) => setFromAddr(event.target.value)} />
        </label>
        <label className="field">
          <span>{t('compose.to')}</span>
          <input value={to} onChange={(event) => setTo(event.target.value)} required />
        </label>
        <label className="field">
          <span>{t('compose.subject')}</span>
          <input value={subject} onChange={(event) => setSubject(event.target.value)} />
        </label>
        <label className="field field-text">
          <span>{t('compose.body')}</span>
          <textarea rows={10} value={text} onChange={(event) => setText(event.target.value)} />
        </label>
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
              onChange={(event) => setFiles(Array.from(event.target.files ?? []))}
            />
          </div>
          {files.length > 0 ? (
            <ul className="compose-files">
              {files.map((file, index) => (
                <li className="compose-file" key={file.name + index}>
                  <Icon name="file" size={13} />
                  <span className="compose-file-name">{file.name}</span>
                  <span className="compose-file-size">{file.size > 1024 * 1024 ? (file.size / (1024 * 1024)).toFixed(1) + ' MB' : Math.max(1, Math.round(file.size / 1024)) + ' KB'}</span>
                  <button
                    type="button"
                    className="icon-button"
                    aria-label={t('actions.remove')}
                    onClick={() => setFiles((current) => current.filter((_, i) => i !== index))}
                  >
                    <Icon name="x" size={12} />
                  </button>
                </li>
              ))}
            </ul>
          ) : null}
        </div>
        {error ? <p className="dialog-error" role="alert">{error}</p> : null}
        <footer className="dialog-foot">
          <button type="button" className="ghost-button" onClick={onClose}>{t('actions.cancel')}</button>
          <button type="submit" className="primary-button" disabled={busy || !to}>
            {busy ? t('common.loading') : t('actions.send')}
          </button>
        </footer>
      </form>
    </div>
  )
}

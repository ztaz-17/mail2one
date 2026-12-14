import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { api } from '../../lib/api'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import type { Draft } from '../../lib/api'

interface PendingSendDialogProps {
  draft: Draft
  onClose: () => void
  onMessage: (message: string) => void
}

/** Модалка отложенной отправки: таймер, отмена, закрытие без отмены. */
export function PendingSendDialog({ draft, onClose, onMessage }: PendingSendDialogProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [left, setLeft] = useState(() => Math.max(0, (draft.scheduled_at ?? 0) - Math.floor(Date.now() / 1000)))
  const [cancelling, setCancelling] = useState(false)

  useEffect(() => {
    const timer = window.setInterval(() => {
      setLeft(Math.max(0, (draft.scheduled_at ?? 0) - Math.floor(Date.now() / 1000)))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [draft.scheduled_at])

  const cancel = async () => {
    if (cancelling) return
    setCancelling(true)
    try {
      await api.cancelDraft(draft.message_id)
      onMessage(t('compose.send_cancelled'))
      onClose()
    } catch {
      onMessage(t('common.error'))
    } finally {
      setCancelling(false)
    }
  }

  if (templates['pending-send']) {
    return (
      <ThemeTemplate
        html={templates['pending-send']}
        t={t}
        data={{
          title: left > 0 ? t('compose.pending_title') : t('compose.sending_title'),
          hint: left > 0 ? t('compose.pending_hint', { seconds: left }) : t('compose.sending_hint'),
          timerText: left > 0 ? left + ' ' + t('compose.seconds') : '…',
          cancelLabel: t('compose.cancel_send'),
          cancelling
        }}
        actions={{
          backdrop: (event) => { if (event.target === event.currentTarget) onClose() },
          close: () => onClose(),
          cancelSend: () => void cancel()
        }}
      />
    )
  }

  return (
    <div className="dialog-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose()
    }}>
      <div className="dialog timer-dialog">
        <header className="dialog-head">
          <h2>{left > 0 ? t('compose.pending_title') : t('compose.sending_title')}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>
        <p className="dialog-hint">
          {left > 0
            ? t('compose.pending_hint', { seconds: left })
            : t('compose.sending_hint')}
        </p>
        <div className="timer-value">{left > 0 ? left + ' ' + t('compose.seconds') : '…'}</div>
        <footer className="dialog-foot">
          <button type="button" className="ghost-button" onClick={onClose}>{t('actions.close')}</button>
          <button type="button" className="primary-button danger-button" onClick={() => void cancel()} disabled={cancelling}>
            {t('compose.cancel_send')}
          </button>
        </footer>
      </div>
    </div>
  )
}

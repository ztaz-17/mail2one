import { useEffect, useRef } from 'react'
import type { CSSProperties } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'

interface ExternalLinkDialogProps {
  url: string
  host: string
  onCancel: () => void
}

// Модалка перед переходом по ссылке из письма. Показываем настоящий домен
// назначения, а не текст ссылки; переход открывается только после «Разрешить».
export function ExternalLinkDialog({ url, host, onCancel }: ExternalLinkDialogProps) {
  const { t } = useI18n()
  const cancelRef = useRef(onCancel)
  cancelRef.current = onCancel
  const dialogRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    autoFocusCancel()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        cancelRef.current()
        return
      }
      if (event.key !== 'Tab') return
      const focusable = dialogRef.current?.querySelectorAll<HTMLElement>('a[href], button:not([disabled])')
      if (!focusable || focusable.length === 0) return
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault()
        last.focus()
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault()
        first.focus()
      }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [])

  const labelStyle: CSSProperties = {
    fontSize: 11,
    fontWeight: 600,
    letterSpacing: '0.08em',
    textTransform: 'uppercase',
    color: 'var(--color-text-muted)'
  }
  const domainStyle: CSSProperties = {
    fontSize: 20,
    fontWeight: 700,
    lineHeight: 1.25,
    letterSpacing: '-0.015em',
    color: 'var(--color-text)',
    overflowWrap: 'anywhere'
  }
  const urlStyle: CSSProperties = {
    fontSize: 12,
    lineHeight: 1.45,
    color: 'var(--color-text-muted)',
    overflowWrap: 'anywhere',
    wordBreak: 'break-all'
  }

  return (
    <div
      className="dialog-backdrop"
      role="presentation"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onCancel()
      }}
    >
      <div
        ref={dialogRef}
        className="dialog external-link-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="external-link-title"
        aria-describedby="external-link-hint"
        style={{ maxWidth: 480 }}
      >
        <header className="dialog-head">
          <h2 id="external-link-title">{t('external.title')}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onCancel}>
            <Icon name="x" size={18} />
          </button>
        </header>
        <p className="dialog-hint" id="external-link-hint">{t('external.hint')}</p>
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 6,
            padding: '14px 16px',
            border: '1px solid var(--color-border)',
            borderRadius: 'var(--radius-md)',
            background: 'var(--color-field-bg)'
          }}
        >
          <span style={labelStyle}>{t('external.domain')}</span>
          <strong style={domainStyle}>{host}</strong>
          <span style={labelStyle}>{t('external.url')}</span>
          <span style={urlStyle}>{url}</span>
        </div>
        <footer className="dialog-foot">
          <button type="button" className="ghost-button external-link-cancel" onClick={onCancel}>
            {t('external.cancel')}
          </button>
          <a
            className="primary-button external-link-allow"
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            style={{ textDecoration: 'none' }}
            onClick={onCancel}
          >
            {t('external.allow')}
          </a>
        </footer>
      </div>
    </div>
  )
}

function autoFocusCancel() {
  const button = document.querySelector<HTMLButtonElement>('.external-link-cancel')
  if (button) button.focus({ preventScroll: true })
}

import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { Icon } from '../../components/icons'

interface WelcomeDialogProps {
  onClose: () => void
}

/** Первый запуск: короткое знакомство с хабом. */
export function WelcomeDialog({ onClose }: WelcomeDialogProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  if (templates.welcome) {
    return (
      <ThemeTemplate
        html={templates.welcome}
        t={t}
        data={{}}
        actions={{
          close: () => onClose(),
          backdrop: (event) => { if (event.target === event.currentTarget) onClose() }
        }}
      />
    )
  }
  return (
    <div className="dialog-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose()
    }}>
      <div className="dialog welcome-dialog">
        <header className="dialog-head">
          <h2>{t('welcome.title')}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>
        <p className="dialog-hint">{t('welcome.intro')}</p>
        <ol className="welcome-steps">
          <li><strong>{t('welcome.step1.title')}</strong><span>{t('welcome.step1.text')}</span></li>
          <li><strong>{t('welcome.step2.title')}</strong><span>{t('welcome.step2.text')}</span></li>
          <li><strong>{t('welcome.step3.title')}</strong><span>{t('welcome.step3.text')}</span></li>
        </ol>
        <footer className="dialog-foot">
          <button type="button" className="primary-button" onClick={onClose}>{t('welcome.close')}</button>
        </footer>
      </div>
    </div>
  )
}

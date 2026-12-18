import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { Icon } from '../../components/icons'

interface HotkeysHelpDialogProps {
  onClose: () => void
}

const ROWS = [
  ['↑ / ↓, j / k', 'help.move'],
  ['→ / Enter', 'help.open'],
  ['← / Backspace', 'help.back'],
  ['s', 'help.s'],
  ['u', 'help.u'],
  ['Пробел', 'help.select'],
  ['Delete', 'help.del'],
  ['/', 'help.search'],
  ['?', 'help.help'],
  ['Esc', 'help.esc']
] as const

/** Справка по горячим клавишам. */
export function HotkeysHelpDialog({ onClose }: HotkeysHelpDialogProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const rows = ROWS.map(([key, label]) => ({ key, text: t(label) }))
  if (templates['hotkeys-help']) {
    return (
      <ThemeTemplate
        html={templates['hotkeys-help']}
        t={t}
        data={{ rows }}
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
      <div className="dialog help-dialog">
        <header className="dialog-head">
          <h2>{t('help.title')}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>
        <ul className="hotkeys-list">
          {rows.map((row) => (
            <li className="hotkeys-row" key={row.key}>
              <kbd className="hotkeys-key">{row.key}</kbd>
              <span>{row.text}</span>
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}

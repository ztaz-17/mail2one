import { Icon } from './icons'
import type { IconName } from './icons'

export interface SplitButtonItem {
  id: string
  label: string
  icon?: IconName
  onSelect: () => void
}

interface SplitButtonProps {
  /** Текст основного действия. */
  label: string
  /** Иконка основного действия, если нужна. */
  icon?: IconName
  title?: string
  menuTitle: string
  items: SplitButtonItem[]
  onAction: () => void
  className?: string
}

/**
 * Кнопка с действием по умолчанию и выпадающими вариантами справа.
 * Разметка общая: левая часть нажимается сразу, правая открывает меню.
 */
export function SplitButton({ label, icon, title, menuTitle, items, onAction, className }: SplitButtonProps) {
  return (
    <div className={'split-button' + (className ? ' ' + className : '')}>
      <button type="button" className="ghost-button split-button-main" title={title} onClick={onAction}>
        {icon ? <Icon name={icon} size={15} /> : null}
        <span>{label}</span>
      </button>
      <details className="reading-menu split-button-menu">
        <summary
          className="ghost-button split-button-toggle"
          title={menuTitle}
          aria-label={menuTitle}
          aria-haspopup="menu"
        >
          <Icon name="chevron-down" size={14} />
        </summary>
        <div className="reading-menu-list">
          {items.map((item) => (
            <button key={item.id} type="button" className="reading-menu-item" onClick={item.onSelect}>
              {item.icon ? <Icon name={item.icon} size={15} /> : null}
              <span>{item.label}</span>
            </button>
          ))}
        </div>
      </details>
    </div>
  )
}

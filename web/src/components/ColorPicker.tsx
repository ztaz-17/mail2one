import { useI18n } from '../i18n'
import { COLOR_PRESETS, colorHex } from '../lib/colors'

interface ColorPickerProps {
  value: string
  onChange: (color: string) => void
  className?: string
}

/** Набор 8+1: восемь общих цветов и свой цвет через нативный color picker. */
export function ColorPicker({ value, onChange, className }: ColorPickerProps) {
  const { t } = useI18n()
  const hex = colorHex(value)
  const active = COLOR_PRESETS.find((item) => item.hex === hex)
  return (
    <div className={'color-picker' + (className ? ' ' + className : '')}>
      {COLOR_PRESETS.map((item) => (
        <button
          key={item.key}
          type="button"
          className={'color-swatch' + (active?.key === item.key ? ' is-active' : '')}
          style={{ background: item.hex }}
          title={t('color.' + item.key)}
          aria-label={t('color.' + item.key)}
          aria-pressed={active?.key === item.key}
          onClick={() => onChange(item.hex)}
        />
      ))}
      <label className={'color-custom' + (active ? '' : ' is-active')} title={t('color.custom')}>
        <input
          type="color"
          className="color-custom-input"
          value={hex}
          aria-label={t('color.custom')}
          onChange={(event) => onChange(event.target.value)}
        />
        <span className="color-custom-swatch" style={{ background: hex }} aria-hidden="true" />
      </label>
    </div>
  )
}

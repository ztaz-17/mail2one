import type { CSSProperties } from 'react'

export interface ColorPreset {
  key: string
  hex: string
}

// Общий набор из 8 цветов для меток и ящиков. Девятый цвет — свой, #RRGGBB.
export const COLOR_PRESETS: ColorPreset[] = [
  { key: 'blue', hex: '#1a73e8' },
  { key: 'green', hex: '#188038' },
  { key: 'orange', hex: '#d97706' },
  { key: 'red', hex: '#d93025' },
  { key: 'purple', hex: '#7b61ff' },
  { key: 'teal', hex: '#0d9488' },
  { key: 'yellow', hex: '#a35500' },
  { key: 'pink', hex: '#db2777' }
]

export function isHexColor(value: string): boolean {
  return /^#[0-9a-fA-F]{6}$/.test(value.trim())
}

/** Любой сохранённый цвет (старый токен или #RRGGBB) приводит к #RRGGBB. */
export function colorHex(color: string): string {
  const value = (color || '').trim().toLowerCase()
  if (isHexColor(value)) return value
  const preset = COLOR_PRESETS.find((item) => item.key === value)
  return preset ? preset.hex : COLOR_PRESETS[0].hex
}

export function isPresetColor(color: string): boolean {
  const hex = colorHex(color)
  return COLOR_PRESETS.some((item) => item.hex === hex)
}

/**
 * Класс/стиль для заполненной цветом метки. Пресетные цвета получают
 * theme-класс .color-*, свой цвет — CSS-переменную --label-color.
 */
export function labelColorProps(color: string): { className: string; style?: CSSProperties } {
  const hex = colorHex(color)
  const preset = COLOR_PRESETS.find((item) => item.hex === hex)
  if (preset) return { className: 'color-' + preset.key }
  return { className: '', style: { ['--label-color' as string]: hex } as CSSProperties }
}

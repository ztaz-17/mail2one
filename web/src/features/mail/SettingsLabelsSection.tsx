import { useState } from 'react'
import { Icon } from '../../components/icons'
import { ColorPicker } from '../../components/ColorPicker'
import { useI18n } from '../../i18n'
import { ApiError, api, type Label } from '../../lib/api'
import { COLOR_PRESETS, colorHex, isPresetColor, labelColorProps } from '../../lib/colors'
import { isValidLabelKeyword, labelDisplayName, normalizeLabelKeyword } from '../../lib/labels'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface SettingsLabelsSectionProps {
  labels: Label[]
  onLabelsChanged: () => void
  onMessage: (message: string) => void
}

// Раздел «Метки»: создание, цвет, отображаемое имя и удаление. Ключ IMAP
// задаётся один раз и дальше не меняется.
export function SettingsLabelsSection({ labels, onLabelsChanged, onMessage }: SettingsLabelsSectionProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [labelName, setLabelName] = useState('')
  const [labelKeyword, setLabelKeyword] = useState('')
  const [labelColor, setLabelColor] = useState(COLOR_PRESETS[0].hex)
  const [labelBusy, setLabelBusy] = useState(false)

  const createLabel = async (event: React.FormEvent) => {
    event.preventDefault()
    const name = labelName.trim()
    const keyword = normalizeLabelKeyword(labelKeyword)
    if (!name || labelBusy) return
    if (!isValidLabelKeyword(keyword)) {
      onMessage(t('labels.keyword_invalid'))
      return
    }
    setLabelBusy(true)
    try {
      await api.createLabel(name, keyword, labelColor)
      setLabelName('')
      setLabelKeyword('')
      onMessage(t('labels.created'))
      onLabelsChanged()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'label.exists') {
        onMessage(t('labels.exists'))
      } else if (err instanceof ApiError && err.code === 'label.invalid') {
        onMessage(t('labels.keyword_invalid'))
      } else {
        onMessage(t('common.error'))
      }
    } finally {
      setLabelBusy(false)
    }
  }

  const changeLabelColor = async (id: number, color: string) => {
    try {
      await api.updateLabelColor(id, color)
      onLabelsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const deleteLabel = async (label: Label) => {
    if (!window.confirm(t('labels.delete') + ': ' + label.name + '?')) return
    try {
      await api.deleteLabel(label.id)
      onMessage(t('labels.deleted'))
      onLabelsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const labelColorState = colorHex(labelColor)
  const labelKeywordInvalid = labelKeyword.trim() !== '' && !isValidLabelKeyword(normalizeLabelKeyword(labelKeyword))
  const labelCreateDisabled = labelBusy || !labelName.trim() || !isValidLabelKeyword(normalizeLabelKeyword(labelKeyword))

  return templates['settings-labels'] ? (
    <ThemeTemplate
      html={templates['settings-labels']}
      t={t}
      data={{
        labelColor,
        labelKeyword,
        labelKeywordInvalid,
        labelColors: COLOR_PRESETS.map((preset) => ({
          value: preset.hex,
          hex: preset.hex,
          active: preset.hex === labelColorState,
          title: t('color.' + preset.key)
        })),
        customActive: !isPresetColor(labelColor),
        labels: labels.map((label) => {
          const hex = colorHex(label.color)
          const color = labelColorProps(label.color)
          return {
            id: label.id,
            name: labelDisplayName(label, t),
            keyword: label.keyword,
            color: label.color,
            hex,
            colorClass: color.className,
            colorStyle: color.style,
            system: Boolean(label.system_key),
            placeholder: labelDisplayName(label, t),
            isCustom: !isPresetColor(label.color),
            colorOptions: COLOR_PRESETS.map((preset) => ({
              labelId: label.id,
              value: preset.hex,
              hex: preset.hex,
              active: preset.hex === hex,
              title: t('color.' + preset.key)
            }))
          }
        }),
        labelsEmpty: labels.length === 0,
        labelCreateDisabled,
        createLabelText: t('labels.create')
      }}
      models={{
        labelName: { value: labelName, onChange: setLabelName },
        labelKeyword: { value: labelKeyword, onChange: setLabelKeyword },
        labelColor: { value: labelColor, onChange: setLabelColor }
      }}
      actions={{
        createLabel: (event) => void createLabel(event as React.FormEvent),
        pickLabelColor: (_event, value) => setLabelColor(value),
        renameLabel: (event, id) => {
          const input = event.target as HTMLInputElement
          const value = input.value.trim()
          const label = labels.find((item) => item.id === Number(id))
          const current = label ? labelDisplayName(label, t) : ''
          if (!label || value === current) return
          if (!value) {
            input.value = current
            return
          }
          api.updateLabel(label.id, { name: value })
            .then(() => onLabelsChanged())
            .catch(() => {
              input.value = current
              onMessage(t('common.error'))
            })
        },
        setLabelColor: (event, id) => {
          void changeLabelColor(Number(id), (event.currentTarget as HTMLButtonElement).value)
        },
        setLabelCustomColor: (event, id) => {
          void changeLabelColor(Number(id), (event.target as HTMLInputElement).value)
        },
        deleteLabel: (_event, id) => {
          const label = labels.find((item) => item.id === Number(id))
          if (label) void deleteLabel(label)
        }
      }}
    />
  ) : (
        <section className="dialog-section" data-section="labels">
          <h3>{t('labels.title')}</h3>
          <p className="dialog-hint">{t('settings.labels_hint')}</p>
          <form className="label-create" onSubmit={createLabel}>
            <input
              className="label-name-input"
              value={labelName}
              onChange={(event) => setLabelName(event.target.value)}
              placeholder={t('labels.name')}
              aria-label={t('labels.name')}
            />
            <input
              className={'label-keyword-input label-settings-key' + (labelKeywordInvalid ? ' is-invalid' : '')}
              value={labelKeyword}
              onChange={(event) => setLabelKeyword(event.target.value)}
              placeholder="english-keyword"
              aria-label={t('labels.keyword')}
              maxLength={40}
            />
            <ColorPicker value={labelColor} onChange={setLabelColor} />
            <button type="submit" className="ghost-button label-create-submit" disabled={labelCreateDisabled}>
              {t('labels.create')}
            </button>
          </form>
          {labelKeywordInvalid ? <p className="dialog-hint label-keyword-error">{t('labels.keyword_invalid')}</p> : null}
          {labels.length === 0 ? <p className="dialog-hint">{t('labels.empty')}</p> : null}
          <ul className="label-settings-list">
            {labels.map((label) => {
              const color = labelColorProps(label.color)
              const displayName = labelDisplayName(label, t)
              return (
                <li className="label-settings-row" key={label.id}>
                  <input
                    className={'label-name-input label-filled ' + color.className}
                    style={color.style}
                    defaultValue={displayName}
                    placeholder={displayName}
                    aria-label={t('labels.name')}
                    onBlur={(event) => {
                      const input = event.target
                      const name = input.value.trim()
                      if (name === displayName) return
                      if (!name) {
                        input.value = displayName
                        return
                      }
                      api.updateLabel(label.id, { name })
                        .then(() => onLabelsChanged())
                        .catch(() => {
                          input.value = displayName
                          onMessage(t('common.error'))
                        })
                    }}
                  />
                  <code className="label-settings-key">{label.keyword}</code>
                  <ColorPicker value={label.color} onChange={(value) => void changeLabelColor(label.id, value)} />
                  {label.system_key ? null : (
                    <button
                      type="button"
                      className="icon-button label-delete"
                      title={t('labels.delete')}
                      aria-label={t('labels.delete')}
                      onClick={() => void deleteLabel(label)}
                    >
                      <Icon name="trash" size={15} />
                    </button>
                  )}
                </li>
              )
            })}
          </ul>
        </section>
  )


}

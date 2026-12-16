import { useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { api } from '../../lib/api'

interface SettingsThemeSectionProps {
  onMessage: (message: string) => void
}

// Раздел «Тема»: установка ZIP, выбор активной темы и опции оформления.
// Держит собственные загрузку/ошибку и не раздувает SettingsDialog.
export function SettingsThemeSection({ onMessage }: SettingsThemeSectionProps) {
  const { t } = useI18n()
  const { themes, manifest, options, install, activate, setOption, refresh, templates } = useTheme()
  const [themeBusy, setThemeBusy] = useState(false)
  const [themeError, setThemeError] = useState('')

  return templates['settings-theme'] ? (
    <ThemeTemplate
      html={templates['settings-theme']}
      t={t}
      data={{
        themes: themes.map((item) => ({
          id: item.id,
          name: item.name,
          meta: 'v' + item.version + (item.author ? ' · ' + item.author : ''),
          description: item.description ?? '',
          active: item.active,
          canDelete: item.id !== 'default',
          downloadURL: api.themeDownloadURL(item.id)
        })),
        themeError,
        installLabel: themeBusy ? t('common.loading') : t('theme.install'),
        hasOptions: Boolean(manifest?.options && Object.keys(manifest.options).length > 0),
        optionRows: Object.entries(manifest?.options ?? {}).map(([key, option]) => ({
          key,
          title: option.title || key,
          isSelect: option.type === 'select',
          isBoolean: option.type === 'boolean',
          currentValue: String(options[key] ?? option.default),
          checked: Boolean(options[key]),
          values: (option.values ?? []).map((variant) => ({ optValue: variant.value, label: variant.label }))
        }))
      }}
      actions={{
        activateTheme: (_event, id) => void activate(id),
        deleteTheme: (_event, id) => {
          const item = themes.find((entry) => entry.id === id)
          if (!item) return
          if (!window.confirm(t('theme.delete_confirm') + ' ' + item.name + '?')) return
          api.deleteTheme(item.id)
            .then(() => refresh())
            .then(() => onMessage(t('theme.deleted')))
            .catch(() => onMessage(t('common.error')))
        },
        changeOption: (_event, key) => void setOption(key, (_event.target as HTMLSelectElement).value),
        toggleOption: (_event, key) => void setOption(key, (_event.target as HTMLInputElement).checked),
        installTheme: (event) => {
          const input = event.target as HTMLInputElement
          const file = input.files?.[0] ?? null
          input.value = ''
          if (!file) return
          setThemeBusy(true)
          setThemeError('')
          install(file)
            .then(() => onMessage(t('theme.installed')))
            .catch(() => setThemeError(t('theme.install_error')))
            .finally(() => setThemeBusy(false))
        }
      }}
    />
  ) : (
        <section className="dialog-section" data-section="theme">
          <h3>{t('theme.section')}</h3>
          <p className="dialog-hint">{t('theme.hint')}</p>
          <ul className="theme-list">
            {themes.map((item) => (
              <li className={'theme-row' + (item.active ? ' is-active' : '')} key={item.id}>
                <span className="theme-row-main">
                  <span className="theme-row-name">{item.name}</span>
                  <span className="theme-row-meta">v{item.version}{item.author ? ' · ' + item.author : ''}</span>
                  {item.description ? <span className="theme-row-desc">{item.description}</span> : null}
                </span>
                {item.active ? (
                  <span className="theme-badge">{t('theme.active')}</span>
                ) : (
                  <button type="button" className="ghost-button" onClick={() => void activate(item.id)}>
                    {t('theme.activate')}
                  </button>
                )}
                <a className="ghost-button" href={api.themeDownloadURL(item.id)} download>
                  {t('theme.download')}
                </a>
                {item.id !== 'default' ? (
                  <button
                    type="button"
                    className="icon-button"
                    title={t('theme.delete')}
                    aria-label={t('theme.delete')}
                    onClick={() => {
                      if (!window.confirm(t('theme.delete_confirm') + ' ' + item.name + '?')) return
                      api.deleteTheme(item.id)
                        .then(() => refresh())
                        .then(() => onMessage(t('theme.deleted')))
                        .catch(() => onMessage(t('common.error')))
                    }}
                  >
                    <Icon name="trash" size={15} />
                  </button>
                ) : null}
              </li>
            ))}
          </ul>

          <div className="theme-install">
            <label className="ghost-button theme-install-button">
              <Icon name="folder" size={15} />
              {themeBusy ? t('common.loading') : t('theme.install')}
              <input
                type="file"
                accept=".zip,application/zip"
                hidden
                onChange={(event) => {
                  const file = event.target.files?.[0] ?? null
                  event.target.value = ''
                  if (!file) return
                  setThemeBusy(true)
                  setThemeError('')
                  install(file)
                    .then(() => onMessage(t('theme.installed')))
                    .catch(() => setThemeError(t('theme.install_error')))
                    .finally(() => setThemeBusy(false))
                }}
              />
            </label>
            {themeError ? <span className="dialog-error">{themeError}</span> : null}
          </div>

          {manifest?.options && Object.keys(manifest.options).length > 0 ? (
            <div className="theme-options">
              <h4>{t('theme.options')}</h4>
              {Object.entries(manifest.options).map(([key, option]) => (
                <div className="settings-row" key={key}>
                  <span className="settings-label">{option.title || key}</span>
                  {option.type === 'boolean' ? (
                    <input
                      type="checkbox"
                      checked={Boolean(options[key])}
                      aria-label={option.title || key}
                      onChange={(event) => void setOption(key, event.target.checked)}
                    />
                  ) : (
                    <select
                      value={String(options[key] ?? option.default)}
                      aria-label={option.title || key}
                      onChange={(event) => void setOption(key, event.target.value)}
                    >
                      {(option.values ?? []).map((variant) => (
                        <option key={variant.value} value={variant.value}>{variant.label}</option>
                      ))}
                    </select>
                  )}
                </div>
              ))}
            </div>
          ) : null}
        </section>
  )
}

import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import type { IconName } from '../../components/icons'
import { ApiError, api, type PluginInfo } from '../../lib/api'
import { useI18n } from '../../i18n'

interface SettingsPluginsSectionProps {
  onMessage: (message: string) => void
  onPluginsChanged: () => void
}

/** Раздел «Плагины»: встроенные модули и их включение/выключение. */
export function SettingsPluginsSection({ onMessage, onPluginsChanged }: SettingsPluginsSectionProps) {
  const { t } = useI18n()
  const [plugins, setPlugins] = useState<PluginInfo[]>([])
  const [busy, setBusy] = useState('')

  useEffect(() => {
    let alive = true
    api.plugins()
      .then((result) => { if (alive) setPlugins(result.plugins) })
      .catch(() => undefined)
    return () => { alive = false }
  }, [])

  const toggle = async (plugin: PluginInfo, enabled: boolean) => {
    if (busy) return
    setBusy(plugin.id)
    setPlugins((current) => current.map((item) => item.id === plugin.id ? { ...item, enabled } : item))
    try {
      await api.setPlugin(plugin.id, enabled)
      onPluginsChanged()
      onMessage(t(enabled ? 'plugins.enabled' : 'plugins.disabled', { name: plugin.name }))
    } catch (err) {
      setPlugins((current) => current.map((item) => item.id === plugin.id ? { ...item, enabled: !enabled } : item))
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setBusy('')
    }
  }

  return (
    <section className="dialog-section plugins-section" data-section="plugins">
      <h3>{t('plugins.title')}</h3>
      <p className="dialog-hint">{t('plugins.hint')}</p>
      {plugins.length === 0 ? <p className="dialog-hint">{t('plugins.empty')}</p> : null}
      <ul className="plugins-list">
        {plugins.map((plugin) => (
          <li className={'plugin-row' + (plugin.enabled ? ' is-enabled' : '')} key={plugin.id}>
            <span className="plugin-icon" aria-hidden="true">
              <Icon name={(plugin.icon || 'folder') as IconName} size={19} />
            </span>
            <div className="plugin-main">
              <div className="plugin-name">{plugin.name} <span className="plugin-version">{plugin.version}</span></div>
              {plugin.description ? <div className="plugin-desc">{plugin.description}</div> : null}
              {plugin.id === 'files' ? <div className="plugin-desc">{t('plugins.files_hint')}</div> : null}
            </div>
            <label className="plugin-toggle" title={plugin.enabled ? t('plugins.disable') : t('plugins.enable')}>
              <input
                type="checkbox"
                checked={plugin.enabled}
                disabled={busy === plugin.id}
                aria-label={plugin.name}
                onChange={(event) => void toggle(plugin, event.target.checked)}
              />
              <span>{plugin.enabled ? t('plugins.on') : t('plugins.off')}</span>
            </label>
          </li>
        ))}
      </ul>
    </section>
  )
}

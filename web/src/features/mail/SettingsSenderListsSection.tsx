import { useEffect, useState } from 'react'
import { useI18n } from '../../i18n'
import { ApiError, api, type SenderListsConfig } from '../../lib/api'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface SettingsSenderListsSectionProps {
  onMessage: (message: string) => void
}

// Раздел «Чёрный и белый списки»: простой отсев по адресам.
export function SettingsSenderListsSection({ onMessage }: SettingsSenderListsSectionProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [listsDeny, setListsDeny] = useState('')
  const [listsAllow, setListsAllow] = useState('')
  const [listsBusy, setListsBusy] = useState(false)

  const applySenderLists = (cfg: SenderListsConfig) => {
    setListsDeny((cfg.deny ?? []).join('\n'))
    setListsAllow((cfg.allow ?? []).join('\n'))
  }

  const splitLines = (value: string): string[] =>
    value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean)

  useEffect(() => {
    void api.senderLists().then(applySenderLists).catch(() => undefined)
  }, [])

  const saveSenderLists = async () => {
    setListsBusy(true)
    try {
      const cfg = await api.saveSenderLists({ deny: splitLines(listsDeny), allow: splitLines(listsAllow) })
      applySenderLists(cfg)
      onMessage(t('lists.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setListsBusy(false)
    }
  }

  return templates['settings-senderlists'] ? (
    <ThemeTemplate
      html={templates['settings-senderlists']}
      t={t}
      data={{
        listsDeny,
        listsAllow,
        listsBusy,
        listsSaveLabel: listsBusy ? t('common.loading') : t('lists.save')
      }}
      models={{
        listsDeny: { value: listsDeny, onChange: setListsDeny },
        listsAllow: { value: listsAllow, onChange: setListsAllow }
      }}
      actions={{
        saveSenderLists: () => void saveSenderLists()
      }}
    />
  ) : (
    <section className="dialog-section" data-section="senderlists">
      <h3>{t('lists.title')}</h3>
      <p className="dialog-hint">{t('lists.hint')}</p>
      <label className="field"><span>{t('lists.deny')}</span><textarea rows={5} value={listsDeny} onChange={(event) => setListsDeny(event.target.value)} /></label>
      <label className="field"><span>{t('lists.allow')}</span><textarea rows={5} value={listsAllow} onChange={(event) => setListsAllow(event.target.value)} /></label>
      <p className="dialog-hint">{t('lists.rules')}</p>
      <div className="rule-inline"><button type="button" className="primary-button" disabled={listsBusy} onClick={() => void saveSenderLists()}>{listsBusy ? t('common.loading') : t('lists.save')}</button></div>
    </section>
  )


}

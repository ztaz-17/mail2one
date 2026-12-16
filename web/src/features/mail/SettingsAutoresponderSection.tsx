import { useEffect, useState } from 'react'
import { useI18n } from '../../i18n'
import { ApiError, api, type Account, type AutoresponderConfig } from '../../lib/api'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface SettingsAutoresponderSectionProps {
  accounts: Account[]
  onMessage: (message: string) => void
}

function toLocalInput(unix: number): string {
  if (!unix) return ''
  const date = new Date(unix * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function fromLocalInput(value: string): number {
  if (!value) return 0
  const time = new Date(value).getTime()
  return Number.isFinite(time) ? Math.floor(time / 1000) : 0
}

// Раздел «Автоответчик»: расписание, текст и защита от петель на бэкенде.
export function SettingsAutoresponderSection({ accounts, onMessage }: SettingsAutoresponderSectionProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [autoEnabled, setAutoEnabled] = useState(false)
  const [autoAccountID, setAutoAccountID] = useState(0)
  const [autoSubject, setAutoSubject] = useState('Автоответ: {subject}')
  const [autoBody, setAutoBody] = useState('')
  const [autoStart, setAutoStart] = useState('')
  const [autoEnd, setAutoEnd] = useState('')
  const [autoBusy, setAutoBusy] = useState(false)

  const applyAutoresponder = (cfg: AutoresponderConfig) => {
    setAutoEnabled(cfg.enabled)
    setAutoAccountID(cfg.account_id ?? 0)
    setAutoSubject(cfg.subject || 'Автоответ: {subject}')
    setAutoBody(cfg.body ?? '')
    setAutoStart(toLocalInput(cfg.start_at ?? 0))
    setAutoEnd(toLocalInput(cfg.end_at ?? 0))
  }

  useEffect(() => {
    void api.autoresponder().then(applyAutoresponder).catch(() => undefined)
  }, [])

  const saveAutoresponder = async () => {
    setAutoBusy(true)
    try {
      const cfg = await api.saveAutoresponder({
        enabled: autoEnabled,
        account_id: autoAccountID,
        subject: autoSubject,
        body: autoBody,
        start_at: fromLocalInput(autoStart),
        end_at: fromLocalInput(autoEnd)
      })
      applyAutoresponder(cfg)
      onMessage(t('autoresponder.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setAutoBusy(false)
    }
  }

  return templates['settings-autoresponder'] ? (
    <ThemeTemplate
      html={templates['settings-autoresponder']}
      t={t}
      data={{
        autoAccounts: accounts.map((account) => ({ id: account.id, email: account.email })),
        autoEnabled,
        autoAccountID: String(autoAccountID),
        autoSubject,
        autoBody,
        autoStart,
        autoEnd,
        autoBusy,
        autoSaveLabel: autoBusy ? t('common.loading') : t('autoresponder.save')
      }}
      models={{
        autoEnabled: { value: 'false', onChange: (value: string) => setAutoEnabled(value === 'true') },
        autoAccountID: { value: String(autoAccountID), onChange: (value: string) => setAutoAccountID(Number(value) || 0) },
        autoSubject: { value: autoSubject, onChange: setAutoSubject },
        autoBody: { value: autoBody, onChange: setAutoBody },
        autoStart: { value: autoStart, onChange: setAutoStart },
        autoEnd: { value: autoEnd, onChange: setAutoEnd }
      }}
      actions={{
        saveAutoresponder: () => void saveAutoresponder()
      }}
    />
  ) : (
    <section className="dialog-section" data-section="autoresponder">
      <h3>{t('autoresponder.title')}</h3>
      <p className="dialog-hint">{t('autoresponder.hint')}</p>
      <label className="check-row">
        <input type="checkbox" checked={autoEnabled} onChange={(event) => setAutoEnabled(event.target.checked)} />
        {t('autoresponder.enabled')}
      </label>
      <label className="field"><span>{t('autoresponder.account')}</span>
        <select value={autoAccountID} onChange={(event) => setAutoAccountID(Number(event.target.value))}>
          <option value={0}>{t('autoresponder.all_accounts')}</option>
          {accounts.map((account) => <option key={account.id} value={account.id}>{account.email}</option>)}
        </select>
      </label>
      <label className="field"><span>{t('autoresponder.subject')}</span><input value={autoSubject} onChange={(event) => setAutoSubject(event.target.value)} /></label>
      <label className="field"><span>{t('autoresponder.body')}</span><textarea rows={5} value={autoBody} onChange={(event) => setAutoBody(event.target.value)} /></label>
      <label className="field"><span>{t('autoresponder.start')}</span><input type="datetime-local" value={autoStart} onChange={(event) => setAutoStart(event.target.value)} /></label>
      <label className="field"><span>{t('autoresponder.end')}</span><input type="datetime-local" value={autoEnd} onChange={(event) => setAutoEnd(event.target.value)} /></label>
      <p className="dialog-hint">{t('autoresponder.rules')}</p>
      <div className="rule-inline"><button type="button" className="primary-button" disabled={autoBusy} onClick={() => void saveAutoresponder()}>{autoBusy ? t('common.loading') : t('autoresponder.save')}</button></div>
    </section>
  )


}

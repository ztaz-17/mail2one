import { useEffect, useState } from 'react'
import { useI18n } from '../../i18n'
import { ApiError, api, type Reminder } from '../../lib/api'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface SettingsRemindersSectionProps {
  onMessage: (message: string) => void
}

// Раздел «Напоминания о неответе»: включение, срок и список ожидающих.
export function SettingsRemindersSection({ onMessage }: SettingsRemindersSectionProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [reminderEnabled, setReminderEnabled] = useState(false)
  const [reminderDays, setReminderDays] = useState('3')
  const [reminderBusy, setReminderBusy] = useState(false)
  const [reminders, setReminders] = useState<Reminder[]>([])

  const loadReminders = async () => {
    try {
      const result = await api.reminders()
      setReminders(result.reminders)
    } catch {
      // напоминания не критичны для настроек
    }
  }

  useEffect(() => {
    api.replyReminder().then((cfg) => {
      setReminderEnabled(cfg.enabled)
      setReminderDays(String(cfg.days || 3))
    }).catch(() => undefined)
    void loadReminders()
  }, [])

  const saveReminders = async () => {
    setReminderBusy(true)
    try {
      const cfg = await api.saveReplyReminder({ enabled: reminderEnabled, days: Number(reminderDays) || 3 })
      setReminderEnabled(cfg.enabled)
      setReminderDays(String(cfg.days))
      onMessage(t('reminders.saved'))
      await loadReminders()
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setReminderBusy(false)
    }
  }

  const dismissReminder = async (id: number) => {
    try {
      await api.dismissReminder(id)
      setReminders((current) => current.map((item) => (item.id === id ? { ...item, reminded: true } : item)))
    } catch {
      onMessage(t('common.error'))
    }
  }

  return templates['settings-reminders'] ? (
    <ThemeTemplate
      html={templates['settings-reminders']}
      t={t}
      data={{
        reminderEnabled,
        reminderDays,
        reminderBusy,
        reminderSaveLabel: reminderBusy ? t('common.loading') : t('reminders.save'),
        remindersEmpty: reminders.length === 0,
        remindersList: reminders.map((item) => ({
          id: String(item.id),
          subject: item.subject || t('list.no_subject'),
          meta: t('reminders.meta', { recipients: item.recipients, days: item.days }),
          canDismiss: !item.reminded
        }))
      }}
      models={{
        reminderEnabled: { value: 'false', onChange: (value: string) => setReminderEnabled(value === 'true') },
        reminderDays: { value: reminderDays, onChange: setReminderDays }
      }}
      actions={{
        saveReminders: () => void saveReminders(),
        dismissReminder: (_event, id) => void dismissReminder(Number(id))
      }}
    />
  ) : (
    <section className="dialog-section" data-section="reminders">
      <h3>{t('reminders.title')}</h3>
      <p className="dialog-hint">{t('reminders.hint')}</p>
      <label className="check-row">
        <input type="checkbox" checked={reminderEnabled} onChange={(event) => setReminderEnabled(event.target.checked)} />
        {t('reminders.enabled')}
      </label>
      <label className="field"><span>{t('reminders.days')}</span><input type="number" min={1} max={30} value={reminderDays} onChange={(event) => setReminderDays(event.target.value)} /></label>
      <div className="rule-inline"><button type="button" className="primary-button" disabled={reminderBusy} onClick={() => void saveReminders()}>{reminderBusy ? t('common.loading') : t('reminders.save')}</button></div>
      <h4>{t('reminders.waiting')}</h4>
      {reminders.length === 0 ? <p className="dialog-hint">{t('reminders.empty')}</p> : null}
      {reminders.map((item) => (
        <div className="reminder-row" key={item.id}>
          <div className="reminder-main">
            <strong>{item.subject || t('list.no_subject')}</strong>
            <span className="reminder-meta">{t('reminders.meta', { recipients: item.recipients, days: item.days })}</span>
          </div>
          {!item.reminded ? <button type="button" className="ghost-button" onClick={() => void dismissReminder(item.id)}>{t('reminders.dismiss')}</button> : <span className="reminder-done">{t('reminders.shown')}</span>}
        </div>
      ))}
    </section>
  )


}

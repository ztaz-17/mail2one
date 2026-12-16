import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { ApiError, api, type MailTemplate } from '../../lib/api'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface Props { onMessage: (message: string) => void }

// Раздел «Шаблоны»: заготовки текста для композера.
export function SettingsTemplatesSection({ onMessage }: Props) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [mailTemplates, setMailTemplates] = useState<MailTemplate[]>([])
  const [templateBusy, setTemplateBusy] = useState(false)

  useEffect(() => {
    void api.templates().then((data) => setMailTemplates(data.templates)).catch(() => undefined)
  }, [])

  const updateTemplate = (id: string, patch: Partial<MailTemplate>) => {
    setMailTemplates((prev) => prev.map((item) => (item.id === id ? { ...item, ...patch } : item)))
  }

  const addTemplate = () => {
    setMailTemplates((prev) => [...prev, { id: 'new-' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6), title: '', body: '' }])
  }

  const removeTemplate = (id: string) => {
    setMailTemplates((prev) => prev.filter((item) => item.id !== id))
  }

  const persistTemplates = async () => {
    setTemplateBusy(true)
    try {
      const result = await api.saveTemplates(mailTemplates)
      setMailTemplates(result.templates)
      onMessage(t('templates.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setTemplateBusy(false)
    }
  }

  return templates['settings-templates'] ? (
    <ThemeTemplate
      html={templates['settings-templates']}
      t={t}
      data={{
        templates: mailTemplates.map((item) => ({ id: item.id, title: item.title, body: item.body })),
        templatesEmpty: mailTemplates.length === 0,
        templateBusy,
        templateSaveLabel: templateBusy ? t('common.loading') : t('templates.save')
      }}
      actions={{
        addTemplate: () => addTemplate(),
        removeTemplate: (_event, id) => removeTemplate(id),
        saveTemplates: () => void persistTemplates(),
        changeTemplateTitle: (event, id) => updateTemplate(id, { title: (event.target as HTMLInputElement).value }),
        changeTemplateBody: (event, id) => updateTemplate(id, { body: (event.target as HTMLTextAreaElement).value })
      }}
    />
  ) : (
    <section className="dialog-section" data-section="templates">
      <h3>{t('templates.title')}</h3>
      <p className="dialog-hint">{t('templates.hint')}</p>
      {mailTemplates.length === 0 ? <p className="dialog-hint">{t('templates.empty')}</p> : null}
      {mailTemplates.map((item) => (
        <div className="signature-row" key={item.id}>
          <div className="signature-row-head">
            <input value={item.title} onChange={(event) => updateTemplate(item.id, { title: event.target.value })} placeholder={t('templates.name')} />
            <button type="button" className="icon-button" onClick={() => removeTemplate(item.id)} aria-label={t('actions.remove')}><Icon name="trash" size={15} /></button>
          </div>
          <textarea rows={4} value={item.body} onChange={(event) => updateTemplate(item.id, { body: event.target.value })} placeholder={t('templates.body')} />
        </div>
      ))}
      <div className="rule-inline">
        <button type="button" className="ghost-button" onClick={() => addTemplate()}>{t('templates.add')}</button>
        <button type="button" className="primary-button" disabled={templateBusy} onClick={() => void persistTemplates()}>
          {templateBusy ? t('common.loading') : t('templates.save')}
        </button>
      </div>
    </section>
  )


}

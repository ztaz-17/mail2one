import { useCallback, useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { api } from '../../lib/api'
import type { Account, Folder, Label, Rule, RulePreview } from '../../lib/api'
import { labelDisplayName } from '../../lib/labels'

interface RulesPageProps {
  accounts: Account[]
  labels: Label[]
  folders: Folder[]
  onClose: () => void
  onMessage: (message: string) => void
}

interface Draft {
  id?: number
  name: string
  enabled: boolean
  accountID: number
  stop: boolean
  from: string
  subject: string
  text: string
  attach: string // any | yes | no
  actions: Array<{ type: string; label_id: number; folder_id: number }>
}

const ACTION_TYPES = [
  'label_add',
  'label_remove',
  'move',
  'trash',
  'mark_read',
  'mark_unread',
  'star',
  'unstar'
]

function emptyDraft(): Draft {
  return {
    name: '',
    enabled: false,
    accountID: 0,
    stop: false,
    from: '',
    subject: '',
    text: '',
    attach: 'any',
    actions: [{ type: 'mark_read', label_id: 0, folder_id: 0 }]
  }
}

function draftFromRule(rule: Rule): Draft {
  return {
    id: rule.id,
    name: rule.name,
    enabled: rule.enabled,
    accountID: rule.account_id,
    stop: rule.stop,
    from: rule.conditions.from,
    subject: rule.conditions.subject,
    text: rule.conditions.text,
    attach: rule.conditions.has_attach == null ? 'any' : rule.conditions.has_attach ? 'yes' : 'no',
    actions: rule.actions.map((action) => ({
      type: action.type,
      label_id: action.label_id ?? 0,
      folder_id: action.folder_id ?? 0
    }))
  }
}

/** Правила: список, редактор, предпросмотр и запуск по локальной копии. */
export function RulesPage({ accounts, labels, folders, onClose, onMessage }: RulesPageProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [rules, setRules] = useState<Rule[]>([])
  const [loading, setLoading] = useState(true)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [preview, setPreview] = useState<{ id: number; data: RulePreview } | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const result = await api.rules()
      setRules(result.rules)
    } catch {
      onMessage(t('common.error'))
    } finally {
      setLoading(false)
    }
  }, [onMessage, t])

  useEffect(() => {
    void load()
  }, [load])

  const folderName = (folderID: number): string => {
    const folder = folders.find((item) => item.id === folderID)
    if (!folder) return '?'
    return folder.account_email ? folder.account_email + ': ' + folder.name : folder.name
  }

  const labelName = (labelID: number): string => {
    const label = labels.find((item) => item.id === labelID)
    return label ? labelDisplayName(label, t) : '?'
  }

  const actionLabel = (action: Rule['actions'][number]): string => {
    let base = t('rules.action.' + action.type)
    if (base === 'rules.action.' + action.type) base = action.type
    if (action.type === 'label_add' || action.type === 'label_remove') base += ': ' + labelName(action.label_id ?? 0)
    if (action.type === 'move') base += ': ' + folderName(action.folder_id ?? 0)
    return base
  }

  const conditionSummary = (rule: Rule): string => {
    const parts: string[] = []
    if (rule.account_id > 0) {
      const account = accounts.find((item) => item.id === rule.account_id)
      if (account) parts.push(account.email)
    }
    if (rule.conditions.from) parts.push(t('rules.from') + ': ' + rule.conditions.from)
    if (rule.conditions.subject) parts.push(t('rules.subject') + ': ' + rule.conditions.subject)
    if (rule.conditions.text) parts.push(t('rules.text') + ': ' + rule.conditions.text)
    if (rule.conditions.has_attach != null) {
      parts.push(t('rules.has_attach') + ': ' + (rule.conditions.has_attach ? t('rules.yes') : t('rules.no')))
    }
    return parts.length > 0 ? parts.join(' · ') : t('rules.none_conditions')
  }

  const save = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!draft || busy) return
    if (!draft.name.trim()) return
    if (draft.actions.length === 0) {
      onMessage(t('rules.empty_actions'))
      return
    }
    setBusy(true)
    const payload = {
      name: draft.name.trim(),
      enabled: draft.enabled,
      account_id: draft.accountID,
      stop: draft.stop,
      conditions: {
        from: draft.from.trim(),
        subject: draft.subject.trim(),
        text: draft.text.trim(),
        has_attach: draft.attach === 'any' ? null : draft.attach === 'yes'
      },
      actions: draft.actions.map((action) => ({
        type: action.type,
        label_id: action.type.startsWith('label_') ? action.label_id : 0,
        folder_id: action.type === 'move' ? action.folder_id : 0
      }))
    }
    try {
      if (draft.id) {
        await api.updateRule(draft.id, payload)
        onMessage(t('rules.saved'))
      } else {
        await api.createRule(payload)
        onMessage(t('rules.created'))
      }
      setDraft(null)
      setPreview(null)
      await load()
    } catch {
      onMessage(t('common.error'))
    } finally {
      setBusy(false)
    }
  }

  const toggle = async (rule: Rule, enabled: boolean) => {
    try {
      await api.setRuleEnabled(rule.id, enabled)
      setRules((current) => current.map((item) => (item.id === rule.id ? { ...item, enabled } : item)))
    } catch {
      onMessage(t('common.error'))
    }
  }

  const remove = async (rule: Rule) => {
    if (!window.confirm(t('rules.delete') + ': ' + rule.name + '?')) return
    try {
      await api.deleteRule(rule.id)
      onMessage(t('rules.deleted'))
      setPreview(null)
      await load()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const moveRule = async (rule: Rule, direction: -1 | 1) => {
    const index = rules.findIndex((item) => item.id === rule.id)
    const target = index + direction
    if (index < 0 || target < 0 || target >= rules.length) return
    const next = [...rules]
    ;[next[index], next[target]] = [next[target], next[index]]
    setRules(next)
    try {
      await api.reorderRules(next.map((item) => item.id))
    } catch {
      onMessage(t('common.error'))
      await load()
    }
  }

  const showPreview = async (rule: Rule) => {
    try {
      const data = await api.previewRule(rule.id)
      setPreview({ id: rule.id, data })
    } catch {
      onMessage(t('common.error'))
    }
  }

  const apply = async (rule: Rule) => {
    if (!window.confirm(t('rules.confirm_apply'))) return
    try {
      const result = await api.applyRule(rule.id)
      onMessage(t('rules.applied', { count: result.applied }))
      setPreview(null)
      await load()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const updateAction = (index: number, patch: Partial<Draft['actions'][number]>) => {
    setDraft((current) => {
      if (!current) return current
      const actions = current.actions.map((item, i) => (i === index ? { ...item, ...patch } : item))
      return { ...current, actions }
    })
  }

  const displayName = (label: Label): string => label.name || t('label.' + (label.system_key ?? ''))

  const ruleEditor = draft ? (
          <form className="rule-form" onSubmit={save}>
            <label className="field">
              <span>{t('rules.name')}</span>
              <input
                value={draft.name}
                onChange={(event) => setDraft({ ...draft, name: event.target.value })}
                required
              />
            </label>
            <div className="rule-inline">
              <label className="check-row">
                <input
                  type="checkbox"
                  checked={draft.enabled}
                  onChange={(event) => setDraft({ ...draft, enabled: event.target.checked })}
                />
                {t('rules.enabled')}
              </label>
              <label className="check-row">
                <input
                  type="checkbox"
                  checked={draft.stop}
                  onChange={(event) => setDraft({ ...draft, stop: event.target.checked })}
                />
                {t('rules.stop')}
              </label>
              <select
                value={draft.accountID}
                aria-label={t('rules.account')}
                onChange={(event) => setDraft({ ...draft, accountID: Number(event.target.value) })}
              >
                <option value={0}>{t('rules.all_accounts')}</option>
                {accounts.map((account) => (
                  <option key={account.id} value={account.id}>{account.email}</option>
                ))}
              </select>
            </div>

            <fieldset className="rule-fields">
              <legend>{t('rules.conditions')}</legend>
              <div className="rule-inline">
                <input
                  placeholder={t('rules.from')}
                  value={draft.from}
                  onChange={(event) => setDraft({ ...draft, from: event.target.value })}
                />
                <input
                  placeholder={t('rules.subject')}
                  value={draft.subject}
                  onChange={(event) => setDraft({ ...draft, subject: event.target.value })}
                />
                <input
                  placeholder={t('rules.text')}
                  value={draft.text}
                  onChange={(event) => setDraft({ ...draft, text: event.target.value })}
                />
                <select
                  value={draft.attach}
                  aria-label={t('rules.has_attach')}
                  onChange={(event) => setDraft({ ...draft, attach: event.target.value })}
                >
                  <option value="any">{t('rules.any')}</option>
                  <option value="yes">{t('rules.yes')}</option>
                  <option value="no">{t('rules.no')}</option>
                </select>
              </div>
            </fieldset>

            <fieldset className="rule-fields">
              <legend>{t('rules.actions')}</legend>
              {draft.actions.map((action, index) => (
                <div className="rule-action-row" key={index}>
                  <select
                    value={action.type}
                    onChange={(event) => updateAction(index, {
                      type: event.target.value,
                      label_id: event.target.value.startsWith('label_') ? action.label_id : 0,
                      folder_id: event.target.value === 'move' ? action.folder_id : 0
                    })}
                  >
                    {ACTION_TYPES.map((type) => (
                      <option key={type} value={type}>{t('rules.action.' + type)}</option>
                    ))}
                  </select>
                  {action.type.startsWith('label_') ? (
                    <select
                      value={action.label_id}
                      onChange={(event) => updateAction(index, { label_id: Number(event.target.value) })}
                    >
                      <option value={0}>—</option>
                      {labels.map((label) => (
                        <option key={label.id} value={label.id}>{labelDisplayName(label, t)}</option>
                      ))}
                    </select>
                  ) : null}
                  {action.type === 'move' ? (
                    <select
                      value={action.folder_id}
                      onChange={(event) => updateAction(index, { folder_id: Number(event.target.value) })}
                    >
                      <option value={0}>—</option>
                      {folders.map((folder) => (
                        <option key={folder.id} value={folder.id}>{folderName(folder.id)}</option>
                      ))}
                    </select>
                  ) : null}
                  <button
                    type="button"
                    className="icon-button"
                    aria-label={t('rules.remove_action')}
                    onClick={() => setDraft({
                      ...draft,
                      actions: draft.actions.filter((_, i) => i !== index)
                    })}
                  >
                    <Icon name="x" size={14} />
                  </button>
                </div>
              ))}
              <button
                type="button"
                className="ghost-button"
                onClick={() => setDraft({
                  ...draft,
                  actions: [...draft.actions, { type: 'mark_read', label_id: 0, folder_id: 0 }]
                })}
              >
                {t('rules.add_action')}
              </button>
            </fieldset>

            <footer className="dialog-foot">
              <button type="button" className="ghost-button" onClick={() => setDraft(null)}>
                {t('rules.cancel')}
              </button>
              <button type="submit" className="primary-button" disabled={busy}>
                {busy ? t('common.loading') : t('rules.save')}
              </button>
            </footer>
          </form>
  ) : null

  const ruleEditorNode = draft && templates['rule-editor'] ? (
    <ThemeTemplate
      html={templates['rule-editor']}
      t={t}
      data={{
        name: draft.name,
        enabled: draft.enabled,
        stop: draft.stop,
        accountID: String(draft.accountID ?? 0),
        from: draft.from,
        subject: draft.subject,
        text: draft.text,
        attach: draft.attach || 'any',
        fromPlaceholder: t('rules.from'),
        subjectPlaceholder: t('rules.subject'),
        textPlaceholder: t('rules.text'),
        accounts: accounts.map((account) => ({ id: account.id, email: account.email })),
        actionTypes: ACTION_TYPES.map((type) => ({ optValue: type, optLabel: t('rules.action.' + type) })),
        labelOptions: labels.map((label) => ({ optValue: label.id, optLabel: displayName(label) })),
        folderOptions: folders.map((folder) => ({ optValue: folder.id, optLabel: folderName(folder.id) })),
        actionRows: draft.actions.map((action, index) => ({
          index,
          type: action.type,
          labelID: action.label_id,
          folderID: action.folder_id,
          isLabel: action.type.startsWith('label_'),
          isMove: action.type === 'move'
        })),
        busy,
        saveLabel: busy ? t('common.loading') : t('rules.save')
      }}
      models={{
        name: { value: draft.name, onChange: (value) => setDraft({ ...draft, name: value }) },
        enabled: { value: 'false', onChange: (value) => setDraft({ ...draft, enabled: value === 'true' }) },
        stop: { value: 'false', onChange: (value) => setDraft({ ...draft, stop: value === 'true' }) },
        accountID: { value: String(draft.accountID ?? 0), onChange: (value) => setDraft({ ...draft, accountID: Number(value) }) },
        from: { value: draft.from, onChange: (value) => setDraft({ ...draft, from: value }) },
        subject: { value: draft.subject, onChange: (value) => setDraft({ ...draft, subject: value }) },
        text: { value: draft.text, onChange: (value) => setDraft({ ...draft, text: value }) }
      }}
      actions={{
        save: (event) => void save(event as React.FormEvent),
        cancelEdit: () => setDraft(null),
        addAction: () => setDraft({ ...draft, actions: [...draft.actions, { type: 'mark_read', label_id: 0, folder_id: 0 }] }),
        removeAction: (_event, index) => setDraft({ ...draft, actions: draft.actions.filter((_, i) => i !== Number(index)) }),
        changeAttach: (event) => setDraft({ ...draft, attach: (event.target as HTMLSelectElement).value }),
        changeActionType: (event, index) => {
          const i = Number(index)
          const action = draft.actions[i]
          if (!action) return
          const type = (event.target as HTMLSelectElement).value
          updateAction(i, {
            type,
            label_id: type.startsWith('label_') ? action.label_id : 0,
            folder_id: type === 'move' ? action.folder_id : 0
          })
        },
        changeLabel: (event, index) => updateAction(Number(index), { label_id: Number((event.target as HTMLSelectElement).value) }),
        changeFolder: (event, index) => updateAction(Number(index), { folder_id: Number((event.target as HTMLSelectElement).value) })
      }}
    />
  ) : ruleEditor

  if (templates.rules) {
    const previewSamples = preview
      ? preview.data.samples.slice(0, 5).map((sample) => ({ id: sample.id, subject: sample.subject || t('list.no_subject') }))
      : []
    return (
      <ThemeTemplate
        html={templates.rules}
        t={t}
        data={{
          editing: Boolean(draft),
          subtitle: t('rules.subtitle'),
          title: draft ? (draft.id ? t('rules.edit') : t('rules.create')) : t('rules.title'),
          loading,
          empty: !loading && rules.length === 0,
          rules: rules.map((rule, index) => ({
            id: rule.id,
            name: rule.name,
            enabled: rule.enabled,
            canUp: index > 0,
            canDown: index < rules.length - 1,
            moveUpLabel: t('rules.move_up'),
            moveDownLabel: t('rules.move_down'),
            conditionSummary: conditionSummary(rule),
            actionsSummary: rule.actions.map((action) => actionLabel(action)).join(' · '),
            hasPreview: Boolean(preview && preview.id === rule.id),
            previewText: preview && preview.id === rule.id ? t('rules.matches', { count: preview.data.matches }) : '',
            previewSamples: preview && preview.id === rule.id ? previewSamples : []
          }))
        }}
        actions={{
          close: () => onClose(),
          create: () => setDraft(emptyDraft()),
          toggleRule: (event, id) => {
            const rule = rules.find((item) => item.id === Number(id))
            if (rule) void toggle(rule, (event.target as HTMLInputElement).checked)
          },
          previewRule: (_event, id) => {
            const rule = rules.find((item) => item.id === Number(id))
            if (rule) void showPreview(rule)
          },
          editRule: (_event, id) => {
            const rule = rules.find((item) => item.id === Number(id))
            if (rule) setDraft(draftFromRule(rule))
          },
          deleteRule: (_event, id) => {
            const rule = rules.find((item) => item.id === Number(id))
            if (rule) void remove(rule)
          },
          moveRuleUp: (_event, id) => {
            const rule = rules.find((item) => item.id === Number(id))
            if (rule) void moveRule(rule, -1)
          },
          moveRuleDown: (_event, id) => {
            const rule = rules.find((item) => item.id === Number(id))
            if (rule) void moveRule(rule, 1)
          },
          applyRule: (_event, id) => {
            const rule = rules.find((item) => item.id === Number(id))
            if (rule) void apply(rule)
          }
        }}
        slots={{ editor: ruleEditorNode }}
      />
    )
  }

  return (
    <div className="settings-page rules-page">
      <header className="settings-page-head">
        <div className="settings-page-top">
          <div className="settings-page-titles">
            <h1>{draft ? (draft.id ? t('rules.edit') : t('rules.create')) : t('rules.title')}</h1>
            <p>{t('rules.subtitle')}</p>
          </div>
          <button type="button" className="ghost-button settings-back" onClick={onClose}>
            {t('actions.back_to_mail')}
          </button>
        </div>
      </header>
      <div className="settings-page-scroll">
        <div className="settings-content rules-content">
          {draft ? ruleEditor : (
            <>
              <div className="rules-toolbar">
                <button type="button" className="primary-button" onClick={() => setDraft(emptyDraft())}>
                  {t('rules.create')}
                </button>
              </div>
              {loading ? <p className="dialog-hint">{t('common.loading')}</p> : null}
              {!loading && rules.length === 0 ? <p className="dialog-hint">{t('rules.no_rules')}</p> : null}
              <ul className="rules-list">
                {rules.map((rule) => (
                  <li className="rule-row" key={rule.id}>
                    <div className="rule-row-head">
                      <label className="check-row">
                        <input
                          type="checkbox"
                          checked={rule.enabled}
                          onChange={(event) => void toggle(rule, event.target.checked)}
                        />
                        <strong>{rule.name}</strong>
                      </label>
                      <div className="rule-row-actions">
                        <button type="button" className="ghost-button" onClick={() => void showPreview(rule)}>
                          {t('rules.preview')}
                        </button>
                        <button type="button" className="ghost-button" onClick={() => setDraft(draftFromRule(rule))}>
                          {t('rules.edit')}
                        </button>
                        <button type="button" className="icon-button" aria-label={t('rules.delete')} onClick={() => void remove(rule)}>
                          <Icon name="trash" size={15} />
                        </button>
                      </div>
                    </div>
                    <div className="rule-row-summary">{conditionSummary(rule)}</div>
                    <div className="rule-row-summary">
                      {rule.actions.map((action) => actionLabel(action)).join(' · ')}
                    </div>
                    {preview && preview.id === rule.id ? (
                      <div className="rule-preview">
                        <p className="dialog-hint">{t('rules.matches', { count: preview.data.matches })}</p>
                        <ul className="rule-preview-list">
                          {preview.data.samples.slice(0, 5).map((sample) => (
                            <li key={sample.id}>{sample.subject || t('list.no_subject')}</li>
                          ))}
                        </ul>
                        <button type="button" className="primary-button" onClick={() => void apply(rule)}>
                          {t('rules.apply')}
                        </button>
                      </div>
                    ) : null}
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      </div>
    </div>
  )
}

import type { IconName } from '../components/icons'
import type { Label, VirtualRules } from './api'
import { labelDisplayName } from './labels'

const roleIcons: Record<string, IconName> = {
  inbox: 'inbox',
  sent: 'send',
  drafts: 'file',
  archive: 'folder',
  junk: 'alert',
  trash: 'trash'
}

/** Иконка общей папки для дерева и настроек. */
export function virtualIcon(rules: VirtualRules): IconName {
  if (rules.flagged) return 'star'
  if (rules.unread) return 'mail'
  if (rules.has_attach) return 'paperclip'
  if (rules.snoozed) return 'calendar'
  if (rules.role) return roleIcons[rules.role] ?? 'folder'
  if (rules.scope === 'inbox') return 'inbox'
  if (rules.scope === 'any') return 'folder'
  return 'search'
}

const presetIcons: Record<string, IconName> = {
  all: 'inbox',
  unread: 'mail',
  important: 'star',
  spam: 'alert',
  trash: 'trash',
  snoozed: 'calendar'
}

export function presetIcon(id: string): IconName {
  return presetIcons[id] ?? 'search'
}

const presetRules: Record<string, VirtualRules> = {
  all: { scope: 'inbox', unread: false, flagged: false, has_attach: false, label_ids: [], text: '', account_id: 0, role: '', snoozed: false },
  unread: { scope: 'all', unread: true, flagged: false, has_attach: false, label_ids: [], text: '', account_id: 0, role: '', snoozed: false },
  important: { scope: 'all', unread: false, flagged: true, has_attach: false, label_ids: [], text: '', account_id: 0, role: '', snoozed: false },
  spam: { scope: 'any', unread: false, flagged: false, has_attach: false, label_ids: [], text: '', account_id: 0, role: 'junk', snoozed: false },
  trash: { scope: 'any', unread: false, flagged: false, has_attach: false, label_ids: [], text: '', account_id: 0, role: 'trash', snoozed: false },
  snoozed: { scope: 'all', unread: false, flagged: false, has_attach: false, label_ids: [], text: '', account_id: 0, role: '', snoozed: true }
}

export function presetSummary(id: string, t: (key: string) => string): string {
  const rules = presetRules[id]
  return rules ? virtualSummary(rules, [], t) : ''
}

/** Короткое описание условий общей папки для настроек. */
export function virtualSummary(rules: VirtualRules, labels: Label[], t: (key: string) => string): string {
  const parts: string[] = []
  if (rules.role) {
    const key = 'folder.' + rules.role
    const label = t(key)
    parts.push(label === key ? rules.role : label)
  } else {
    parts.push(t('virtual.scope.' + (rules.scope || 'all')))
  }
  if (rules.unread) parts.push(t('virtual.only_unread'))
  if (rules.flagged) parts.push(t('virtual.only_flagged'))
  if (rules.has_attach) parts.push(t('virtual.only_attach'))
  if (rules.snoozed) parts.push(t('virtual.only_snoozed'))
  if (rules.label_ids?.length) {
    const names = rules.label_ids
      .map((id) => labels.find((label) => label.id === id))
      .filter((label): label is Label => Boolean(label))
      .map((label) => labelDisplayName(label, t))
    if (names.length > 0) parts.push(t('virtual.label') + ': ' + names.join(', '))
  }
  if (rules.text.trim()) parts.push('«' + rules.text.trim() + '»')
  return parts.join(' · ')
}

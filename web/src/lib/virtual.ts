import type { IconName } from '../components/icons'
import type { Account, Label, VirtualRules } from './api'
import { labelDisplayName } from './labels'

const roleIcons: Record<string, IconName> = {
  inbox: 'inbox',
  sent: 'send',
  drafts: 'file',
  archive: 'folder',
  junk: 'alert',
  trash: 'trash',
  other: 'folder'
}

export const VIRTUAL_ROLE_ORDER = ['inbox', 'sent', 'drafts', 'archive', 'junk', 'trash', 'other'] as const

export function virtualRoleIcon(role: string): IconName {
  return roleIcons[role] ?? 'folder'
}

/** Новые поля правил с запасным чтением старых сохранённых папок. */
export function virtualRuleGroups(rules: VirtualRules): {
  state: string
  flagged: string
  attach: string
  roles: string[]
  accounts: number[]
  labels: number[]
} {
  let roles = rules.roles ?? []
  if (roles.length === 0) {
    if (rules.role) roles = [rules.role]
    else if (rules.scope === 'inbox') roles = ['inbox']
    else if (rules.scope === 'all') roles = ['inbox', 'archive', 'other']
  }
  let accounts = rules.account_ids ?? []
  if (accounts.length === 0 && rules.account_id) accounts = [rules.account_id]
  return {
    state: rules.state || (rules.unread ? 'unread' : ''),
    flagged: rules.flagged_state || (rules.flagged ? 'yes' : ''),
    attach: rules.attach_state || (rules.has_attach ? 'yes' : ''),
    roles,
    accounts,
    labels: rules.label_ids ?? []
  }
}

/** Иконка общей папки для дерева и настроек. */
export function virtualIcon(rules: VirtualRules): IconName {
  const r = virtualRuleGroups(rules)
  if (r.flagged === 'yes') return 'star'
  if (r.state === 'unread') return 'mail'
  if (r.attach === 'yes') return 'paperclip'
  if (rules.snoozed) return 'calendar'
  // Если выбрано несколько ролей, берём главную: «Входящие + Другие папки»
  // остаются входящими, а не превращаются в безликую папку.
  for (const role of ['inbox', 'sent', 'drafts', 'junk', 'trash', 'archive', 'other']) {
    if (r.roles.includes(role)) return virtualRoleIcon(role)
  }
  if (r.labels.length > 0) return 'tag'
  return 'folder'
}

/** Короткое описание условий общей папки для настроек. */
export function virtualSummary(
  rules: VirtualRules,
  labels: Label[],
  accounts: Account[],
  t: (key: string) => string
): string {
  const r = virtualRuleGroups(rules)
  const parts: string[] = []
  if (rules.snoozed) parts.push(t('virtual.only_snoozed'))
  if (r.state === 'read') parts.push(t('virtual.summary.read'))
  if (r.state === 'unread') parts.push(t('virtual.summary.unread'))
  if (r.flagged === 'yes') parts.push(t('virtual.summary.starred'))
  if (r.flagged === 'no') parts.push(t('virtual.summary.plain'))
  if (r.attach === 'yes') parts.push(t('virtual.summary.with_attach'))
  if (r.attach === 'no') parts.push(t('virtual.summary.without_attach'))
  if (r.roles.length > 0) {
    const names = r.roles.map((role) => t('folder.' + role))
    parts.push(t('virtual.summary.roles') + ': ' + names.join(', '))
  }
  if (r.accounts.length > 0) {
    const emails = r.accounts
      .map((id) => accounts.find((account) => account.id === id)?.email)
      .filter((email): email is string => Boolean(email))
    if (emails.length > 0) parts.push(t('virtual.summary.accounts') + ': ' + emails.join(', '))
  }
  if (r.labels.length > 0) {
    const names = r.labels
      .map((id) => labels.find((label) => label.id === id))
      .filter((label): label is Label => Boolean(label))
      .map((label) => labelDisplayName(label, t))
    if (names.length > 0) parts.push(t('virtual.summary.labels') + ': ' + names.join(', '))
  }
  if (parts.length === 0) return t('virtual.summary.all')
  return parts.join(' · ')
}

import { useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/icons'
import type { IconName } from '../../components/icons'
import type { Account, Folder, Label, VirtualFolder } from '../../lib/api'
import { api } from '../../lib/api'
import { useI18n } from '../../i18n'
import { COLOR_PRESETS, colorHex } from '../../lib/colors'
import { labelDisplayName, userLabels } from '../../lib/labels'
import { VIRTUAL_ROLE_ORDER, virtualIcon, virtualRoleIcon, virtualRuleGroups, virtualSummary } from '../../lib/virtual'

interface VirtualFoldersSectionProps {
  accounts: Account[]
  folders: Folder[]
  labels: Label[]
  virtualFolders: VirtualFolder[]
  onMessage: (message: string) => void
  onVirtualChanged: () => void
}

type MenuKey = 'roles' | 'accounts' | 'labels' | null

interface FilterOption {
  id: string
  label: string
  icon?: IconName
  color?: string
  count?: number
}

interface FilterDropdownProps {
  label: string
  placeholder: string
  options: FilterOption[]
  selected: string[]
  open: boolean
  emptyText?: string
  removeLabel: string
  clearLabel: string
  onToggle: () => void
  onPick: (id: string) => void
  onRemove: (id: string) => void
  onClear: () => void
}

/** Компактный выпадающий фильтр: выбранное — чипсы с крестиком, в меню — галочки. */
function FilterDropdown({
  label,
  placeholder,
  options,
  selected,
  open,
  emptyText,
  removeLabel,
  clearLabel,
  onToggle,
  onPick,
  onRemove,
  onClear
}: FilterDropdownProps) {
  const chosen = selected
    .map((id) => options.find((option) => option.id === id))
    .filter((option): option is FilterOption => Boolean(option))

  const chip = (option: FilterOption) => (
    <span className="vf-chip" key={option.id}>
      {option.color ? <span className="vf-dot" style={{ background: option.color }} aria-hidden="true" /> : null}
      {option.icon ? <Icon name={option.icon} size={13} /> : null}
      <span className="vf-chip-label">{option.label}</span>
      <button
        type="button"
        className="vf-chip-x"
        aria-label={option.label + ': ' + removeLabel}
        onClick={(event) => {
          event.stopPropagation()
          onRemove(option.id)
        }}
      >
        <Icon name="x" size={11} />
      </button>
    </span>
  )

  return (
    <div className="vf-row">
      <span className="vf-row-label">{label}</span>
      <div className={'vf-dropdown' + (open ? ' is-open' : '')}>
        <div className="vf-control" onClick={onToggle}>
          <div className="vf-chips">
            {chosen.length === 0 ? (
              <span className="vf-placeholder">{placeholder}</span>
            ) : (
              chosen.map((option) => chip(option))
            )}
          </div>
          <button
            type="button"
            className="vf-toggle"
            aria-expanded={open}
            aria-label={label}
            onClick={(event) => {
              event.stopPropagation()
              onToggle()
            }}
          >
            <Icon name="chevron-down" size={15} />
          </button>
        </div>
        {open ? (
          <div className="vf-menu" role="listbox" aria-multiselectable>
            {options.length === 0 ? <div className="vf-menu-empty">{emptyText || placeholder}</div> : null}
            {options.map((option) => {
              const on = selected.includes(option.id)
              return (
                <button
                  type="button"
                  key={option.id}
                  role="option"
                  aria-selected={on}
                  className={'vf-option' + (on ? ' is-on' : '')}
                  onClick={() => onPick(option.id)}
                >
                  <span className="vf-check" aria-hidden="true">{on ? <Icon name="check" size={13} /> : null}</span>
                  {option.color ? <span className="vf-dot" style={{ background: option.color }} aria-hidden="true" /> : null}
                  {option.icon ? <span className="vf-opt-icon" aria-hidden="true"><Icon name={option.icon} size={15} /></span> : null}
                  <span className="vf-opt-label">{option.label}</span>
                  {option.count ? <span className="vf-opt-count">{option.count}</span> : null}
                </button>
              )
            })}
            {selected.length > 0 ? (
              <button type="button" className="vf-menu-clear" onClick={onClear}>
                {clearLabel}
              </button>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  )
}

/** Общие папки: компактный фильтр с выпадающими группами и список запросов. */
export function VirtualFoldersSection({
  accounts,
  folders,
  labels,
  virtualFolders,
  onMessage,
  onVirtualChanged
}: VirtualFoldersSectionProps) {
  const { t } = useI18n()
  const [name, setName] = useState('')
  const [unreadOnly, setUnreadOnly] = useState(false)
  const [importantOnly, setImportantOnly] = useState(false)
  const [attachOnly, setAttachOnly] = useState(false)
  const [roles, setRoles] = useState<string[]>([])
  const [accountIds, setAccountIds] = useState<number[]>([])
  const [labelIds, setLabelIds] = useState<number[]>([])
  const [images, setImages] = useState<'' | 'immediate' | 'on_demand'>('')
  const [editingId, setEditingId] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [openMenu, setOpenMenu] = useState<MenuKey>(null)
  const [formOpen, setFormOpen] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    if (!openMenu) return
    const onDown = (event: MouseEvent) => {
      const target = event.target as Element | null
      if (!target?.closest('.vf-dropdown')) setOpenMenu(null)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpenMenu(null)
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [openMenu])

  useEffect(() => {
    if (!formOpen) return
    formRef.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  }, [formOpen, editingId])

  const reset = () => {
    setFormOpen(false)
    setEditingId(null)
    setName('')
    setUnreadOnly(false)
    setImportantOnly(false)
    setAttachOnly(false)
    setRoles([])
    setAccountIds([])
    setLabelIds([])
    setImages('')
    setOpenMenu(null)
  }

  const openCreate = () => {
    reset()
    setFormOpen(true)
  }

  const startEdit = (item: VirtualFolder) => {
    const groups = virtualRuleGroups(item.rules)
    setFormOpen(true)
    setEditingId(item.id)
    setName(item.name ?? '')
    setUnreadOnly(groups.state === 'unread')
    setImportantOnly(groups.flagged === 'yes')
    setAttachOnly(groups.attach === 'yes')
    setRoles(groups.roles)
    setAccountIds(groups.accounts)
    setLabelIds(groups.labels)
    setImages(item.rules.images ?? '')
    setOpenMenu(null)
  }

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    const trimmed = name.trim()
    if (!trimmed || busy) return
    setBusy(true)
    const payload = {
      name: trimmed,
      state: unreadOnly ? 'unread' : '',
      flagged_state: importantOnly ? 'yes' : '',
      attach_state: attachOnly ? 'yes' : '',
      roles,
      account_ids: accountIds,
      label_ids: labelIds,
      images
    }
    try {
      if (editingId) {
        await api.updateVirtualFolder(editingId, payload)
        onMessage(t('virtual.saved'))
      } else {
        await api.createVirtualFolder(payload)
        onMessage(t('virtual.created'))
      }
      reset()
      onVirtualChanged()
    } catch {
      onMessage(t('common.error'))
    } finally {
      setBusy(false)
    }
  }

  const removeVirtual = async (item: VirtualFolder) => {
    if (!window.confirm(t('virtual.delete') + ': ' + (item.name ?? item.id) + '?')) return
    try {
      await api.deleteVirtualFolder(item.id)
      onMessage(t('virtual.deleted'))
      if (editingId === item.id) reset()
      onVirtualChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const moveVirtual = async (id: string, delta: number) => {
    const index = virtualFolders.findIndex((item) => item.id === id)
    const target = index + delta
    if (index < 0 || target < 0 || target >= virtualFolders.length) return
    const ids = virtualFolders.map((item) => item.id)
    const [moved] = ids.splice(index, 1)
    ids.splice(target, 0, moved)
    try {
      await api.reorderVirtualFolders(ids)
      onVirtualChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const toggleMenu = (key: Exclude<MenuKey, null>) => setOpenMenu((prev) => (prev === key ? null : key))


  const roleOptions: FilterOption[] = VIRTUAL_ROLE_ORDER.map((role) => ({
    id: role,
    label: t('folder.' + role),
    icon: virtualRoleIcon(role),
    count: folders
      .filter((folder) => !accountIds.length || accountIds.includes(folder.account_id))
      .filter((folder) => (folder.role || '') === (role === 'other' ? '' : role))
      .reduce((sum, folder) => sum + folder.total, 0)
  }))
  const accountOptions: FilterOption[] = accounts.map((account) => ({
    id: String(account.id),
    label: account.email,
    color: account.color || COLOR_PRESETS[0].hex
  }))
  const labelOptions: FilterOption[] = userLabels(labels).map((label) => ({
    id: String(label.id),
    label: labelDisplayName(label, t),
    color: colorHex(label.color)
  }))

  const picking: Record<Exclude<MenuKey, null>, (id: string) => void> = {
    roles: (id) => setRoles((prev) => (prev.includes(id) ? prev.filter((value) => value !== id) : [...prev, id])),
    accounts: (id) => {
      const number = Number(id)
      setAccountIds((prev) => (prev.includes(number) ? prev.filter((value) => value !== number) : [...prev, number]))
    },
    labels: (id) => {
      const number = Number(id)
      setLabelIds((prev) => (prev.includes(number) ? prev.filter((value) => value !== number) : [...prev, number]))
    }
  }

  const removing: Record<Exclude<MenuKey, null>, (id: string) => void> = {
    roles: (id) => setRoles((prev) => prev.filter((value) => value !== id)),
    accounts: (id) => {
      const number = Number(id)
      setAccountIds((prev) => prev.filter((value) => value !== number))
    },
    labels: (id) => {
      const number = Number(id)
      setLabelIds((prev) => prev.filter((value) => value !== number))
    }
  }

  const clear: Record<Exclude<MenuKey, null>, () => void> = {
    roles: () => setRoles([]),
    accounts: () => setAccountIds([]),
    labels: () => setLabelIds([])
  }

  const editingItem = virtualFolders.find((item) => item.id === editingId)
  const removeLabelText = t('actions.remove')

  return (
    <section className="dialog-section virtual-section" data-section="virtual">
      <h3>{t('virtual.title')}</h3>
      <p className="dialog-hint">{t('settings.virtual_hint')}</p>

      <div className="virtual-group virtual-group-list">
        <div className="virtual-group-head">
          <h4 className="virtual-group-title settings-subhead">{t('virtual.saved_title')}</h4>
        </div>
        {virtualFolders.length === 0 ? (
          <div className="virtual-empty">
            <span className="virtual-empty-icon" aria-hidden="true"><Icon name="search" size={20} /></span>
            <p>{t('virtual.empty')}</p>
          </div>
        ) : (
          <ul className="virtual-list">
            {virtualFolders.map((item, index) => (
              <li className={'virtual-row' + (editingId === item.id ? ' is-editing' : '')} key={item.id}>
                <span className="virtual-row-icon" aria-hidden="true"><Icon name={virtualIcon(item.rules)} size={17} /></span>
                <div className="virtual-row-main">
                  <div className="virtual-row-name">{item.name ?? item.id}</div>
                  <div className="virtual-row-summary">{virtualSummary(item.rules, labels, accounts, t)}</div>
                </div>
                <div className="virtual-row-counts">
                  {item.unread > 0 ? <span className="virtual-unread">{item.unread}</span> : null}
                  {item.unread > 0 ? <span className="virtual-count-sep">/</span> : null}
                  <span className="virtual-total">{item.count}</span>
                </div>
                <div className="virtual-row-actions">
                  {index > 0 ? (
                    <button type="button" className="icon-button virtual-move virtual-move-up" title="Выше" aria-label="Выше" onClick={() => void moveVirtual(item.id, -1)}>
                      <Icon name="chevron-up" size={14} />
                    </button>
                  ) : <span className="virtual-move-slot" aria-hidden="true" />}
                  {index < virtualFolders.length - 1 ? (
                    <button type="button" className="icon-button virtual-move virtual-move-down" title="Ниже" aria-label="Ниже" onClick={() => void moveVirtual(item.id, 1)}>
                      <Icon name="chevron-down" size={14} />
                    </button>
                  ) : <span className="virtual-move-slot" aria-hidden="true" />}
                  <button type="button" className="ghost-button folder-row-action" onClick={() => startEdit(item)}>
                    {t('virtual.edit')}
                  </button>
                  <button type="button" className="icon-button virtual-row-delete" title="Удалить" aria-label="Удалить" onClick={() => void removeVirtual(item)}>
                    <Icon name="trash" size={15} />
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>

      {formOpen ? (
      <form className="vf-form" ref={formRef} onSubmit={(event) => void submit(event)}>
        <div className="vf-form-head">
          <h4 className="vf-form-title settings-group-title">
            {editingId ? t('virtual.editing_title') + ': ' + (editingItem?.name ?? '') : t('virtual.new_title')}
          </h4>
        </div>
        <label className="vf-name">
          <span className="vf-row-label">{t('virtual.name')}</span>
          <input
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder="Например, Личные"
            aria-label={t('virtual.name')}
          />
        </label>

        <div className="vf-group">
          <div className="vf-group-title">{t('virtual.section.mail')}</div>
          <div className="vf-switches">
            <label className="vf-switch">
              <input type="checkbox" checked={unreadOnly} onChange={(event) => setUnreadOnly(event.target.checked)} />
              <span>{t('virtual.check.unread')}</span>
            </label>
            <label className="vf-switch">
              <input type="checkbox" checked={importantOnly} onChange={(event) => setImportantOnly(event.target.checked)} />
              <span>{t('virtual.check.important')}</span>
            </label>
            <label className="vf-switch">
              <input type="checkbox" checked={attachOnly} onChange={(event) => setAttachOnly(event.target.checked)} />
              <span>{t('virtual.check.attach')}</span>
            </label>
          </div>
        </div>

        <FilterDropdown
          label={t('virtual.section.folders')}
          placeholder={t('virtual.placeholder.folders')}
          options={roleOptions}
          selected={roles}
          open={openMenu === 'roles'}
          removeLabel={removeLabelText}
          clearLabel={t('virtual.clear')}
          onToggle={() => toggleMenu('roles')}
          onPick={picking.roles}
          onRemove={removing.roles}
          onClear={clear.roles}
        />
        <FilterDropdown
          label={t('virtual.section.accounts')}
          placeholder={t('virtual.placeholder.accounts')}
          options={accountOptions}
          selected={accountIds.map(String)}
          open={openMenu === 'accounts'}
          emptyText={t('virtual.menu.empty.accounts')}
          removeLabel={removeLabelText}
          clearLabel={t('virtual.clear')}
          onToggle={() => toggleMenu('accounts')}
          onPick={picking.accounts}
          onRemove={removing.accounts}
          onClear={clear.accounts}
        />
        <FilterDropdown
          label={t('virtual.section.labels')}
          placeholder={t('virtual.placeholder.labels')}
          options={labelOptions}
          selected={labelIds.map(String)}
          open={openMenu === 'labels'}
          emptyText={t('virtual.menu.empty.labels')}
          removeLabel={removeLabelText}
          clearLabel={t('virtual.clear')}
          onToggle={() => toggleMenu('labels')}
          onPick={picking.labels}
          onRemove={removing.labels}
          onClear={clear.labels}
        />

        <div className="vf-group">
          <div className="vf-group-title">{t('virtual.section.images')}</div>
          <label className="vf-name">
            <span className="vf-row-label">{t('virtual.images.label')}</span>
            <select
              value={images}
              onChange={(event) => setImages(event.target.value as '' | 'immediate' | 'on_demand')}
              aria-label={t('virtual.images.label')}
            >
              <option value="">{t('virtual.images.inherit')}</option>
              <option value="immediate">{t('virtual.images.immediate')}</option>
              <option value="on_demand">{t('virtual.images.on_demand')}</option>
            </select>
          </label>
          <p className="vf-hint">{t('virtual.images.hint')}</p>
        </div>

        <p className="vf-hint">{t('virtual.hint.and')}</p>

        <div className="vf-actions">
          <button type="button" className="ghost-button" onClick={reset}>
            {t('actions.cancel')}
          </button>
          <button type="submit" className="primary-button" disabled={busy || !name.trim()}>
            {editingId ? t('virtual.save') : t('virtual.create')}
          </button>
        </div>
      </form>
      ) : null}

      {!formOpen ? (
        <button type="button" className="primary-button vf-create" onClick={openCreate}>
          {t('virtual.create_button')}
        </button>
      ) : null}
    </section>
  )
}

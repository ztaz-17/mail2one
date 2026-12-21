import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { ColorPicker } from '../../components/ColorPicker'
import { FoldersDialog } from './FoldersDialog'
import { useI18n } from '../../i18n'
import { ApiError, api, type Account, type Folder, type OAuthProvider } from '../../lib/api'
import { COLOR_PRESETS, colorHex, isPresetColor } from '../../lib/colors'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface SettingsAccountsSectionProps {
  accounts: Account[]
  folders: Folder[]
  onAccountsChanged: () => void
  onMessage: (message: string) => void
}

// Раздел «Ящики»: подключение, правка серверов/пароля, проверка, синк и удаление.
export function SettingsAccountsSection({ accounts, folders, onAccountsChanged, onMessage }: SettingsAccountsSectionProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [showAddAccount, setShowAddAccount] = useState(false)
  const [accountEditId, setAccountEditId] = useState<number | null>(null)
  const [imapUser, setImapUser] = useState('')
  const [smtpUser, setSmtpUser] = useState('')
  const [accountBusy, setAccountBusy] = useState(false)
  const [detectBusy, setDetectBusy] = useState(false)
  const [accountEmail, setAccountEmail] = useState('')
  const [accountName, setAccountName] = useState('')
  const [accountPassword, setAccountPassword] = useState('')
  const [accountColor, setAccountColor] = useState(COLOR_PRESETS[0].hex)
  const [foldersAccount, setFoldersAccount] = useState<Account | null>(null)
  const [imapHost, setImapHost] = useState('')
  const [imapPort, setImapPort] = useState('993')
  const [imapSecurity, setImapSecurity] = useState('ssl')
  const [smtpHost, setSmtpHost] = useState('')
  const [smtpPort, setSmtpPort] = useState('465')
  const [smtpSecurity, setSmtpSecurity] = useState('ssl')
  const [allowExternalImages, setAllowExternalImages] = useState(true)
  const [oauthProviders, setOauthProviders] = useState<OAuthProvider[]>([])
  const [oauthBusy, setOauthBusy] = useState('')
  const [oauthChooserOpen, setOauthChooserOpen] = useState(false)
  const [isOAuthAccount, setIsOAuthAccount] = useState(false)

  useEffect(() => {
    let alive = true
    api.oauthProviders()
      .then((result) => { if (alive) setOauthProviders(result.providers) })
      .catch(() => undefined)
    return () => { alive = false }
  }, [])

  const connectOAuth = async (providerId: string, accountId?: number) => {
    if (!providerId || oauthBusy) return
    setOauthBusy(providerId)
    try {
      const result = await api.oauthStart(providerId, accountId)
      window.location.assign(result.url)
    } catch (err) {
      setOauthBusy('')
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    }
  }

  const detectAccount = async () => {
    if (!accountEmail.trim() || detectBusy) return
    setDetectBusy(true)
    try {
      const found = await api.detectAccount(accountEmail.trim())
      setImapHost(found.imap.host)
      setImapPort(String(found.imap.port))
      setImapSecurity(found.imap.security)
      setSmtpHost(found.smtp.host)
      setSmtpPort(String(found.smtp.port))
      setSmtpSecurity(found.smtp.security)
      onMessage(t('account.detected'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setDetectBusy(false)
    }
  }

  const accountFormOpen = showAddAccount || accountEditId !== null

  const scrollToAccountForm = () => {
    requestAnimationFrame(() => {
      document.querySelector('.account-form')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
    })
  }

  const resetAccountForm = () => {
    setAccountEditId(null)
    setIsOAuthAccount(false)
    setAccountEmail('')
    setAccountName('')
    setAccountPassword('')
    setAccountColor(COLOR_PRESETS[0].hex)
    setImapHost('')
    setImapPort('993')
    setImapSecurity('ssl')
    setSmtpHost('')
    setSmtpPort('465')
    setSmtpSecurity('ssl')
    setImapUser('')
    setSmtpUser('')
    setAllowExternalImages(true)
  }

  const openAddAccount = () => {
    resetAccountForm()
    setOauthChooserOpen(false)
    setShowAddAccount(true)
    scrollToAccountForm()
  }

  const startEditAccount = (account: Account) => {
    setShowAddAccount(false)
    setOauthChooserOpen(false)
    setIsOAuthAccount(account.auth_type === 'oauth2')
    setAccountEditId(account.id)
    setAccountEmail(account.email)
    setAccountName(account.name ?? '')
    setAccountPassword('')
    setAccountColor(account.color || COLOR_PRESETS[0].hex)
    setImapHost(account.imap_host ?? '')
    setImapPort(String(account.imap_port || 993))
    setImapSecurity(account.imap_security || 'ssl')
    setSmtpHost(account.smtp_host ?? '')
    setSmtpPort(String(account.smtp_port || 465))
    setSmtpSecurity(account.smtp_security || 'ssl')
    setImapUser(account.imap_user || account.email)
    setSmtpUser(account.smtp_user || account.email)
    setAllowExternalImages(account.allow_external_images !== false)
    scrollToAccountForm()
  }

  const closeAccountForm = () => {
    setShowAddAccount(false)
    resetAccountForm()
  }

  const addAccount = async (event: React.FormEvent) => {
    event.preventDefault()
    if (accountBusy) return
    const email = accountEmail.trim()
    const editing = accountEditId !== null
    if (!editing && !accountPassword) {
      onMessage(t('account.password_required'))
      return
    }
    setAccountBusy(true)
    try {
      if (editing) {
        const current = accounts.find((item) => item.id === accountEditId)
        const nextImapUser = imapUser.trim() && imapUser.trim() !== current?.email ? imapUser.trim() : email
        const nextSmtpUser = smtpUser.trim() && smtpUser.trim() !== current?.email ? smtpUser.trim() : email
        await api.updateAccountSettings(accountEditId, {
          email,
          name: accountName.trim(),
          color: accountColor,
          password: accountPassword,
          allow_external_images: allowExternalImages,
          imap: {
            host: imapHost.trim(),
            port: Number(imapPort) || 993,
            security: imapSecurity,
            user: nextImapUser
          },
          smtp: {
            host: smtpHost.trim(),
            port: Number(smtpPort) || 465,
            security: smtpSecurity,
            user: nextSmtpUser
          }
        })
        closeAccountForm()
        onMessage(t('account.settings_saved'))
        onAccountsChanged()
      } else {
        await api.addAccount({
          email,
          name: accountName.trim(),
          color: accountColor,
          imap: {
            host: imapHost.trim(),
            port: Number(imapPort) || 993,
            security: imapSecurity,
            user: email,
            secret: accountPassword
          },
          smtp: {
            host: smtpHost.trim(),
            port: Number(smtpPort) || 465,
            security: smtpSecurity,
            user: email,
            secret: accountPassword
          }
        })
        closeAccountForm()
        onMessage(t('account.added'))
        onAccountsChanged()
      }
    } catch (err) {
      if (err instanceof ApiError && err.code === 'account.exists') {
        onMessage(t('account.exists'))
      } else if (err instanceof ApiError && err.code === 'account.invalid') {
        onMessage(t('account.invalid'))
      } else {
        onMessage(t('common.error'))
      }
    } finally {
      setAccountBusy(false)
    }
  }

  const changeAccountName = async (account: Account, name: string) => {
    try {
      await api.updateAccount(account.id, { name, color: account.color, enabled: account.enabled })
      onMessage(t('account.saved'))
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const changeAccountColor = async (account: Account, color: string) => {
    try {
      await api.updateAccount(account.id, { name: account.name, color, enabled: account.enabled })
      onMessage(t('account.saved'))
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const toggleAccountEnabled = async (account: Account, enabled: boolean) => {
    try {
      await api.updateAccount(account.id, { name: account.name, color: account.color, enabled })
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const testAccount = async (account: Account) => {
    try {
      await api.testAccount(account.id)
      onMessage(t('account.test_ok'))
    } catch {
      onMessage(t('account.test_failed'))
    }
  }

  const syncAccount = async (account: Account) => {
    try {
      await api.syncAccount(account.id)
      onMessage(t('account.sync_started'))
    } catch {
      onMessage(t('common.error'))
    }
  }

  const deleteAccount = async (account: Account) => {
    if (accounts.length <= 1) {
      onMessage(t('account.last'))
      return
    }
    if (!window.confirm(t('account.delete_confirm'))) return
    try {
      await api.deleteAccount(account.id)
      onMessage(t('account.deleted'))
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }


  const accountColorState = colorHex(accountColor)

  const accountsSection = templates['settings-accounts'] ? (
    <ThemeTemplate
      html={templates['settings-accounts']}
      t={t}
      data={{
        accountsEmpty: accounts.length === 0,
        oauthAvailable: oauthProviders.length > 0,
        oauthChooserOpen,
        oauthHint: t('account.oauth_hint'),
        oauthProviders: oauthProviders.map((provider) => ({
          id: provider.id,
          label: provider.name
        })),
        accountColors: COLOR_PRESETS.map((preset) => ({
          value: preset.hex,
          hex: preset.hex,
          active: preset.hex === accountColorState,
          title: t('color.' + preset.key)
        })),
        customActive: !isPresetColor(accountColor),
        accounts: accounts.map((account) => {
          const raw = account.color || COLOR_PRESETS[0].hex
          const hex = colorHex(raw)
          return {
            id: account.id,
            email: account.email,
            name: account.name,
            color: raw,
            hex,
            enabled: account.enabled,
            disabled: !account.enabled,
            isCustom: !isPresetColor(raw),
            editTitle: t('account.edit'),
            oauth: account.auth_type === 'oauth2',
            oauthBadge: t('account.oauth_badge'),
            oauthTitle: t('account.oauth_reconnect'),
            colorOptions: COLOR_PRESETS.map((preset) => ({
              accountId: account.id,
              value: preset.hex,
              hex: preset.hex,
              active: preset.hex === hex,
              title: t('color.' + preset.key)
            }))
          }
        }),
        showAddAccount: accountFormOpen,
        isOAuthAccount,
        editAccountId: accountEditId,
        accountBusy,
        detectBusy,
        detectLabel: detectBusy ? t('account.detecting') : t('account.detect'),
        isEditingAccount: accountEditId !== null,
        formTitle: accountEditId !== null
          ? t('account.edit_title') + ': ' + (accounts.find((item) => item.id === accountEditId)?.email ?? '')
          : t('account.new_title'),
        passwordPlaceholder: accountEditId !== null ? t('account.password_keep') : t('account.password'),
        addLabel: accountBusy ? t('common.loading') : accountEditId !== null ? t('account.save_settings') : t('account.add'),
        accountEmail,
        accountName,
        accountPassword,
        accountColor,
        allowExternalImages,
        imapHost,
        imapPort,
        imapSecurity,
        smtpHost,
        smtpPort,
        smtpSecurity
      }}
      models={{
        accountEmail: { value: accountEmail, onChange: setAccountEmail },
        accountName: { value: accountName, onChange: setAccountName },
        accountPassword: { value: accountPassword, onChange: setAccountPassword },
        accountColor: { value: accountColor, onChange: setAccountColor },
        allowExternalImages: { value: String(allowExternalImages), onChange: (value: string) => setAllowExternalImages(value === 'true') },
        imapHost: { value: imapHost, onChange: setImapHost },
        imapPort: { value: imapPort, onChange: setImapPort },
        imapSecurity: { value: imapSecurity, onChange: setImapSecurity },
        smtpHost: { value: smtpHost, onChange: setSmtpHost },
        smtpPort: { value: smtpPort, onChange: setSmtpPort },
        smtpSecurity: { value: smtpSecurity, onChange: setSmtpSecurity }
      }}
      actions={{
        toggleEnabled: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void toggleAccountEnabled(account, (event.target as HTMLInputElement).checked)
        },
        renameAccount: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          const value = (event.target as HTMLInputElement).value.trim()
          if (account && value !== account.name) void changeAccountName(account, value)
        },
        setAccountColor: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void changeAccountColor(account, (event.currentTarget as HTMLButtonElement).value)
        },
        setAccountCustomColor: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void changeAccountColor(account, (event.target as HTMLInputElement).value)
        },
        pickAccountColor: (_event, color) => setAccountColor(color),
        editAccount: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) startEditAccount(account)
        },
        openFolders: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) setFoldersAccount(account)
        },
        testAccount: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void testAccount(account)
        },
        syncAccount: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void syncAccount(account)
        },
        deleteAccount: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void deleteAccount(account)
        },
        addAccount: (event) => void addAccount(event as React.FormEvent),
        toggleOAuthChooser: () => setOauthChooserOpen((open) => !open),
        closeOAuthChooser: () => setOauthChooserOpen(false),
        oauthConnect: (_event, providerId) => void connectOAuth(String(providerId)),
        oauthReconnect: (_event, accountId) => {
          const account = accounts.find((item) => item.id === Number(accountId))
          if (account?.oauth_provider) void connectOAuth(account.oauth_provider, account.id)
        },
        detectAccount: () => void detectAccount(),
        cancelAdd: () => closeAccountForm(),
        showAdd: () => openAddAccount()
      }}
    />
  ) : (
        <section className="dialog-section" data-section="accounts">
          <h3>{t('settings.account')}</h3>
          <div className="oauth-connect">
            <button
              type="button"
              className="primary-button oauth-connect-button"
              aria-expanded={oauthChooserOpen}
              onClick={() => setOauthChooserOpen((open) => !open)}
            >
              {t('account.oauth_connect')}
            </button>
            {oauthChooserOpen ? (
              <div className="oauth-chooser">
                <div className="oauth-chooser-title">{t('account.oauth_choose')}</div>
                {oauthProviders.length > 0 ? (
                  <div className="oauth-buttons">
                    {oauthProviders.map((provider) => (
                      <button
                        key={provider.id}
                        type="button"
                        className="ghost-button oauth-provider"
                        disabled={Boolean(oauthBusy)}
                        onClick={() => void connectOAuth(provider.id)}
                      >
                        {provider.name}
                      </button>
                    ))}
                  </div>
                ) : (
                  <p className="dialog-hint">{t('account.oauth_not_configured')}</p>
                )}
                <button type="button" className="ghost-button" onClick={() => setOauthChooserOpen(false)}>
                  {t('actions.cancel')}
                </button>
              </div>
            ) : null}
          </div>
          {accounts.length === 0 ? <p className="dialog-hint">{t('account.no_mailboxes')}</p> : null}
          <ul className="label-settings-list">
            {accounts.map((account) => (
              <li className={'label-settings-row account-row' + (account.enabled ? '' : ' is-disabled')} key={account.id}>
                <input
                  type="checkbox"
                  checked={account.enabled}
                  aria-label={t('account.enabled')}
                  title={t('account.enabled')}
                  onChange={(event) => void toggleAccountEnabled(account, event.target.checked)}
                />
                <span className="account-dot" style={{ background: account.color || 'var(--color-primary)' }} aria-hidden="true" />
                <span className="label-settings-name">{account.email}</span>
                <input
                  className="account-name-input"
                  defaultValue={account.name}
                  aria-label={t('account.name')}
                  onBlur={(event) => {
                    const value = event.target.value.trim()
                    if (value !== account.name) void changeAccountName(account, value)
                  }}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter') (event.target as HTMLInputElement).blur()
                  }}
                />
                <ColorPicker
                  value={account.color || COLOR_PRESETS[0].hex}
                  onChange={(color) => void changeAccountColor(account, color)}
                />
                {account.auth_type === 'oauth2' ? (
                  <button
                    type="button"
                    className="account-oauth-badge"
                    title={t('account.oauth_reconnect')}
                    aria-label={t('account.oauth_reconnect')}
                    disabled={Boolean(oauthBusy)}
                    onClick={() => { if (account.oauth_provider) void connectOAuth(account.oauth_provider, account.id) }}
                  >
                    {t('account.oauth_badge')}
                  </button>
                ) : null}
                <div className="account-actions">
                  <button
                    type="button"
                    className="icon-button"
                    title={t('account.edit')}
                    aria-label={t('account.edit')}
                    onClick={() => startEditAccount(account)}
                  >
                    <Icon name="edit" size={15} />
                  </button>
                  <button
                    type="button"
                    className="icon-button"
                    title={t('folders.title')}
                    aria-label={t('folders.title')}
                    onClick={() => setFoldersAccount(account)}
                  >
                    <Icon name="folder" size={15} />
                  </button>
                  <button
                    type="button"
                    className="icon-button"
                    title={t('account.test')}
                    aria-label={t('account.test')}
                    onClick={() => void testAccount(account)}
                  >
                    <Icon name="check" size={15} />
                  </button>
                  <button
                    type="button"
                    className="icon-button"
                    title={t('account.sync')}
                    aria-label={t('account.sync')}
                    onClick={() => void syncAccount(account)}
                  >
                    <Icon name="refresh" size={15} />
                  </button>
                  <button
                    type="button"
                    className="icon-button"
                    title={t('account.delete')}
                    aria-label={t('account.delete')}
                    onClick={() => void deleteAccount(account)}
                  >
                    <Icon name="trash" size={15} />
                  </button>
                </div>
              </li>
            ))}
          </ul>
          {accountFormOpen ? (
            <form className="account-form" onSubmit={addAccount}>
              <h4 className="account-form-title">{accountEditId !== null ? t('account.edit_title') + ': ' + (accounts.find((item) => item.id === accountEditId)?.email ?? '') : t('account.new_title')}</h4>
              {!isOAuthAccount ? (
                <>
                  <input placeholder={t('account.email')} value={accountEmail} onChange={(event) => setAccountEmail(event.target.value)} required />
                  <input placeholder={t('account.name')} value={accountName} onChange={(event) => setAccountName(event.target.value)} />
                  <input type="password" placeholder={accountEditId !== null ? t('account.password_keep') : t('account.password')} value={accountPassword} onChange={(event) => setAccountPassword(event.target.value)} />
                </>
              ) : (
                <input placeholder={t('account.name')} value={accountName} onChange={(event) => setAccountName(event.target.value)} />
              )}
              <div className="account-form-row">
                <span className="settings-label">{t('account.color')}</span>
                <ColorPicker value={accountColor} onChange={setAccountColor} />
              </div>
              {!isOAuthAccount ? (
                <>
                  <div className="account-form-row">
                    <span className="settings-label">{t('account.imap')}</span>
                    <input placeholder={t('account.host')} value={imapHost} onChange={(event) => setImapHost(event.target.value)} required />
                    <input placeholder={t('account.port')} value={imapPort} onChange={(event) => setImapPort(event.target.value)} />
                    <select value={imapSecurity} onChange={(event) => setImapSecurity(event.target.value)}>
                      <option value="ssl">SSL</option>
                      <option value="starttls">STARTTLS</option>
                    </select>
                  </div>
                  <div className="account-form-row">
                    <span className="settings-label">{t('account.smtp')}</span>
                    <input placeholder={t('account.host')} value={smtpHost} onChange={(event) => setSmtpHost(event.target.value)} required />
                    <input placeholder={t('account.port')} value={smtpPort} onChange={(event) => setSmtpPort(event.target.value)} />
                    <select value={smtpSecurity} onChange={(event) => setSmtpSecurity(event.target.value)}>
                      <option value="ssl">SSL</option>
                      <option value="starttls">STARTTLS</option>
                    </select>
                  </div>
                </>
              ) : null}
              {accountEditId !== null && isOAuthAccount ? (
                <div className="rule-inline">
                  <button
                    type="button"
                    className="ghost-button"
                    disabled={Boolean(oauthBusy)}
                    onClick={() => {
                      const account = accounts.find((item) => item.id === accountEditId)
                      if (account?.oauth_provider) void connectOAuth(account.oauth_provider, account.id)
                    }}
                  >
                    {t('account.oauth_reconnect')}
                  </button>
                </div>
              ) : null}
              {accountEditId !== null ? (
                <>
                  <label className="check-row account-images-row image-setting-row">
                    <input
                      type="checkbox"
                      checked={allowExternalImages}
                      onChange={(event) => setAllowExternalImages(event.target.checked)}
                    />
                    <span>{t('account.external_images')}</span>
                  </label>
                  <p className="dialog-hint">{t('account.external_images_hint')}</p>
                </>
              ) : null}
              <div className="rule-inline">
                <button type="button" className="ghost-button" onClick={closeAccountForm}>
                  {t('actions.cancel')}
                </button>
                <button type="submit" className="primary-button" disabled={accountBusy}>
                  {accountBusy ? t('common.loading') : accountEditId !== null ? t('account.save_settings') : t('account.add')}
                </button>
              </div>
            </form>
          ) : (
            <button type="button" className="primary-button account-add" onClick={openAddAccount}>
              {t('account.add')}
            </button>
          )}
        </section>
  )


  return (
    <>
      {accountsSection}
      {foldersAccount ? (
        <FoldersDialog
          account={foldersAccount}
          folders={folders}
          onClose={() => setFoldersAccount(null)}
          onMessage={onMessage}
          onChanged={onAccountsChanged}
        />
      ) : null}
    </>
  )
}

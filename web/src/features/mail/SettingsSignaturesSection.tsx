import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { ApiError, api, type Account, type Signature } from '../../lib/api'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface Props {
  accounts: Account[]
  onMessage: (message: string) => void
}

// Раздел «Подписи»: несколько подписей с привязкой к ящику, адресу и языку.
export function SettingsSignaturesSection({ accounts, onMessage }: Props) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [signatures, setSignatures] = useState<Signature[]>([])
  const [signatureBusy, setSignatureBusy] = useState(false)

  useEffect(() => {
    void api.signatures().then((data) => setSignatures(data.signatures)).catch(() => undefined)
  }, [])

  const updateSignature = (id: string, patch: Partial<Signature>) => {
    setSignatures((prev) => prev.map((sig) => (sig.id === id ? { ...sig, ...patch } : sig)))
  }

  const addSignature = () => {
    setSignatures((prev) => [
      ...prev,
      {
        id: 'new-' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6),
        title: '',
        body: '',
        account_id: 0,
        address: '',
        language: '',
        default: prev.length === 0
      }
    ])
  }

  const removeSignature = (id: string) => {
    setSignatures((prev) => prev.filter((sig) => sig.id !== id))
  }


  const persistSignatures = async () => {
    setSignatureBusy(true)
    try {
      const result = await api.saveSignatures(signatures)
      setSignatures(result.signatures)
      onMessage(t('signatures.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setSignatureBusy(false)
    }
  }

  return templates['settings-signatures'] ? (
    <ThemeTemplate
      html={templates['settings-signatures']}
      t={t}
      data={{
        signatures: signatures.map((sig) => ({
          id: sig.id,
          title: sig.title,
          body: sig.body,
          accountID: String(sig.account_id ?? 0),
          address: sig.address ?? '',
          language: sig.language ?? '',
          isDefault: sig.default
        })),
        accountsForSignature: accounts.map((account) => ({ id: account.id, email: account.email })),
        signaturesEmpty: signatures.length === 0,
        signatureBusy,
        signatureSaveLabel: signatureBusy ? t('common.loading') : t('signatures.save')
      }}
      actions={{
        addSignature: () => addSignature(),
        removeSignature: (_event, id) => removeSignature(id),
        saveSignatures: () => void persistSignatures(),
        changeSignatureTitle: (event, id) => updateSignature(id, { title: (event.target as HTMLInputElement).value }),
        changeSignatureBody: (event, id) => updateSignature(id, { body: (event.target as HTMLTextAreaElement).value }),
        changeSignatureAddress: (event, id) => updateSignature(id, { address: (event.target as HTMLInputElement).value }),
        changeSignatureAccount: (event, id) => updateSignature(id, { account_id: Number((event.target as HTMLSelectElement).value) || 0 }),
        changeSignatureLanguage: (event, id) => updateSignature(id, { language: (event.target as HTMLSelectElement).value }),
        toggleSignatureDefault: (event, id) => updateSignature(id, { default: (event.target as HTMLInputElement).checked })
      }}
    />
  ) : (
    <section className="dialog-section" data-section="signatures">
      <h3>{t('signatures.title')}</h3>
      <p className="dialog-hint">{t('signatures.hint')}</p>
      {signatures.length === 0 ? <p className="dialog-hint">{t('signatures.empty')}</p> : null}
      {signatures.map((sig) => (
        <div className="signature-row" key={sig.id}>
          <div className="signature-row-head">
            <input value={sig.title} onChange={(event) => updateSignature(sig.id, { title: event.target.value })} placeholder={t('signatures.name')} />
            <button type="button" className="icon-button" onClick={() => removeSignature(sig.id)} aria-label={t('actions.remove')}><Icon name="trash" size={15} /></button>
          </div>
          <textarea rows={3} value={sig.body} onChange={(event) => updateSignature(sig.id, { body: event.target.value })} placeholder={t('signatures.body')} />
          <div className="signature-row-meta">
            <select value={sig.account_id ?? 0} onChange={(event) => updateSignature(sig.id, { account_id: Number(event.target.value) })} aria-label={t('signatures.account')}>
              <option value={0}>{t('signatures.all_accounts')}</option>
              {accounts.map((account) => <option key={account.id} value={account.id}>{account.email}</option>)}
            </select>
            <input value={sig.address ?? ''} onChange={(event) => updateSignature(sig.id, { address: event.target.value })} placeholder={t('signatures.address')} />
            <select value={sig.language ?? ''} onChange={(event) => updateSignature(sig.id, { language: event.target.value })} aria-label={t('signatures.language')}>
              <option value="">{t('signatures.any_language')}</option>
              <option value="ru">{t('signatures.lang_ru')}</option>
              <option value="en">{t('signatures.lang_en')}</option>
            </select>
            <label className="check-row">
              <input type="checkbox" checked={sig.default} onChange={(event) => updateSignature(sig.id, { default: event.target.checked })} />
              {t('signatures.default')}
            </label>
          </div>
        </div>
      ))}
      <div className="rule-inline">
        <button type="button" className="ghost-button" onClick={() => addSignature()}>{t('signatures.add')}</button>
        <button type="button" className="primary-button" disabled={signatureBusy} onClick={() => void persistSignatures()}>
          {signatureBusy ? t('common.loading') : t('signatures.save')}
        </button>
      </div>
    </section>
  )


}

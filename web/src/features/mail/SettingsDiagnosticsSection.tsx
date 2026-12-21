import { useEffect, useState } from 'react'
import { useI18n } from '../../i18n'
import { ApiError, api, type AccountCheck, type DiagnosticsView } from '../../lib/api'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { formatFullDate } from '../../lib/format'

interface SettingsDiagnosticsSectionProps {
  onMessage: (message: string) => void
}

// Раздел «Диагностика»: проверка IMAP/SMTP по ящикам и последние ошибки.
export function SettingsDiagnosticsSection({ onMessage }: SettingsDiagnosticsSectionProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const [diag, setDiag] = useState<DiagnosticsView | null>(null)
  const [diagChecks, setDiagChecks] = useState<Record<number, AccountCheck>>({})
  const [diagChecking, setDiagChecking] = useState<Record<number, boolean>>({})

  const loadDiagnostics = async () => {
    try {
      setDiag(await api.diagnostics())
    } catch {
      onMessage(t('common.error'))
    }
  }

  const checkDiagAccount = async (id: number) => {
    setDiagChecking((prev) => ({ ...prev, [id]: true }))
    try {
      const result = await api.checkAccount(id)
      setDiagChecks((prev) => ({ ...prev, [id]: result }))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setDiagChecking((prev) => ({ ...prev, [id]: false }))
    }
  }

  useEffect(() => {
    void api.diagnostics().then(setDiag).catch(() => undefined)
  }, [])

  return templates['settings-diagnostics'] ? (
    <ThemeTemplate
      html={templates['settings-diagnostics']}
      t={t}
      data={{
        serverTime: t('diagnostics.server_time', { time: diag ? formatFullDate(diag.server_time, locale) : '…' }),
        syncState: t('diagnostics.sync_state', {
          state: diag?.sync?.running ? t('diagnostics.sync_running') : t('diagnostics.sync_idle')
        }),
        errorsState: diag ? t('diagnostics.errors_count', { count: diag.error_count }) : '…',
        refreshLabel: t('diagnostics.refresh'),
        diagAccounts: (diag?.accounts ?? []).map((account) => {
          const check = diagChecks[account.id]
          const checking = Boolean(diagChecking[account.id])
          return {
            id: String(account.id),
            email: account.email,
            hosts: `${t('diagnostics.imap')}: ${account.imap_host} · ${t('diagnostics.smtp')}: ${account.smtp_host}`,
            hasError: Boolean(account.last_error),
            lastError: account.last_error ? t('diagnostics.last_error') + ': ' + account.last_error : '',
            checked: Boolean(check),
            imapState: check ? t('diagnostics.protocol_state', {
              protocol: t('diagnostics.imap'),
              state: check.imap.ok ? t('diagnostics.ok') : t('diagnostics.fail') + ' — ' + (check.imap.error ?? ''),
              ms: check.imap.ms
            }) : '',
            imapClass: check ? (check.imap.ok ? 'diag-ok' : 'diag-fail') : '',
            smtpState: check ? t('diagnostics.protocol_state', {
              protocol: t('diagnostics.smtp'),
              state: check.smtp.ok ? t('diagnostics.ok') : t('diagnostics.fail') + ' — ' + (check.smtp.error ?? ''),
              ms: check.smtp.ms
            }) : '',
            smtpClass: check ? (check.smtp.ok ? 'diag-ok' : 'diag-fail') : '',
            checkLabel: checking ? t('diagnostics.checking') : t('diagnostics.check')
          }
        })
      }}
      actions={{
        checkAccount: (_event, id) => void checkDiagAccount(Number(id)),
        refreshDiag: () => void loadDiagnostics()
      }}
    />
  ) : (
    <section className="dialog-section" data-section="diagnostics">
      <h3>{t('diagnostics.title')}</h3>
      <p className="dialog-hint">{t('diagnostics.hint')}</p>
      {diag ? (
        <div className="diag-list">
          {diag.accounts.map((account) => (
            <div className="diag-account" key={account.id}>
              <div className="diag-head">
                <strong>{account.email}</strong>
                <span className="diag-hosts">{account.imap_host} · {account.smtp_host}</span>
                <button type="button" className="ghost-button" disabled={Boolean(diagChecking[account.id])} onClick={() => void checkDiagAccount(account.id)}>
                  {diagChecking[account.id] ? t('diagnostics.checking') : t('diagnostics.check')}
                </button>
              </div>
              {account.last_error ? <p className="diag-error">{account.last_error}</p> : null}
              {diagChecks[account.id] ? (
                <div className="diag-result">
                  <span className={diagChecks[account.id].imap.ok ? 'diag-ok' : 'diag-fail'}>IMAP: {diagChecks[account.id].imap.ok ? t('diagnostics.ok') : diagChecks[account.id].imap.error}</span>
                  <span className={diagChecks[account.id].smtp.ok ? 'diag-ok' : 'diag-fail'}>SMTP: {diagChecks[account.id].smtp.ok ? t('diagnostics.ok') : diagChecks[account.id].smtp.error}</span>
                </div>
              ) : null}
            </div>
          ))}
        </div>
      ) : <p className="dialog-hint">{t('common.loading')}</p>}
      <div className="rule-inline"><button type="button" className="ghost-button" onClick={() => void loadDiagnostics()}>{t('diagnostics.refresh')}</button></div>
    </section>
  )


}

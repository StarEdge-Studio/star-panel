import React, { useEffect, useState } from 'react'
import { KeyRound, ShieldCheck, ArrowRight, AlertCircle, Sun, Moon } from 'lucide-react'
import { BrandLogo } from '../components/BrandLogo'
import { useAuth } from '../contexts/AuthContext'
import { useTheme } from '../contexts/ThemeContext'
import { useI18n } from '../contexts/I18nContext'
import { api } from '../lib/api'

export function LoginPage() {
  const { status, refresh } = useAuth()
  const { resolved, toggle } = useTheme()
  const { locale, toggleLocale, t } = useI18n()

  const isSetup = Boolean(status?.setup_required)
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [email, setEmail] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    const err = params.get('error')
    if (err) {
      setError(err)
      window.history.replaceState({}, '', window.location.pathname)
    } else if (status?.oidc.enabled && status.oidc.auto_redirect && !isSetup) {
      window.location.href = '/api/auth/oidc/login'
    }
  }, [status, isSetup])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    if (isSetup && password !== confirmPassword) {
      setError(t('login.passwordMismatch'))
      return
    }
    setSubmitting(true)
    try {
      if (isSetup) {
        await api('/api/auth/setup', {
          method: 'POST',
          json: { username, password, display_name: displayName, email },
        })
      } else {
        await api('/api/auth/login', {
          method: 'POST',
          json: { username, password },
        })
      }
      await refresh()
    } catch (err: any) {
      setError(err?.message || 'Authentication failed')
    } finally {
      setSubmitting(false)
    }
  }

  const rawVersion = (status?.version || '').trim()
  const versionLabel = rawVersion ? (/^\d/.test(rawVersion) ? `v${rawVersion}` : rawVersion) : ''

  return (
    <div
      className="min-h-[100dvh] sm:min-h-screen w-full flex flex-col items-center justify-center p-3.5 sm:p-4 relative"
      style={{ backgroundColor: 'var(--md-bg)' }}
    >
      <div className="fixed top-4 right-4 flex items-center gap-1">
        <button onClick={toggleLocale} className="md-btn-icon px-2.5 text-xs font-semibold" title={t('common.language')}>
          {locale === 'zh-CN' ? 'EN' : '中'}
        </button>
        <button onClick={toggle} className="md-btn-icon" title={resolved === 'dark' ? t('common.switchLight') : t('common.switchDark')}>
          {resolved === 'dark' ? <Sun className="w-5 h-5" /> : <Moon className="w-5 h-5" />}
        </button>
      </div>

      {/* Authentic Google Sign-In M3 Surface Card */}
      <div
        className="animate-fade-in w-full max-w-[440px] rounded-[24px] sm:rounded-[28px] p-6 sm:p-10"
        style={{
          backgroundColor: 'var(--md-surface)',
          border: '1px solid var(--md-outline-variant)',
          boxShadow: 'var(--md-shadow-md)',
        }}
      >
        <div className="flex flex-col items-center text-center mb-7">
          <div className="mb-4 drop-shadow-sm">
            <BrandLogo size={54} />
          </div>
          <h1 className="text-2xl font-semibold m-0 tracking-tight" style={{ color: 'var(--md-on-surface)' }}>
            {isSetup ? t('login.initTitle') : t('login.signInTitle', { title: status?.panel_title || 'Star Panel' })}
          </h1>
          <p className="text-sm mt-2 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {isSetup ? t('login.initSubtitle') : t('login.signInSubtitle')}
          </p>
        </div>

        {error && (
          <div
            className="flex items-start gap-2.5 p-3.5 rounded-2xl mb-5 text-sm"
            style={{ backgroundColor: 'var(--md-error-bg)', color: 'var(--md-error)' }}
          >
            <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
            <span>{error}</span>
          </div>
        )}

        {/* OIDC SSO Button */}
        {!isSetup && status?.oidc.enabled && (
          <div className="mb-6">
            <a
              href="/api/auth/oidc/login"
              className="md-btn md-btn-filled w-full py-3 no-underline text-sm"
            >
              <ShieldCheck className="w-4 h-4" />
              {t('login.continueOidc', { provider: status.oidc.provider_name || 'OIDC SSO' })}
            </a>
            {status.allow_local_login && (
              <div className="flex items-center gap-3 my-5">
                <div className="flex-1 h-px" style={{ backgroundColor: 'var(--md-outline-variant)' }} />
                <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>{t('login.orLocal')}</span>
                <div className="flex-1 h-px" style={{ backgroundColor: 'var(--md-outline-variant)' }} />
              </div>
            )}
          </div>
        )}

        {(isSetup || status?.allow_local_login !== false) && (
          <form onSubmit={handleSubmit} className="space-y-4">
            <div>
              <label className="block text-xs font-medium mb-1.5" style={{ color: 'var(--md-on-surface-variant)' }}>
                {t('login.username')}
              </label>
              <input
                type="text"
                required
                autoFocus
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                className="md-input"
                placeholder="admin"
              />
            </div>

            {isSetup && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-medium mb-1.5" style={{ color: 'var(--md-on-surface-variant)' }}>
                    {t('login.displayName')}
                  </label>
                  <input
                    type="text"
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                    className="md-input"
                    placeholder={t('login.displayNamePlaceholder')}
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1.5" style={{ color: 'var(--md-on-surface-variant)' }}>
                    {t('login.emailOptional')}
                  </label>
                  <input
                    type="email"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    className="md-input"
                    placeholder="ops@example.com"
                  />
                </div>
              </div>
            )}

            <div>
              <label className="block text-xs font-medium mb-1.5" style={{ color: 'var(--md-on-surface-variant)' }}>
                {t('login.password')}
              </label>
              <input
                type="password"
                required
                minLength={isSetup ? 6 : 1}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="md-input"
                placeholder={isSetup ? t('login.passwordInitPlaceholder') : t('login.passwordPlaceholder')}
              />
            </div>

            {isSetup && (
              <div>
                <label className="block text-xs font-medium mb-1.5" style={{ color: 'var(--md-on-surface-variant)' }}>
                  {t('login.confirmPassword')}
                </label>
                <input
                  type="password"
                  required
                  minLength={6}
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                  className="md-input"
                  placeholder={t('login.confirmPasswordPlaceholder')}
                />
              </div>
            )}

            <button
              type="submit"
              disabled={submitting}
              className={`md-btn w-full py-2.5 mt-2 ${!isSetup && status?.oidc.enabled ? 'md-btn-tonal' : 'md-btn-filled'}`}
            >
              <KeyRound className="w-4 h-4" />
              {submitting ? t('login.pleaseWait') : isSetup ? t('login.createAdmin') : t('login.signIn')}
              <ArrowRight className="w-4 h-4" />
            </button>
          </form>
        )}
      </div>

      {versionLabel && (
        <div
          className="fixed bottom-3 left-4 text-[11px] font-mono select-none"
          style={{ color: 'var(--md-on-surface-muted)' }}
        >
          {versionLabel}
        </div>
      )}
    </div>
  )
}

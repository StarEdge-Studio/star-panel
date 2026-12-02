import React, { useEffect, useState } from 'react'
import {
  ShieldCheck,
  Sliders,
  KeyRound,
  Copy,
  CheckCircle2,
  Trash2,
  Save,
  FlaskConical,
} from 'lucide-react'
import { api } from '../lib/api'
import { formatTimestamp } from '../lib/format'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'

export function SettingsPage() {
  const { status, refresh: refreshAuth } = useAuth()
  const toast = useToast()
  const { locale, setLocale, t } = useI18n()
  const [tab, setTab] = useState<'general' | 'oidc' | 'security'>('general')

  // OIDC state
  const [presets, setPresets] = useState<any[]>([])
  const [oidc, setOidc] = useState<any>({
    oidc_enabled: false,
    oidc_preset: 'custom',
    oidc_provider_name: 'SSO / OIDC',
    oidc_issuer_url: '',
    oidc_client_id: '',
    oidc_client_secret: '',
    oidc_scopes: 'openid profile email',
    oidc_redirect_uri: '',
    computed_redirect_uri: '',
    oidc_groups_claim: 'groups',
    oidc_allowed_emails: [] as string[],
    oidc_allowed_domains: [] as string[],
    oidc_allowed_groups: [] as string[],
    oidc_auto_redirect: false,
    allow_local_login: true,
  })
  const [emailsText, setEmailsText] = useState('')
  const [domainsText, setDomainsText] = useState('')
  const [groupsText, setGroupsText] = useState('')
  const [discoveryResult, setDiscoveryResult] = useState<any>(null)
  const [testingOidc, setTestingOidc] = useState(false)

  // General settings
  const [settings, setSettings] = useState<any>({})
  const [dataDir, setDataDir] = useState('')

  // Security & Sessions
  const [sessions, setSessions] = useState<any[]>([])
  const [pwForm, setPwForm] = useState({ current_password: '', new_password: '', confirm: '' })
  const [saving, setSaving] = useState(false)

  const loadAll = async () => {
    try {
      const [pRes, oRes, sRes, sessRes] = await Promise.all([
        api('/api/auth/oidc/presets'),
        api('/api/auth/oidc/config'),
        api('/api/system/settings'),
        api('/api/auth/sessions'),
      ])
      setPresets(pRes.presets || [])
      setOidc(oRes)
      setEmailsText((oRes.oidc_allowed_emails || []).join(', '))
      setDomainsText((oRes.oidc_allowed_domains || []).join(', '))
      setGroupsText((oRes.oidc_allowed_groups || []).join(', '))
      setSettings(sRes.settings || {})
      setDataDir(sRes.data_dir || '')
      setSessions(sessRes.sessions || [])
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  useEffect(() => {
    loadAll()
  }, [])

  const applyPreset = (presetId: string) => {
    const p = presets.find((x) => x.id === presetId)
    if (!p) return
    setOidc((prev: any) => ({
      ...prev,
      oidc_preset: p.id,
      oidc_provider_name: p.id === 'custom' ? prev.oidc_provider_name : p.name,
      oidc_issuer_url: p.issuer_url || prev.oidc_issuer_url,
      oidc_scopes: p.scopes || 'openid profile email',
      oidc_groups_claim: p.groups_claim || 'groups',
    }))
    setDiscoveryResult(null)
  }

  const testDiscovery = async () => {
    if (!oidc.oidc_issuer_url?.trim()) {
      toast.error('Issuer URL required')
      return
    }
    setTestingOidc(true)
    setDiscoveryResult(null)
    try {
      const res = await api('/api/auth/oidc/test', {
        method: 'POST',
        json: { issuer_url: oidc.oidc_issuer_url },
      })
      setDiscoveryResult(res)
      toast.success('OIDC Discovery OK')
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setTestingOidc(false)
    }
  }

  const saveOidc = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const splitList = (s: string) => s.split(/[\n,]+/).map((x) => x.trim()).filter(Boolean)
      await api('/api/auth/oidc/config', {
        method: 'PUT',
        json: {
          oidc_enabled: Boolean(oidc.oidc_enabled),
          oidc_preset: oidc.oidc_preset,
          oidc_provider_name: oidc.oidc_provider_name,
          oidc_issuer_url: oidc.oidc_issuer_url,
          oidc_client_id: oidc.oidc_client_id,
          oidc_client_secret: oidc.oidc_client_secret,
          oidc_scopes: oidc.oidc_scopes,
          oidc_redirect_uri: oidc.oidc_redirect_uri,
          oidc_groups_claim: oidc.oidc_groups_claim,
          oidc_allowed_emails: splitList(emailsText),
          oidc_allowed_domains: splitList(domainsText),
          oidc_allowed_groups: splitList(groupsText),
          oidc_auto_redirect: Boolean(oidc.oidc_auto_redirect),
          allow_local_login: Boolean(oidc.allow_local_login),
        },
      })
      toast.success(t('set.saveOidc'))
      await refreshAuth()
      loadAll()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSaving(false)
    }
  }

  const saveGeneral = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      await api('/api/system/settings', {
        method: 'PUT',
        json: {
          panel_title: settings.panel_title,
          base_url: settings.base_url,
          auto_sudo_on_enter: Boolean(settings.auto_sudo_on_enter),
          session_ttl_hours: Number(settings.session_ttl_hours) || 24,
          caddy_admin_url: settings.caddy_admin_url,
          caddy_sites_dir: settings.caddy_sites_dir,
          caddy_binary: settings.caddy_binary,
          caddy_main_config: settings.caddy_main_config,
          caddy_sync_mode: settings.caddy_sync_mode,
          docker_socket: settings.docker_socket,
          podman_socket: settings.podman_socket,
        },
      })
      toast.success(t('set.saveGeneral'))
      await refreshAuth()
      loadAll()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSaving(false)
    }
  }

  const handlePasswordChange = async (e: React.FormEvent) => {
    e.preventDefault()
    if (pwForm.new_password !== pwForm.confirm) {
      toast.error(t('login.passwordMismatch'))
      return
    }
    try {
      await api('/api/auth/password', {
        method: 'POST',
        json: { current_password: pwForm.current_password, new_password: pwForm.new_password },
      })
      toast.success(t('set.updatePw'))
      setPwForm({ current_password: '', new_password: '', confirm: '' })
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const revokeSession = async (id: string) => {
    try {
      await api(`/api/auth/sessions/${id}`, { method: 'DELETE' })
      toast.success(t('set.revoke'))
      loadAll()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const activePresetMeta = presets.find((p) => p.id === oidc.oidc_preset)

  return (
    <div className="space-y-5 animate-fade-in">
      <div>
        <h1 className="text-2xl font-semibold m-0">{t('set.title')}</h1>
        <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('set.subtitle')}</p>
      </div>

      {/* Section Tabs */}
      <div className="flex p-1 rounded-full w-fit" style={{ backgroundColor: 'var(--md-surface-container)' }}>
        {(
          [
            ['general', t('set.tabGeneral'), <Sliders key="g" className="w-3.5 h-3.5" />],
            ['oidc', t('set.tabOidc'), <ShieldCheck key="o" className="w-3.5 h-3.5" />],
            ['security', t('set.tabSecurity'), <KeyRound key="s" className="w-3.5 h-3.5" />],
          ] as const
        ).map(([id, label, icon]) => (
          <button
            key={id}
            onClick={() => setTab(id)}
            className="flex items-center gap-1.5 px-4 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer"
            style={{
              backgroundColor: tab === id ? 'var(--md-surface)' : 'transparent',
              color: tab === id ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
              boxShadow: tab === id ? 'var(--md-shadow-sm)' : undefined,
            }}
          >
            {icon}
            {label}
          </button>
        ))}
      </div>

      {/* TAB 1: GENERAL & INTEGRATIONS */}
      {tab === 'general' && (
        <form onSubmit={saveGeneral} className="space-y-5 max-w-4xl">
          <div className="md-card p-6 space-y-4">
            <h2 className="text-base font-semibold m-0">{t('set.generalTitle')}</h2>
            <div className="text-xs px-3.5 py-2.5 rounded-xl font-mono" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
              {t('set.dataDirLabel')} {dataDir}
            </div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.panelTitle')}</label>
                <input value={settings.panel_title || ''} onChange={(e) => setSettings({ ...settings, panel_title: e.target.value })} className="md-input" />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.languageLabel')}</label>
                <select value={locale} onChange={(e) => setLocale(e.target.value as 'zh-CN' | 'en')} className="md-select">
                  <option value="zh-CN">简体中文 (Chinese)</option>
                  <option value="en">English</option>
                </select>
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.baseUrl')}</label>
                <input value={settings.base_url || ''} onChange={(e) => setSettings({ ...settings, base_url: e.target.value })} className="md-input font-mono" placeholder="https://panel.example.com" />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.sessionTtl')}</label>
                <input type="number" min={1} max={720} value={settings.session_ttl_hours || 24} onChange={(e) => setSettings({ ...settings, session_ttl_hours: e.target.value })} className="md-input" />
              </div>
            </div>
            <div className="p-3.5 rounded-2xl" style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}>
              <label className="flex items-center gap-2.5 text-sm font-medium cursor-pointer">
                <input
                  type="checkbox"
                  checked={Boolean(settings.auto_sudo_on_enter)}
                  onChange={(e) => setSettings({ ...settings, auto_sudo_on_enter: e.target.checked })}
                />
                <ShieldCheck className="w-4 h-4" style={{ color: 'var(--md-warning)' }} />
                {t('set.autoSudoToggle')}
              </label>
              <p className="text-xs mt-1 mb-0 pl-6" style={{ color: 'var(--md-on-surface-muted)' }}>
                {t('set.autoSudoHint')}
              </p>
            </div>
          </div>

          <div className="md-card p-6 space-y-4">
            <h2 className="text-base font-semibold m-0">{t('set.integrationsTitle')}</h2>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.caddyMainConfig')}</label>
                <input value={settings.caddy_main_config || ''} onChange={(e) => setSettings({ ...settings, caddy_main_config: e.target.value })} className="md-input font-mono" placeholder="/etc/caddy/Caddyfile" />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.caddyAdminUrl')}</label>
                <input value={settings.caddy_admin_url || ''} onChange={(e) => setSettings({ ...settings, caddy_admin_url: e.target.value })} className="md-input font-mono" placeholder="http://127.0.0.1:2019" />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.dockerSocket')}</label>
                <input value={settings.docker_socket || ''} onChange={(e) => setSettings({ ...settings, docker_socket: e.target.value })} className="md-input font-mono" placeholder="/var/run/docker.sock" />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.podmanSocket')}</label>
                <input value={settings.podman_socket || ''} onChange={(e) => setSettings({ ...settings, podman_socket: e.target.value })} className="md-input font-mono" placeholder="/run/user/1000/podman/podman.sock" />
              </div>
            </div>
            <div className="flex justify-end">
              <button type="submit" disabled={saving} className="md-btn md-btn-filled">
                <Save className="w-4 h-4" />
                {saving ? t('common.saving') : t('set.saveGeneral')}
              </button>
            </div>
          </div>
        </form>
      )}

      {/* TAB 2: OIDC SSO */}
      {tab === 'oidc' && (
        <form onSubmit={saveOidc} className="space-y-5 max-w-4xl">
          <div className="md-card p-6 space-y-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2 className="text-base font-semibold m-0">{t('set.oidcHeading')}</h2>
                <p className="text-xs mt-0.5 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('set.oidcSub')}</p>
              </div>
              <label className="flex items-center gap-2 text-sm font-medium cursor-pointer">
                <input type="checkbox" checked={Boolean(oidc.oidc_enabled)} onChange={(e) => setOidc({ ...oidc, oidc_enabled: e.target.checked })} />
                {t('set.oidcEnable')}
              </label>
            </div>

            <div>
              <div className="text-xs font-medium mb-2" style={{ color: 'var(--md-on-surface-variant)' }}>{t('set.oidcPreset')}</div>
              <div className="flex flex-wrap gap-2">
                {presets.map((p) => (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => applyPreset(p.id)}
                    className="px-3.5 py-1.5 rounded-full text-xs font-medium cursor-pointer border transition-colors"
                    style={{
                      backgroundColor: oidc.oidc_preset === p.id ? 'var(--md-nav-active-bg)' : 'var(--md-surface)',
                      color: oidc.oidc_preset === p.id ? 'var(--md-nav-active-fg)' : 'var(--md-on-surface-variant)',
                      borderColor: oidc.oidc_preset === p.id ? 'transparent' : 'var(--md-outline-variant)',
                    }}
                  >
                    {p.name}
                  </button>
                ))}
              </div>
              {activePresetMeta?.notes && (
                <p className="text-xs mt-2 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{activePresetMeta.notes}</p>
              )}
            </div>

            <div className="p-3.5 rounded-2xl flex flex-wrap items-center justify-between gap-2" style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}>
              <div className="min-w-0">
                <div className="text-[11px] font-semibold uppercase tracking-wider" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('set.oidcRedirectLabel')}
                </div>
                <code className="text-xs font-mono break-all" style={{ color: 'var(--md-primary)' }}>
                  {oidc.oidc_redirect_uri || oidc.computed_redirect_uri}
                </code>
              </div>
              <button
                type="button"
                onClick={() => {
                  navigator.clipboard.writeText(oidc.oidc_redirect_uri || oidc.computed_redirect_uri)
                  toast.success(t('common.copied'))
                }}
                className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
              >
                <Copy className="w-3.5 h-3.5" />
                {t('set.oidcCopyUri')}
              </button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.oidcDisplayName')}</label>
                <input value={oidc.oidc_provider_name} onChange={(e) => setOidc({ ...oidc, oidc_provider_name: e.target.value })} className="md-input" placeholder="Google / Authentik" />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.oidcScopes')}</label>
                <input value={oidc.oidc_scopes} onChange={(e) => setOidc({ ...oidc, oidc_scopes: e.target.value })} className="md-input font-mono" placeholder="openid profile email" />
              </div>
            </div>

            <div>
              <label className="block text-xs font-medium mb-1">{t('set.oidcIssuer')}</label>
              <div className="flex gap-2">
                <input value={oidc.oidc_issuer_url} onChange={(e) => setOidc({ ...oidc, oidc_issuer_url: e.target.value })} className="md-input font-mono flex-1" placeholder="https://accounts.google.com" />
                <button type="button" onClick={testDiscovery} disabled={testingOidc} className="md-btn md-btn-tonal md-btn-sm">
                  <FlaskConical className="w-4 h-4" />
                  {testingOidc ? t('set.oidcTesting') : t('set.oidcTest')}
                </button>
              </div>
              {discoveryResult && (
                <div className="mt-2.5 p-3 rounded-xl text-xs space-y-1" style={{ backgroundColor: 'var(--md-success-bg)', color: 'var(--md-success)' }}>
                  <div className="font-semibold flex items-center gap-1.5">
                    <CheckCircle2 className="w-4 h-4" />
                    {discoveryResult.issuer}
                  </div>
                  <div className="font-mono opacity-90 truncate">Auth: {discoveryResult.authorization_endpoint}</div>
                  <div className="font-mono opacity-90 truncate">JWKS: {discoveryResult.jwks_uri}</div>
                </div>
              )}
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.oidcClientId')}</label>
                <input value={oidc.oidc_client_id} onChange={(e) => setOidc({ ...oidc, oidc_client_id: e.target.value })} className="md-input font-mono" />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">{t('set.oidcClientSecret')}</label>
                <input type="password" value={oidc.oidc_client_secret} onChange={(e) => setOidc({ ...oidc, oidc_client_secret: e.target.value })} className="md-input font-mono" placeholder={oidc.oidc_has_secret ? '••••••••' : ''} />
              </div>
            </div>

            <div>
              <label className="block text-xs font-medium mb-1">{t('set.oidcRedirectOverride')}</label>
              <input value={oidc.oidc_redirect_uri} onChange={(e) => setOidc({ ...oidc, oidc_redirect_uri: e.target.value })} className="md-input font-mono" placeholder={oidc.computed_redirect_uri} />
            </div>

            <div className="pt-3 border-t space-y-3" style={{ borderColor: 'var(--md-outline-variant)' }}>
              <div>
                <h3 className="text-sm font-semibold m-0">{t('set.oidcPolicyTitle')}</h3>
                <p className="text-xs mt-0.5 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('set.oidcPolicySub')}</p>
              </div>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-medium mb-1">{t('set.oidcAllowedEmails')}</label>
                  <input value={emailsText} onChange={(e) => setEmailsText(e.target.value)} className="md-input font-mono" placeholder="alice@company.com" />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">{t('set.oidcAllowedDomains')}</label>
                  <input value={domainsText} onChange={(e) => setDomainsText(e.target.value)} className="md-input font-mono" placeholder="company.com" />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">{t('set.oidcAllowedGroups')}</label>
                  <input value={groupsText} onChange={(e) => setGroupsText(e.target.value)} className="md-input font-mono" placeholder="server-admins, devops" />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">{t('set.oidcGroupsClaim')}</label>
                  <input value={oidc.oidc_groups_claim} onChange={(e) => setOidc({ ...oidc, oidc_groups_claim: e.target.value })} className="md-input font-mono" placeholder="groups" />
                </div>
              </div>
            </div>

            <div className="flex flex-wrap gap-6 pt-2">
              <label className="flex items-center gap-2 text-xs cursor-pointer">
                <input type="checkbox" checked={Boolean(oidc.allow_local_login)} onChange={(e) => setOidc({ ...oidc, allow_local_login: e.target.checked })} />
                {t('set.oidcAllowLocal')}
              </label>
              <label className="flex items-center gap-2 text-xs cursor-pointer">
                <input type="checkbox" checked={Boolean(oidc.oidc_auto_redirect)} onChange={(e) => setOidc({ ...oidc, oidc_auto_redirect: e.target.checked })} />
                {t('set.oidcAutoRedirect')}
              </label>
            </div>

            <div className="flex items-center justify-between pt-2">
              <span className="text-[11px]" style={{ color: 'var(--md-on-surface-muted)' }}>
                {t('set.oidcRecoveryHint')} <code className="font-mono">star-panel reset-auth</code>
              </span>
              <button type="submit" disabled={saving} className="md-btn md-btn-filled">
                <Save className="w-4 h-4" />
                {saving ? t('common.saving') : t('set.saveOidc')}
              </button>
            </div>
          </div>
        </form>
      )}

      {/* TAB 3: SECURITY & SESSIONS */}
      {tab === 'security' && (
        <div className="space-y-5 max-w-4xl">
          {status?.user?.auth_method === 'local' && (
            <form onSubmit={handlePasswordChange} className="md-card p-6 space-y-4">
              <h2 className="text-base font-semibold m-0">{t('set.changePwTitle')}</h2>
              <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                <input type="password" required placeholder={t('set.curPw')} value={pwForm.current_password} onChange={(e) => setPwForm({ ...pwForm, current_password: e.target.value })} className="md-input" />
                <input type="password" required minLength={6} placeholder={t('set.newPw')} value={pwForm.new_password} onChange={(e) => setPwForm({ ...pwForm, new_password: e.target.value })} className="md-input" />
                <input type="password" required minLength={6} placeholder={t('set.confirmPw')} value={pwForm.confirm} onChange={(e) => setPwForm({ ...pwForm, confirm: e.target.value })} className="md-input" />
              </div>
              <div className="flex justify-end">
                <button type="submit" className="md-btn md-btn-filled md-btn-sm">{t('set.updatePw')}</button>
              </div>
            </form>
          )}

          <div className="md-card p-6 space-y-3">
            <h2 className="text-base font-semibold m-0">{t('set.activeSessions', { count: sessions.length })}</h2>
            <div className="divide-y" style={{ borderColor: 'var(--md-outline-variant)' }}>
              {sessions.map((s) => (
                <div key={s.id} className="py-3 flex flex-wrap items-center justify-between gap-3 text-xs">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold">{s.display_name || s.username}</span>
                      <StatusBadge tone={s.auth_method === 'oidc' ? 'primary' : 'neutral'}>{s.auth_method}</StatusBadge>
                      {s.is_current && <StatusBadge tone="success">{t('set.currentSession')}</StatusBadge>}
                    </div>
                    <div className="mt-1 font-mono truncate max-w-xl" style={{ color: 'var(--md-on-surface-muted)' }}>
                      IP: {s.ip_address || 'local'} · {t('set.lastSeen')}: {formatTimestamp(s.last_seen_at)} · {s.user_agent}
                    </div>
                  </div>
                  {!s.is_current && (
                    <button onClick={() => revokeSession(s.id)} className="md-btn md-btn-danger md-btn-sm py-1 text-xs">
                      <Trash2 className="w-3.5 h-3.5" />
                      {t('set.revoke')}
                    </button>
                  )}
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

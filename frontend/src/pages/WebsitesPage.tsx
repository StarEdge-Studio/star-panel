import React, { useEffect, useMemo, useState } from 'react'
import {
  Globe,
  Plus,
  RefreshCw,
  CheckCircle2,
  AlertCircle,
  Play,
  History,
  Copy,
  Trash2,
  Pencil,
  Code2,
  Shield,
  ShieldAlert,
  ShieldCheck,
  ArrowUpRight,
  RotateCcw,
  FileCode,
  Sliders,
  Lock,
  Save,
  Search,
  Wand2,
  AlertTriangle,
} from 'lucide-react'
import { api } from '../lib/api'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { formatTimestamp } from '../lib/format'
import { StatusBadge } from '../components/StatusBadge'
import { Modal, SideDrawer } from '../components/Modal'
import { CodeEditor } from '../components/CodeEditor'

interface CaddySite {
  id: string
  index: number
  name: string
  domains: string[]
  site_type: 'proxy' | 'static' | 'redirect' | 'raw'
  enabled: boolean
  config: Record<string, any>
  caddyfile_content: string
  summary?: string
  has_custom_directives?: boolean
  syntax_warning?: string
  start_line: number
  end_line: number
  updated_at?: number
}

interface GlobalOptionsState {
  email: string
  auto_https: string
  admin: string
  http_port: string
  https_port: string
  default_sni: string
  default_bind: string
  acme_ca: string
  grace_period: string
  local_certs: boolean
  debug: boolean
  extra_directives: string
}

const DEFAULT_GLOBAL: GlobalOptionsState = {
  email: '',
  auto_https: '',
  admin: '',
  http_port: '',
  https_port: '',
  default_sni: '',
  default_bind: '',
  acme_ca: '',
  grace_period: '',
  local_certs: false,
  debug: false,
  extra_directives: '',
}

const DEFAULT_FORM = {
  name: '',
  domainsText: '',
  site_type: 'proxy' as 'proxy' | 'static' | 'redirect' | 'raw',
  enabled: true,
  tls_mode: 'auto',
  tls_email: '',
  tls_cert_path: '',
  tls_key_path: '',
  upstreamsText: '127.0.0.1:8080',
  lb_policy: '',
  upstream_insecure_tls: false,
  health_uri: '',
  root_dir: '/var/www/html',
  spa_fallback: true,
  browse: false,
  redirect_target: 'https://example.com',
  redirect_code: 308,
  preserve_uri: true,
  compression: false,
  security_headers: false,
  access_log: false,
  access_log_path: '',
  allow_ips_text: '',
  max_body_size: '',
  extra_directives: '',
  raw_caddyfile: '',
}

export function WebsitesPage() {
  const { status: authStatus } = useAuth()
  const toast = useToast()
  const { t } = useI18n()

  const [status, setStatus] = useState<any>(null)
  const [sites, setSites] = useState<CaddySite[]>([])
  const [globalBlock, setGlobalBlock] = useState<any>(null)
  const [importsList, setImportsList] = useState<Array<{ line: number; directive: string }>>([])
  const [fullCaddyfile, setFullCaddyfile] = useState('')
  const [readError, setReadError] = useState('')
  const [snapshots, setSnapshots] = useState<any[]>([])
  const [loading, setLoading] = useState(true)
  const [applying, setApplying] = useState(false)
  const [validating, setValidating] = useState(false)
  const [saving, setSaving] = useState(false)
  const [search, setSearch] = useState('')

  // Site editor modal state (supports both visual form & direct per-site Caddyfile edit)
  const [editorOpen, setEditorOpen] = useState(false)
  const [editorTab, setEditorTab] = useState<'form' | 'raw'>('form')
  const [editingSite, setEditingSite] = useState<CaddySite | null>(null)
  const [form, setForm] = useState(DEFAULT_FORM)
  const [siteRawText, setSiteRawText] = useState('')
  const [livePreview, setLivePreview] = useState('')
  const [autoReloadOnSave, setAutoReloadOnSave] = useState(true)

  // Global options modal state
  const [globalOpen, setGlobalOpen] = useState(false)
  const [globalTab, setGlobalTab] = useState<'form' | 'raw'>('form')
  const [globalForm, setGlobalForm] = useState<GlobalOptionsState>(DEFAULT_GLOBAL)
  const [globalRawText, setGlobalRawText] = useState('')
  const [globalPreview, setGlobalPreview] = useState('')

  // Full Caddyfile drawer & Snapshots drawer
  const [rawOpen, setRawOpen] = useState(false)
  const [rawDraft, setRawDraft] = useState('')
  const [snapshotsOpen, setSnapshotsOpen] = useState(false)

  const canWrite = Boolean(status?.can_write)
  const caddyfilePath = status?.caddyfile_path || '/etc/caddy/Caddyfile'

  const triggerSudoElevation = () => {
    window.dispatchEvent(new CustomEvent('star-panel:request-sudo'))
  }

  const loadAll = async () => {
    setLoading(true)
    try {
      const [st, si] = await Promise.all([api('/api/caddy/status'), api('/api/caddy/sites')])
      setStatus(st)
      setSites(si.sites || [])
      setGlobalBlock(si.global_options || null)
      setImportsList(si.imports || [])
      setFullCaddyfile(si.full_caddyfile || '')
      setReadError(si.read_error || '')
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  // Reload whenever sudo elevation changes so read-only / writable state updates immediately
  useEffect(() => {
    loadAll()
  }, [authStatus?.sudo?.active])

  const filteredSites = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return sites
    return sites.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        s.domains.some((d) => d.toLowerCase().includes(q)) ||
        (s.summary || '').toLowerCase().includes(q) ||
        s.site_type.toLowerCase().includes(q)
    )
  }, [sites, search])

  const globalSummaryTags = useMemo(() => {
    const opts = globalBlock?.options || {}
    const tags: string[] = []
    if (opts.auto_https) tags.push(`auto_https: ${opts.auto_https}`)
    if (opts.email) tags.push(`email: ${opts.email}`)
    if (opts.admin) tags.push(`admin: ${opts.admin}`)
    if (opts.http_port) tags.push(`http_port: ${opts.http_port}`)
    if (opts.https_port) tags.push(`https_port: ${opts.https_port}`)
    if (opts.local_certs) tags.push('local_certs')
    if (opts.debug) tags.push('debug')
    return tags
  }, [globalBlock])

  const buildPayloadFromForm = (f: typeof DEFAULT_FORM) => {
    const domains = f.domainsText.split(/[\n,]+/).map((s) => s.trim()).filter(Boolean)
    const upstreams = f.upstreamsText.split(/[\n,]+/).map((s) => s.trim()).filter(Boolean)
    const allow_ips = f.allow_ips_text.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean)
    return {
      name: f.name.trim() || domains[0] || 'New Site',
      domains,
      site_type: f.site_type,
      enabled: f.enabled,
      config: {
        tls_mode: f.tls_mode,
        tls_email: f.tls_email,
        tls_cert_path: f.tls_cert_path,
        tls_key_path: f.tls_key_path,
        upstreams,
        lb_policy: f.lb_policy,
        upstream_insecure_tls: f.upstream_insecure_tls,
        health_uri: f.health_uri,
        root_dir: f.root_dir,
        spa_fallback: f.spa_fallback,
        browse: f.browse,
        redirect_target: f.redirect_target,
        redirect_code: Number(f.redirect_code) || 308,
        preserve_uri: f.preserve_uri,
        compression: f.compression,
        security_headers: f.security_headers,
        access_log: f.access_log,
        access_log_path: f.access_log_path,
        allow_ips,
        max_body_size: f.max_body_size,
        extra_directives: f.extra_directives,
        raw_caddyfile: f.raw_caddyfile,
      },
    }
  }

  // Live preview for site visual builder
  useEffect(() => {
    if (!editorOpen || editorTab !== 'form') return
    let cancelled = false
    const timer = setTimeout(() => {
      api('/api/caddy/sites/preview', { method: 'POST', json: buildPayloadFromForm(form) })
        .then((res) => {
          if (!cancelled) setLivePreview(res.caddyfile || '')
        })
        .catch(() => {})
    }, 60)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [form, editorOpen, editorTab])

  // Live preview for global options form
  useEffect(() => {
    if (!globalOpen || globalTab !== 'form') return
    let cancelled = false
    const timer = setTimeout(() => {
      api('/api/caddy/global/preview', { method: 'POST', json: { mode: 'form', options: globalForm } })
        .then((res) => {
          if (!cancelled) setGlobalPreview(res.raw_block || '')
        })
        .catch(() => {})
    }, 60)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [globalForm, globalOpen, globalTab])

  const openCreate = () => {
    if (!canWrite) {
      toast.info(t('caddy.readOnlyBanner', { path: caddyfilePath }))
      return
    }
    setEditingSite(null)
    setForm(DEFAULT_FORM)
    setSiteRawText('example.com {\n\treverse_proxy 127.0.0.1:8080\n}\n')
    setEditorTab('form')
    setEditorOpen(true)
  }

  const openEdit = (site: CaddySite, preferRaw = false) => {
    const c = site.config || {}
    setEditingSite(site)
    setForm({
      ...DEFAULT_FORM,
      name: site.name,
      domainsText: (site.domains || []).join(', '),
      site_type: site.site_type,
      enabled: site.enabled,
      tls_mode: c.tls_mode || 'auto',
      tls_email: c.tls_email || '',
      tls_cert_path: c.tls_cert_path || '',
      tls_key_path: c.tls_key_path || '',
      upstreamsText: (c.upstreams && c.upstreams.length ? c.upstreams : ['127.0.0.1:8080']).join('\n'),
      lb_policy: c.lb_policy || '',
      upstream_insecure_tls: Boolean(c.upstream_insecure_tls),
      health_uri: c.health_uri || '',
      root_dir: c.root_dir || '/var/www/html',
      spa_fallback: Boolean(c.spa_fallback),
      browse: Boolean(c.browse),
      redirect_target: c.redirect_target || 'https://example.com',
      redirect_code: c.redirect_code || 308,
      preserve_uri: c.preserve_uri !== false,
      compression: Boolean(c.compression),
      security_headers: Boolean(c.security_headers),
      access_log: Boolean(c.access_log),
      access_log_path: c.access_log_path || '',
      allow_ips_text: (c.allow_ips || []).join(', '),
      max_body_size: c.max_body_size || '',
      extra_directives: c.extra_directives || '',
      raw_caddyfile: site.caddyfile_content || '',
    })
    setSiteRawText(site.caddyfile_content || '')
    setEditorTab(preferRaw || site.site_type === 'raw' || site.has_custom_directives ? 'raw' : 'form')
    setEditorOpen(true)
  }

  const notifyMutationResult = (res: any, successLabel: string) => {
    if (res?.reload_result && !res.reload_result.ok) {
      toast.info(`${successLabel}（但重载失败：${res.reload_result.error || '未知原因'}）`)
    } else if (res?.reloaded) {
      toast.success(`${successLabel}，Caddy 已重载`)
    } else {
      toast.success(successLabel)
    }
  }

  const handleSaveSite = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!canWrite) return
    setSaving(true)
    try {
      let payload: any
      if (editorTab === 'raw') {
        payload = {
          name: editingSite?.name || '',
          domains: editingSite?.domains || [],
          site_type: 'raw',
          enabled: editingSite ? editingSite.enabled : form.enabled,
          edit_mode: 'raw',
          raw_caddyfile: siteRawText,
          auto_reload: autoReloadOnSave,
        }
      } else {
        payload = {
          ...buildPayloadFromForm(form),
          edit_mode: 'form',
          auto_reload: autoReloadOnSave,
        }
      }

      let res: any
      if (editingSite) {
        res = await api(`/api/caddy/sites/${editingSite.id}`, { method: 'PUT', json: payload })
      } else {
        res = await api('/api/caddy/sites', { method: 'POST', json: payload })
      }
      notifyMutationResult(res, t('common.save'))
      setEditorOpen(false)
      await loadAll()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSaving(false)
    }
  }

  const handleToggleEnabled = async (site: CaddySite) => {
    if (!canWrite) return
    try {
      const res = await api(`/api/caddy/sites/${site.id}`, {
        method: 'PUT',
        json: {
          name: site.name,
          domains: site.domains,
          site_type: site.site_type,
          enabled: !site.enabled,
          toggle_only: true,
          auto_reload: autoReloadOnSave,
        },
      })
      notifyMutationResult(res, `${site.name}: ${site.enabled ? t('common.disabled') : t('common.enabled')}`)
      await loadAll()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleDeleteSite = async (site: CaddySite) => {
    if (!canWrite) return
    if (!window.confirm(t('caddy.confirmDelete', { name: site.name }))) return
    try {
      const res = await api(`/api/caddy/sites/${site.id}?auto_reload=${autoReloadOnSave ? 'true' : 'false'}`, {
        method: 'DELETE',
      })
      notifyMutationResult(res, `${t('common.delete')}: ${site.name}`)
      await loadAll()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const openGlobalModal = () => {
    const opts = { ...DEFAULT_GLOBAL, ...(globalBlock?.options || {}) }
    setGlobalForm(opts)
    setGlobalRawText(globalBlock?.raw_block || '')
    setGlobalTab('form')
    setGlobalOpen(true)
  }

  const handleSaveGlobal = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!canWrite) return
    setSaving(true)
    try {
      const res = await api('/api/caddy/global', {
        method: 'PUT',
        json: {
          mode: globalTab,
          options: globalForm,
          raw_block: globalRawText,
          auto_reload: autoReloadOnSave,
        },
      })
      notifyMutationResult(res, t('caddy.globalSave'))
      setGlobalOpen(false)
      await loadAll()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSaving(false)
    }
  }

  const openFullRawDrawer = () => {
    setRawDraft(fullCaddyfile)
    setRawOpen(true)
  }

  const handleSaveFullRaw = async (andReload: boolean) => {
    if (!canWrite) return
    setSaving(true)
    try {
      const res = await api('/api/caddy/raw', {
        method: 'PUT',
        json: {
          content: rawDraft,
          comment: 'Edited full Caddyfile',
          validate_syntax: true,
          auto_reload: andReload,
        },
      })
      notifyMutationResult(res, t('caddy.saveFile'))
      setRawOpen(false)
      await loadAll()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSaving(false)
    }
  }

  const handleFormatText = async (text: string, onResult: (formatted: string) => void) => {
    try {
      const res = await api('/api/caddy/format', { method: 'POST', json: { caddyfile: text } })
      if (res.ok && typeof res.formatted === 'string') {
        onResult(res.formatted)
        toast.success('Caddyfile 已格式化')
      } else {
        toast.error(res.error || '格式化失败')
      }
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleValidate = async (textOverride?: string) => {
    setValidating(true)
    try {
      const res = await api('/api/caddy/validate', {
        method: 'POST',
        json: { caddyfile: textOverride !== undefined ? textOverride : fullCaddyfile },
      })
      if (res.valid) toast.success(res.warning ? `语法通过 (${res.method}) — ${res.warning}` : `Caddyfile 语法校验通过 (${res.method})`)
      else toast.error(res.error || '语法校验失败')
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setValidating(false)
    }
  }

  const handleReload = async () => {
    if (!canWrite) return
    setApplying(true)
    try {
      const res = await api('/api/caddy/apply', { method: 'POST', json: { comment: 'Manual reload from Web UI' } })
      if (res.ok) {
        toast.success(res.message || t('caddy.applyReload'))
      } else {
        toast.error(res.error || '重载失败')
      }
      await loadAll()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setApplying(false)
    }
  }

  const openSnapshots = async () => {
    setSnapshotsOpen(true)
    try {
      const data = await api('/api/caddy/snapshots')
      setSnapshots(data.snapshots || [])
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleRollback = async (id: number) => {
    if (!canWrite) return
    if (!window.confirm(t('caddy.confirmRollback', { id }))) return
    try {
      const res = await api(`/api/caddy/snapshots/${id}/rollback`, {
        method: 'POST',
        json: { auto_reload: autoReloadOnSave },
      })
      notifyMutationResult(res, `已回滚到快照 #${id}`)
      setSnapshotsOpen(false)
      await loadAll()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  return (
    <div className="space-y-5 animate-fade-in">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2 flex-wrap">
            <h1 className="text-2xl font-semibold m-0">{t('caddy.title')}</h1>
            <StatusBadge tone={canWrite ? 'success' : 'warning'} dot>
              {canWrite ? t('caddy.writableBadge') : t('caddy.readOnlyBadge')}
            </StatusBadge>
            <StatusBadge tone={status?.admin_reachable ? 'primary' : 'neutral'} dot>
              {status?.admin_reachable ? t('caddy.apiConnected') : t('caddy.dropinMode')}
            </StatusBadge>
            {status?.cli_version && <StatusBadge tone="neutral">{status.cli_version}</StatusBadge>}
          </div>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('caddy.subtitle')}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button onClick={openGlobalModal} className="md-btn md-btn-outlined md-btn-sm">
            <Sliders className="w-4 h-4" />
            {t('caddy.globalSettings')}
          </button>
          <button onClick={openFullRawDrawer} className="md-btn md-btn-outlined md-btn-sm">
            <FileCode className="w-4 h-4" />
            {t('caddy.caddyfile')}
          </button>
          <button onClick={openSnapshots} className="md-btn md-btn-outlined md-btn-sm">
            <History className="w-4 h-4" />
            {t('caddy.snapshots')}
          </button>
          <button onClick={() => handleValidate()} disabled={validating} className="md-btn md-btn-outlined md-btn-sm">
            <CheckCircle2 className="w-4 h-4" />
            {validating ? t('caddy.checking') : t('caddy.validate')}
          </button>
          <button onClick={handleReload} disabled={applying || !canWrite} className="md-btn md-btn-tonal md-btn-sm">
            <Play className="w-4 h-4" />
            {applying ? t('caddy.applying') : t('caddy.applyReload')}
          </button>
          <button onClick={openCreate} disabled={!canWrite} className="md-btn md-btn-filled md-btn-sm">
            <Plus className="w-4 h-4" />
            {t('caddy.addSite')}
          </button>
        </div>
      </div>

      {/* Read-only sudo prompt banner */}
      {status && !canWrite && (
        <div
          className="rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs"
          style={{ backgroundColor: 'var(--md-warning-bg)', color: 'var(--md-warning)', border: '1px solid color-mix(in srgb, var(--md-warning) 28%, transparent)' }}
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <Lock className="w-4 h-4 shrink-0" />
            <span>{t('caddy.readOnlyBanner', { path: caddyfilePath })}</span>
          </div>
          {authStatus?.sudo?.available && (
            <button
              onClick={triggerSudoElevation}
              className="md-btn md-btn-sm py-1 text-xs"
              style={{ backgroundColor: 'var(--md-warning)', color: '#fff' }}
            >
              <ShieldAlert className="w-3.5 h-3.5" />
              {t('caddy.enableSudoNow')}
            </button>
          )}
        </div>
      )}

      {/* Read error banner */}
      {readError && (
        <div
          className="rounded-2xl px-4 py-3 flex items-center gap-2.5 text-xs"
          style={{ backgroundColor: 'var(--md-error-bg)', color: 'var(--md-error)' }}
        >
          <AlertCircle className="w-4 h-4 shrink-0" />
          <span>{readError}</span>
        </div>
      )}

      {/* Info & Global Options Strip */}
      {status && (
        <div
          className="rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs"
          style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}
        >
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 min-w-0">
            <span className="inline-flex items-center gap-1.5">
              {canWrite ? (
                <ShieldCheck className="w-4 h-4 shrink-0" style={{ color: 'var(--md-success)' }} />
              ) : (
                <Lock className="w-4 h-4 shrink-0" style={{ color: 'var(--md-warning)' }} />
              )}
              <span className="font-medium">{t('caddy.configFileLabel')}</span>
              <code className="font-mono px-1.5 py-0.5 rounded" style={{ backgroundColor: 'var(--md-surface)' }}>
                {caddyfilePath}
              </code>
            </span>
            <span className="opacity-30">|</span>
            <span>
              <span className="font-medium">{t('caddy.adminEndpoint')}</span>{' '}
              <code className="font-mono">{status.admin_url}</code>
            </span>
            {globalSummaryTags.length > 0 && (
              <>
                <span className="opacity-30">|</span>
                <button
                  onClick={openGlobalModal}
                  className="inline-flex items-center gap-1.5 bg-transparent border-0 p-0 cursor-pointer text-xs"
                  style={{ color: 'var(--md-primary)' }}
                >
                  <Sliders className="w-3.5 h-3.5" />
                  <span className="font-mono">{globalSummaryTags.join(' · ')}</span>
                </button>
              </>
            )}
            {importsList.length > 0 && (
              <>
                <span className="opacity-30">|</span>
                <span className="font-mono" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {importsList.map((imp) => imp.directive).join(' ; ')}
                </span>
              </>
            )}
          </div>

          <div className="flex items-center gap-2 w-full sm:w-auto">
            {sites.length > 3 && (
              <div className="relative flex-1 sm:flex-none">
                <Search className="w-3.5 h-3.5 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" style={{ color: 'var(--md-on-surface-muted)' }} />
                <input
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder={t('caddy.searchPlaceholder')}
                  className="md-input py-1 pl-8 pr-3 text-xs w-full sm:w-52"
                />
              </div>
            )}
            <button onClick={loadAll} className="md-btn-icon p-1.5 shrink-0" title={t('common.refresh')}>
              <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>
      )}

      {/* Site List */}
      {filteredSites.length === 0 ? (
        <div className="md-card p-12 text-center">
          <div className="w-14 h-14 rounded-2xl mx-auto mb-4 flex items-center justify-center" style={{ backgroundColor: 'var(--md-primary-container)', color: 'var(--md-on-primary-container)' }}>
            <Globe className="w-7 h-7" />
          </div>
          <h3 className="text-lg font-semibold m-0">{t('caddy.emptyTitle')}</h3>
          <p className="text-sm max-w-md mx-auto mt-1.5 mb-5" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('caddy.emptyDesc')}
          </p>
          {canWrite && (
            <button onClick={openCreate} className="md-btn md-btn-filled">
              <Plus className="w-4 h-4" />
              {t('caddy.createFirst')}
            </button>
          )}
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {filteredSites.map((site) => {
            const c = site.config || {}
            const tlsMode = c.tls_mode || 'auto'
            const primaryDomain = site.domains[0] || ''
            const href =
              primaryDomain && !primaryDomain.startsWith(':')
                ? primaryDomain.startsWith('http')
                  ? primaryDomain
                  : `${tlsMode === 'off' ? 'http' : 'https'}://${primaryDomain}`
                : ''

            return (
              <div
                key={site.id}
                className="md-card p-5 flex flex-col gap-3.5"
                style={{ opacity: site.enabled ? 1 : 0.72 }}
              >
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <h3 className="text-base font-semibold m-0 truncate font-mono">{site.name}</h3>
                      <StatusBadge tone={site.enabled ? 'success' : 'neutral'} dot>
                        {site.enabled ? t('common.enabled') : t('common.disabled')}
                      </StatusBadge>
                      <StatusBadge tone="primary">{site.site_type.toUpperCase()}</StatusBadge>
                      <StatusBadge tone={tlsMode === 'off' ? 'neutral' : 'purple'}>
                        <Shield className="w-3 h-3" />
                        {tlsMode === 'auto'
                          ? t('caddy.autoHttps')
                          : tlsMode === 'internal'
                          ? t('caddy.internalTls')
                          : tlsMode === 'custom'
                          ? t('caddy.customCert')
                          : t('caddy.httpOnly')}
                      </StatusBadge>
                      {site.syntax_warning && (
                        <StatusBadge tone="warning">
                          <AlertTriangle className="w-3 h-3" />
                          {site.syntax_warning}
                        </StatusBadge>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 mt-2">
                      {site.domains.map((d) => (
                        <span key={d} className="text-xs font-mono px-2 py-0.5 rounded-lg" style={{ backgroundColor: 'var(--md-surface-container)', color: 'var(--md-on-surface)' }}>
                          {d}
                        </span>
                      ))}
                      {href && (
                        <a href={href} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 text-xs no-underline hover:underline" style={{ color: 'var(--md-primary)' }}>
                          {t('caddy.openSite')} <ArrowUpRight className="w-3.5 h-3.5" />
                        </a>
                      )}
                    </div>
                  </div>
                </div>

                <div className="text-xs font-mono px-3 py-2 rounded-xl flex flex-wrap items-center justify-between gap-2" style={{ backgroundColor: 'var(--md-surface-container-low)', color: 'var(--md-on-surface-variant)' }}>
                  <span className="truncate">
                    {site.summary ||
                      (site.site_type === 'proxy'
                        ? `reverse_proxy → ${(c.upstreams || []).join(', ')}`
                        : site.site_type === 'static'
                        ? `file_server → ${c.root_dir || '.'}${c.spa_fallback ? ' (SPA)' : ''}`
                        : site.site_type === 'redirect'
                        ? `redir ${c.redirect_code || 308} → ${c.redirect_target}`
                        : 'Custom Caddyfile')}
                  </span>
                  {c.max_body_size && (
                    <span className="text-[11px] px-1.5 py-0.5 rounded" style={{ backgroundColor: 'var(--md-surface)' }}>
                      max_body: {c.max_body_size}
                    </span>
                  )}
                </div>

                <div className="flex items-center justify-between gap-2 pt-1 flex-wrap">
                  <span className="text-[11px] font-mono" style={{ color: 'var(--md-on-surface-muted)' }}>
                    {t('caddy.lineRange', { start: site.start_line + 1, end: site.end_line + 1 })}
                  </span>
                  <div className="flex items-center gap-1.5">
                    <button
                      onClick={() => openEdit(site, true)}
                      className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
                    >
                      <Code2 className="w-3.5 h-3.5" />
                      {canWrite ? t('caddy.editCaddyfile') : t('caddy.viewCaddyfile')}
                    </button>
                    <button
                      onClick={() => openEdit(site, false)}
                      className="md-btn md-btn-tonal md-btn-sm py-1 text-xs"
                    >
                      <Pencil className="w-3.5 h-3.5" />
                      {t('common.edit')}
                    </button>
                    <button
                      onClick={() => handleToggleEnabled(site)}
                      disabled={!canWrite}
                      className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
                    >
                      {site.enabled ? t('common.disable') : t('common.enable')}
                    </button>
                    <button
                      onClick={() => handleDeleteSite(site)}
                      disabled={!canWrite}
                      className="md-btn-icon p-1.5"
                      style={{ color: 'var(--md-error)' }}
                      title={t('common.delete')}
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      )}

      {/* Site Editor Modal (Visual Form + Direct Per-Site Caddyfile Editor) */}
      <Modal
        open={editorOpen}
        onClose={() => setEditorOpen(false)}
        title={editingSite ? `${t('caddy.editModalTitle')} · ${editingSite.name}` : t('caddy.createModalTitle')}
        subtitle={
          editingSite
            ? `${caddyfilePath} · ${t('caddy.lineRange', { start: editingSite.start_line + 1, end: editingSite.end_line + 1 })}`
            : t('caddy.builderSubtitle')
        }
        maxWidth="max-w-5xl"
        footer={
          <div className="w-full flex flex-wrap items-center justify-between gap-3">
            {canWrite ? (
              <label className="flex items-center gap-2 text-xs cursor-pointer">
                <input
                  type="checkbox"
                  checked={autoReloadOnSave}
                  onChange={(e) => setAutoReloadOnSave(e.target.checked)}
                />
                {t('caddy.autoReloadCheck')}
              </label>
            ) : (
              <span className="text-xs flex items-center gap-1.5" style={{ color: 'var(--md-warning)' }}>
                <Lock className="w-3.5 h-3.5" />
                {t('caddy.readOnlyBadge')}
              </span>
            )}
            <div className="flex items-center gap-2">
              <button type="button" onClick={() => setEditorOpen(false)} className="md-btn md-btn-outlined">
                {t('common.cancel')}
              </button>
              {canWrite ? (
                <button type="submit" form="caddy-site-form" disabled={saving} className="md-btn md-btn-filled">
                  <Save className="w-4 h-4" />
                  {saving ? t('common.saving') : autoReloadOnSave ? t('caddy.saveAndReload') : t('files.saveChanges')}
                </button>
              ) : (
                authStatus?.sudo?.available && (
                  <button
                    type="button"
                    onClick={triggerSudoElevation}
                    className="md-btn md-btn-tonal"
                  >
                    <ShieldAlert className="w-4 h-4" />
                    {t('caddy.enableSudoNow')}
                  </button>
                )
              )}
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          {/* Mode Switcher */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex p-1 rounded-full w-fit" style={{ backgroundColor: 'var(--md-surface-container)' }}>
              {(
                [
                  ['form', t('caddy.tabForm'), <Pencil key="f" className="w-3.5 h-3.5" />],
                  ['raw', t('caddy.tabRaw'), <Code2 key="r" className="w-3.5 h-3.5" />],
                ] as const
              ).map(([tabKey, label, icon]) => (
                <button
                  key={tabKey}
                  type="button"
                  onClick={() => {
                    if (tabKey === 'raw' && !editingSite && livePreview) {
                      setSiteRawText(livePreview)
                    }
                    setEditorTab(tabKey)
                  }}
                  className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer"
                  style={{
                    backgroundColor: editorTab === tabKey ? 'var(--md-surface)' : 'transparent',
                    color: editorTab === tabKey ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
                    boxShadow: editorTab === tabKey ? 'var(--md-shadow-sm)' : undefined,
                  }}
                >
                  {icon}
                  {label}
                </button>
              ))}
            </div>

            {editorTab === 'raw' && (
              <div className="flex items-center gap-2">
                {canWrite && (
                  <button
                    type="button"
                    onClick={() => handleFormatText(siteRawText, setSiteRawText)}
                    className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
                  >
                    <Wand2 className="w-3.5 h-3.5" />
                    {t('caddy.formatBtn')}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => handleValidate(siteRawText)}
                  disabled={validating}
                  className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
                >
                  <CheckCircle2 className="w-3.5 h-3.5" />
                  {t('caddy.validate')}
                </button>
              </div>
            )}
          </div>

          <form id="caddy-site-form" onSubmit={handleSaveSite}>
            {editorTab === 'raw' ? (
              <div className="space-y-2.5">
                <p className="text-xs m-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('caddy.rawEditHint', { path: caddyfilePath })}
                </p>
                <CodeEditor
                  value={siteRawText}
                  onChange={setSiteRawText}
                  readOnly={!canWrite}
                  minHeight="400px"
                  label={editingSite ? `${editingSite.name} (Caddyfile)` : 'site.caddy'}
                />
              </div>
            ) : (
              <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
                <div className="lg:col-span-7 space-y-4">
                  {editingSite?.has_custom_directives && (
                    <div
                      className="rounded-xl px-3.5 py-2.5 text-xs flex items-center justify-between gap-2"
                      style={{ backgroundColor: 'var(--md-warning-bg)', color: 'var(--md-warning)' }}
                    >
                      <span>{t('caddy.customDirectivesNotice')}</span>
                      <button
                        type="button"
                        onClick={() => setEditorTab('raw')}
                        className="underline bg-transparent border-0 cursor-pointer text-inherit font-semibold shrink-0"
                      >
                        {t('caddy.tabRaw')}
                      </button>
                    </div>
                  )}

                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.siteName')}</label>
                      <input
                        disabled={!canWrite}
                        value={form.name}
                        onChange={(e) => setForm({ ...form, name: e.target.value })}
                        className="md-input"
                        placeholder="app.example.com"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.siteMode')}</label>
                      <select
                        disabled={!canWrite}
                        value={form.site_type}
                        onChange={(e) => setForm({ ...form, site_type: e.target.value as any })}
                        className="md-select"
                      >
                        <option value="proxy">{t('caddy.modeProxy')}</option>
                        <option value="static">{t('caddy.modeStatic')}</option>
                        <option value="redirect">{t('caddy.modeRedirect')}</option>
                        <option value="raw">{t('caddy.modeRaw')}</option>
                      </select>
                    </div>
                  </div>

                  {form.site_type !== 'raw' && (
                    <>
                      <div>
                        <label className="block text-xs font-medium mb-1">{t('caddy.domainsLabel')}</label>
                        <input
                          required
                          disabled={!canWrite}
                          value={form.domainsText}
                          onChange={(e) => setForm({ ...form, domainsText: e.target.value })}
                          className="md-input font-mono"
                          placeholder="app.example.com, www.example.com"
                        />
                      </div>

                      {form.site_type === 'proxy' && (
                        <div className="space-y-3 p-4 rounded-2xl" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                          <div>
                            <label className="block text-xs font-medium mb-1">{t('caddy.upstreamsLabel')}</label>
                            <textarea
                              rows={2}
                              disabled={!canWrite}
                              value={form.upstreamsText}
                              onChange={(e) => setForm({ ...form, upstreamsText: e.target.value })}
                              className="md-textarea font-mono"
                              placeholder="127.0.0.1:3000"
                            />
                          </div>
                          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                            <div>
                              <label className="block text-xs font-medium mb-1">{t('caddy.lbPolicy')}</label>
                              <select
                                disabled={!canWrite}
                                value={form.lb_policy}
                                onChange={(e) => setForm({ ...form, lb_policy: e.target.value })}
                                className="md-select"
                              >
                                <option value="">{t('caddy.lbDefault')}</option>
                                <option value="round_robin">round_robin</option>
                                <option value="least_conn">least_conn</option>
                                <option value="ip_hash">ip_hash</option>
                                <option value="first">first</option>
                              </select>
                            </div>
                            <div>
                              <label className="block text-xs font-medium mb-1">{t('caddy.healthUri')}</label>
                              <input
                                disabled={!canWrite}
                                value={form.health_uri}
                                onChange={(e) => setForm({ ...form, health_uri: e.target.value })}
                                className="md-input font-mono"
                                placeholder="/healthz"
                              />
                            </div>
                          </div>
                          <label className="flex items-center gap-2 text-xs cursor-pointer">
                            <input
                              type="checkbox"
                              disabled={!canWrite}
                              checked={form.upstream_insecure_tls}
                              onChange={(e) => setForm({ ...form, upstream_insecure_tls: e.target.checked })}
                            />
                            {t('caddy.insecureTls')}
                          </label>
                        </div>
                      )}

                      {form.site_type === 'static' && (
                        <div className="space-y-3 p-4 rounded-2xl" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                          <div>
                            <label className="block text-xs font-medium mb-1">{t('caddy.rootDir')}</label>
                            <input
                              disabled={!canWrite}
                              value={form.root_dir}
                              onChange={(e) => setForm({ ...form, root_dir: e.target.value })}
                              className="md-input font-mono"
                              placeholder="/var/www/my-app/dist"
                            />
                          </div>
                          <div className="flex flex-wrap gap-4">
                            <label className="flex items-center gap-2 text-xs cursor-pointer">
                              <input
                                type="checkbox"
                                disabled={!canWrite}
                                checked={form.spa_fallback}
                                onChange={(e) => setForm({ ...form, spa_fallback: e.target.checked })}
                              />
                              {t('caddy.spaFallback')}
                            </label>
                            <label className="flex items-center gap-2 text-xs cursor-pointer">
                              <input
                                type="checkbox"
                                disabled={!canWrite}
                                checked={form.browse}
                                onChange={(e) => setForm({ ...form, browse: e.target.checked })}
                              />
                              {t('caddy.dirBrowse')}
                            </label>
                          </div>
                        </div>
                      )}

                      {form.site_type === 'redirect' && (
                        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 p-4 rounded-2xl" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                          <div className="sm:col-span-2">
                            <label className="block text-xs font-medium mb-1">{t('caddy.redirectTarget')}</label>
                            <input
                              disabled={!canWrite}
                              value={form.redirect_target}
                              onChange={(e) => setForm({ ...form, redirect_target: e.target.value })}
                              className="md-input font-mono"
                              placeholder="https://new-domain.com"
                            />
                          </div>
                          <div>
                            <label className="block text-xs font-medium mb-1">{t('caddy.httpCode')}</label>
                            <select
                              disabled={!canWrite}
                              value={form.redirect_code}
                              onChange={(e) => setForm({ ...form, redirect_code: Number(e.target.value) })}
                              className="md-select"
                            >
                              <option value={308}>308</option>
                              <option value={301}>301</option>
                              <option value={302}>302</option>
                            </select>
                          </div>
                        </div>
                      )}

                      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                        <div>
                          <label className="block text-xs font-medium mb-1">{t('caddy.tlsMode')}</label>
                          <select
                            disabled={!canWrite}
                            value={form.tls_mode}
                            onChange={(e) => setForm({ ...form, tls_mode: e.target.value })}
                            className="md-select"
                          >
                            <option value="auto">{t('caddy.tlsAutoOpt')}</option>
                            <option value="internal">{t('caddy.tlsInternalOpt')}</option>
                            <option value="custom">{t('caddy.tlsCustomOpt')}</option>
                            <option value="off">{t('caddy.tlsOffOpt')}</option>
                          </select>
                        </div>
                        <div>
                          <label className="block text-xs font-medium mb-1">{t('caddy.maxBody')}</label>
                          <input
                            disabled={!canWrite}
                            value={form.max_body_size}
                            onChange={(e) => setForm({ ...form, max_body_size: e.target.value })}
                            className="md-input font-mono"
                            placeholder="50MB"
                          />
                        </div>
                      </div>

                      {form.tls_mode === 'custom' && (
                        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                          <input
                            disabled={!canWrite}
                            value={form.tls_cert_path}
                            onChange={(e) => setForm({ ...form, tls_cert_path: e.target.value })}
                            className="md-input font-mono"
                            placeholder="/opt/certs/site.cer"
                          />
                          <input
                            disabled={!canWrite}
                            value={form.tls_key_path}
                            onChange={(e) => setForm({ ...form, tls_key_path: e.target.value })}
                            className="md-input font-mono"
                            placeholder="/opt/certs/site.key"
                          />
                        </div>
                      )}

                      <div className="flex flex-wrap gap-4 pt-1">
                        <label className="flex items-center gap-2 text-xs cursor-pointer">
                          <input
                            type="checkbox"
                            disabled={!canWrite}
                            checked={form.compression}
                            onChange={(e) => setForm({ ...form, compression: e.target.checked })}
                          />
                          {t('caddy.compression')}
                        </label>
                        <label className="flex items-center gap-2 text-xs cursor-pointer">
                          <input
                            type="checkbox"
                            disabled={!canWrite}
                            checked={form.security_headers}
                            onChange={(e) => setForm({ ...form, security_headers: e.target.checked })}
                          />
                          {t('caddy.secHeaders')}
                        </label>
                        <label className="flex items-center gap-2 text-xs cursor-pointer">
                          <input
                            type="checkbox"
                            disabled={!canWrite}
                            checked={form.access_log}
                            onChange={(e) => setForm({ ...form, access_log: e.target.checked })}
                          />
                          {t('caddy.accessLog')}
                        </label>
                      </div>

                      <div>
                        <label className="block text-xs font-medium mb-1">{t('caddy.allowIps')}</label>
                        <input
                          disabled={!canWrite}
                          value={form.allow_ips_text}
                          onChange={(e) => setForm({ ...form, allow_ips_text: e.target.value })}
                          className="md-input font-mono"
                          placeholder="10.0.0.0/8 192.168.1.0/24"
                        />
                      </div>

                      <div>
                        <label className="block text-xs font-medium mb-1">{t('caddy.extraDirectives')}</label>
                        <textarea
                          rows={2}
                          disabled={!canWrite}
                          value={form.extra_directives}
                          onChange={(e) => setForm({ ...form, extra_directives: e.target.value })}
                          className="md-textarea font-mono text-xs"
                          placeholder="header X-Custom-Header value"
                        />
                      </div>
                    </>
                  )}

                  {form.site_type === 'raw' && (
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.rawBlock')}</label>
                      <CodeEditor
                        value={form.raw_caddyfile}
                        onChange={(v) => setForm({ ...form, raw_caddyfile: v })}
                        readOnly={!canWrite}
                        minHeight="280px"
                        label="Caddyfile"
                      />
                    </div>
                  )}
                </div>

                <div className="lg:col-span-5 flex flex-col gap-2">
                  <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: 'var(--md-on-surface-variant)' }}>
                    <Code2 className="w-4 h-4" />
                    {t('caddy.previewTitle')}
                  </div>
                  <CodeEditor value={livePreview} readOnly minHeight="420px" label="preview.caddy" />
                </div>
              </div>
            )}
          </form>
        </div>
      </Modal>

      {/* Caddy Global Settings Modal */}
      <Modal
        open={globalOpen}
        onClose={() => setGlobalOpen(false)}
        title={t('caddy.globalTitle')}
        subtitle={`${caddyfilePath} · ${t('caddy.globalSub')}`}
        maxWidth="max-w-5xl"
        footer={
          <div className="w-full flex flex-wrap items-center justify-between gap-3">
            {canWrite ? (
              <label className="flex items-center gap-2 text-xs cursor-pointer">
                <input
                  type="checkbox"
                  checked={autoReloadOnSave}
                  onChange={(e) => setAutoReloadOnSave(e.target.checked)}
                />
                {t('caddy.autoReloadCheck')}
              </label>
            ) : (
              <span className="text-xs flex items-center gap-1.5" style={{ color: 'var(--md-warning)' }}>
                <Lock className="w-3.5 h-3.5" />
                {t('caddy.readOnlyBadge')}
              </span>
            )}
            <div className="flex items-center gap-2">
              <button type="button" onClick={() => setGlobalOpen(false)} className="md-btn md-btn-outlined">
                {t('common.cancel')}
              </button>
              {canWrite ? (
                <button type="submit" form="caddy-global-form" disabled={saving} className="md-btn md-btn-filled">
                  <Save className="w-4 h-4" />
                  {saving ? t('common.saving') : t('caddy.globalSave')}
                </button>
              ) : (
                authStatus?.sudo?.available && (
                  <button type="button" onClick={triggerSudoElevation} className="md-btn md-btn-tonal">
                    <ShieldAlert className="w-4 h-4" />
                    {t('caddy.enableSudoNow')}
                  </button>
                )
              )}
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          <div className="flex p-1 rounded-full w-fit" style={{ backgroundColor: 'var(--md-surface-container)' }}>
            {(
              [
                ['form', t('caddy.globalTabForm'), <Sliders key="gf" className="w-3.5 h-3.5" />],
                ['raw', t('caddy.globalTabRaw'), <Code2 key="gr" className="w-3.5 h-3.5" />],
              ] as const
            ).map(([k, label, icon]) => (
              <button
                key={k}
                type="button"
                onClick={() => {
                  if (k === 'raw' && !globalRawText && globalPreview) {
                    setGlobalRawText(globalPreview)
                  }
                  setGlobalTab(k)
                }}
                className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer"
                style={{
                  backgroundColor: globalTab === k ? 'var(--md-surface)' : 'transparent',
                  color: globalTab === k ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
                  boxShadow: globalTab === k ? 'var(--md-shadow-sm)' : undefined,
                }}
              >
                {icon}
                {label}
              </button>
            ))}
          </div>

          <form id="caddy-global-form" onSubmit={handleSaveGlobal}>
            {globalTab === 'raw' ? (
              <div className="space-y-2">
                <p className="text-xs m-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('caddy.globalEmptyHint')}
                </p>
                <CodeEditor
                  value={globalRawText}
                  onChange={setGlobalRawText}
                  readOnly={!canWrite}
                  minHeight="360px"
                  label="global-options.caddy"
                />
              </div>
            ) : (
              <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
                <div className="lg:col-span-7 space-y-3.5">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalAutoHttps')}</label>
                      <select
                        disabled={!canWrite}
                        value={globalForm.auto_https}
                        onChange={(e) => setGlobalForm({ ...globalForm, auto_https: e.target.value })}
                        className="md-select"
                      >
                        <option value="">{t('caddy.globalAutoHttpsDefault')}</option>
                        <option value="disable_certs">{t('caddy.globalAutoHttpsDisableCerts')}</option>
                        <option value="disable_redirects">{t('caddy.globalAutoHttpsDisableRedirects')}</option>
                        <option value="off">{t('caddy.globalAutoHttpsOff')}</option>
                        <option value="ignore_loaded_certs">{t('caddy.globalAutoHttpsIgnoreLoaded')}</option>
                      </select>
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalEmail')}</label>
                      <input
                        disabled={!canWrite}
                        value={globalForm.email}
                        onChange={(e) => setGlobalForm({ ...globalForm, email: e.target.value })}
                        className="md-input font-mono"
                        placeholder="admin@example.com"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalAdmin')}</label>
                      <input
                        disabled={!canWrite}
                        value={globalForm.admin}
                        onChange={(e) => setGlobalForm({ ...globalForm, admin: e.target.value })}
                        className="md-input font-mono"
                        placeholder="localhost:2019"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalGracePeriod')}</label>
                      <input
                        disabled={!canWrite}
                        value={globalForm.grace_period}
                        onChange={(e) => setGlobalForm({ ...globalForm, grace_period: e.target.value })}
                        className="md-input font-mono"
                        placeholder="10s"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalHttpPort')}</label>
                      <input
                        disabled={!canWrite}
                        value={globalForm.http_port}
                        onChange={(e) => setGlobalForm({ ...globalForm, http_port: e.target.value })}
                        className="md-input font-mono"
                        placeholder="80"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalHttpsPort')}</label>
                      <input
                        disabled={!canWrite}
                        value={globalForm.https_port}
                        onChange={(e) => setGlobalForm({ ...globalForm, https_port: e.target.value })}
                        className="md-input font-mono"
                        placeholder="443"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalDefaultSni')}</label>
                      <input
                        disabled={!canWrite}
                        value={globalForm.default_sni}
                        onChange={(e) => setGlobalForm({ ...globalForm, default_sni: e.target.value })}
                        className="md-input font-mono"
                        placeholder="example.com"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium mb-1">{t('caddy.globalDefaultBind')}</label>
                      <input
                        disabled={!canWrite}
                        value={globalForm.default_bind}
                        onChange={(e) => setGlobalForm({ ...globalForm, default_bind: e.target.value })}
                        className="md-input font-mono"
                        placeholder="0.0.0.0"
                      />
                    </div>
                  </div>

                  <div>
                    <label className="block text-xs font-medium mb-1">{t('caddy.globalAcmeCa')}</label>
                    <input
                      disabled={!canWrite}
                      value={globalForm.acme_ca}
                      onChange={(e) => setGlobalForm({ ...globalForm, acme_ca: e.target.value })}
                      className="md-input font-mono"
                      placeholder="https://acme-v02.api.letsencrypt.org/directory"
                    />
                  </div>

                  <div className="flex flex-wrap gap-5 pt-1">
                    <label className="flex items-center gap-2 text-xs cursor-pointer">
                      <input
                        type="checkbox"
                        disabled={!canWrite}
                        checked={globalForm.local_certs}
                        onChange={(e) => setGlobalForm({ ...globalForm, local_certs: e.target.checked })}
                      />
                      {t('caddy.globalLocalCerts')}
                    </label>
                    <label className="flex items-center gap-2 text-xs cursor-pointer">
                      <input
                        type="checkbox"
                        disabled={!canWrite}
                        checked={globalForm.debug}
                        onChange={(e) => setGlobalForm({ ...globalForm, debug: e.target.checked })}
                      />
                      {t('caddy.globalDebug')}
                    </label>
                  </div>

                  <div>
                    <label className="block text-xs font-medium mb-1">{t('caddy.globalExtra')}</label>
                    <textarea
                      rows={4}
                      disabled={!canWrite}
                      value={globalForm.extra_directives}
                      onChange={(e) => setGlobalForm({ ...globalForm, extra_directives: e.target.value })}
                      className="md-textarea font-mono text-xs"
                      placeholder={'servers {\n\tprotocols h1 h2 h3\n}'}
                    />
                  </div>
                </div>

                <div className="lg:col-span-5 flex flex-col gap-2">
                  <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: 'var(--md-on-surface-variant)' }}>
                    <Code2 className="w-4 h-4" />
                    {t('caddy.globalPreview')}
                  </div>
                  <CodeEditor
                    value={globalPreview || '# (无全局配置块)'}
                    readOnly
                    minHeight="380px"
                    label="global-options"
                  />
                  <p className="text-[11px] m-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                    {t('caddy.globalEmptyHint')}
                  </p>
                </div>
              </div>
            )}
          </form>
        </div>
      </Modal>

      {/* Full /etc/caddy/Caddyfile Direct Editor Drawer */}
      <SideDrawer
        open={rawOpen}
        onClose={() => setRawOpen(false)}
        title={t('caddy.bundleTitle')}
        subtitle={caddyfilePath}
      >
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              {canWrite && (
                <button
                  onClick={() => handleFormatText(rawDraft, setRawDraft)}
                  className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
                >
                  <Wand2 className="w-3.5 h-3.5" />
                  {t('caddy.formatBtn')}
                </button>
              )}
              <button
                onClick={() => handleValidate(rawDraft)}
                disabled={validating}
                className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
              >
                <CheckCircle2 className="w-3.5 h-3.5" />
                {t('caddy.validate')}
              </button>
              <button
                onClick={() => {
                  navigator.clipboard.writeText(rawDraft)
                  toast.success(t('common.copied'))
                }}
                className="md-btn md-btn-outlined md-btn-sm py-1 text-xs"
              >
                <Copy className="w-3.5 h-3.5" />
                {t('common.copy')}
              </button>
            </div>

            {canWrite ? (
              <div className="flex items-center gap-2">
                <button
                  onClick={() => handleSaveFullRaw(false)}
                  disabled={saving}
                  className="md-btn md-btn-tonal md-btn-sm py-1 text-xs"
                >
                  <Save className="w-3.5 h-3.5" />
                  {t('caddy.saveFile')}
                </button>
                <button
                  onClick={() => handleSaveFullRaw(true)}
                  disabled={saving}
                  className="md-btn md-btn-filled md-btn-sm py-1 text-xs"
                >
                  <Play className="w-3.5 h-3.5" />
                  {t('caddy.saveAndReload')}
                </button>
              </div>
            ) : (
              <span className="text-xs flex items-center gap-1.5" style={{ color: 'var(--md-warning)' }}>
                <Lock className="w-3.5 h-3.5" />
                {t('caddy.readOnlyBadge')}
              </span>
            )}
          </div>

          <CodeEditor
            value={rawDraft}
            onChange={setRawDraft}
            readOnly={!canWrite}
            minHeight="72vh"
            label={caddyfilePath}
          />
        </div>
      </SideDrawer>

      {/* Snapshots Drawer */}
      <SideDrawer
        open={snapshotsOpen}
        onClose={() => setSnapshotsOpen(false)}
        title={t('caddy.snapshotsTitle')}
        subtitle={t('caddy.snapshotsSub')}
      >
        <div className="space-y-3">
          {snapshots.length === 0 ? (
            <p className="text-sm" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('caddy.noSnapshots')}
            </p>
          ) : (
            snapshots.map((snap) => (
              <div key={snap.id} className="md-card p-4 space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <div className="text-sm font-semibold">{t('caddy.snapshotItem', { id: snap.id })}</div>
                    <div className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>
                      {formatTimestamp(snap.created_at)} · {snap.actor} · {snap.comment}
                    </div>
                  </div>
                  <button
                    onClick={() => handleRollback(snap.id)}
                    disabled={!canWrite}
                    className="md-btn md-btn-tonal md-btn-sm"
                  >
                    <RotateCcw className="w-3.5 h-3.5" />
                    {t('caddy.rollback')}
                  </button>
                </div>
                <pre className="text-[11px] font-mono p-3 rounded-xl overflow-x-auto max-h-36 m-0" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                  {snap.caddyfile_bundle}
                </pre>
              </div>
            ))
          )}
        </div>
      </SideDrawer>
    </div>
  )
}

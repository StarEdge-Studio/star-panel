import React, { useCallback, useEffect, useState } from 'react'
import {
  Wrench,
  RefreshCw,
  Shield,
  Package,
  Container,
  Globe,
  Activity,
  Sliders,
  Gauge,
  RotateCcw,
  Save,
  Trash2,
  Plus,
  CheckCircle2,
  XCircle,
  FlaskConical,
  ArrowRightLeft,
  HardDrive,
  FileText,
  Clock,
  Server,
  ChevronDown,
  ChevronUp,
  Copy,
} from 'lucide-react'
import { api } from '../lib/api'
import { formatBytes } from '../lib/format'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'
import { CodeEditor } from '../components/CodeEditor'
import { Modal } from '../components/Modal'

type ToolsTab = 'mirrors' | 'docker' | 'proxy' | 'network' | 'system'

export function ToolsPage() {
  const { status } = useAuth()
  const toast = useToast()
  const { t, locale } = useI18n()
  const isZh = locale === 'zh-CN'

  const [tab, setTab] = useState<ToolsTab>('mirrors')
  const [loading, setLoading] = useState(true)
  const [busyKey, setBusyKey] = useState<string>('')

  // 1. Mirrors state
  const [mirrorsData, setMirrorsData] = useState<any>(null)
  const [sysPreset, setSysPreset] = useState('')
  const [sysCustomUrl, setSysCustomUrl] = useState('')
  const [sysSyncAfter, setSysSyncAfter] = useState(true)
  const [showSysConfig, setShowSysConfig] = useState(false)
  const [langSelections, setLangSelections] = useState<Record<string, { preset: string; custom: string }>>({})
  const [benchResults, setBenchResults] = useState<any[] | null>(null)
  const [cmdOutputModal, setCmdOutputModal] = useState<{ title: string; output: string } | null>(null)

  // 2. Docker state
  const [dockerData, setDockerData] = useState<any>(null)
  const [dProxyForm, setDProxyForm] = useState({ http_proxy: '', https_proxy: '', no_proxy: '', restart_docker: true })
  const [dMirrorsList, setDMirrorsList] = useState<string[]>([])
  const [dNewMirror, setDNewMirror] = useState('')
  const [dInsecureText, setDInsecureText] = useState('')
  const [dRestartMirrors, setDRestartMirrors] = useState(true)
  const [showDaemonJson, setShowDaemonJson] = useState(false)
  const [dClientProxy, setDClientProxy] = useState({ http_proxy: '', https_proxy: '', no_proxy: '' })

  // 3. System & Shell Proxy state
  const [proxyData, setProxyData] = useState<any>(null)
  const [userProxyForm, setUserProxyForm] = useState({
    http_proxy: '',
    https_proxy: '',
    all_proxy: '',
    no_proxy: 'localhost,127.0.0.1,.local',
    link_shell_rc: true,
  })
  const [sysProxyForm, setSysProxyForm] = useState({
    http_proxy: '',
    https_proxy: '',
    all_proxy: '',
    no_proxy: 'localhost,127.0.0.1,.local,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16',
  })
  const [proxyTestUrl, setProxyTestUrl] = useState('')
  const [proxyTestTarget, setProxyTestTarget] = useState('https://www.google.com/generate_204')
  const [proxyTestResult, setProxyTestResult] = useState<any>(null)

  // 4. Network Diagnostics state
  const [diagMode, setDiagMode] = useState<'tcp' | 'dns' | 'http' | 'ping' | 'ip'>('tcp')
  const [diagTarget, setDiagTarget] = useState('github.com')
  const [diagPort, setDiagPort] = useState(443)
  const [diagProxy, setDiagProxy] = useState('')
  const [diagResult, setDiagResult] = useState<any>(null)

  // 5. System Utilities state
  const [sysUtilData, setSysUtilData] = useState<any>(null)
  const [identityForm, setIdentityForm] = useState({ hostname: '', timezone: '', ntp_enabled: true })
  const [swappinessVal, setSwappinessVal] = useState(60)
  const [swapSizeMB, setSwapSizeMB] = useState(2048)
  const [swapFstab, setSwapFstab] = useState(true)
  const [hostsText, setHostsText] = useState('')

  const canWriteSystem = Boolean(
    mirrorsData?.can_write_system ?? dockerData?.can_write_system ?? proxyData?.can_write_system ?? sysUtilData?.can_write_system ?? status?.sudo?.active
  )

  const requestSudo = () => {
    window.dispatchEvent(new CustomEvent('star-panel:request-sudo'))
  }

  const loadMirrors = useCallback(async () => {
    const res = await api('/api/tools/mirrors')
    setMirrorsData(res)
    const nextLang: Record<string, { preset: string; custom: string }> = {}
    for (const item of res.languages || []) {
      nextLang[item.id] = {
        preset: item.current_preset || 'official',
        custom: item.current_preset === 'custom' ? item.current_url || '' : '',
      }
    }
    setLangSelections(nextLang)
    if (!sysPreset && res.system?.presets?.length) {
      setSysPreset(res.system.presets[0].id)
    }
  }, [sysPreset])

  const loadDocker = useCallback(async () => {
    const res = await api('/api/tools/docker')
    setDockerData(res)
    setDProxyForm((prev) => ({
      ...prev,
      http_proxy: res.daemon_proxy?.http_proxy || '',
      https_proxy: res.daemon_proxy?.https_proxy || '',
      no_proxy: res.daemon_proxy?.no_proxy || 'localhost,127.0.0.1,.local,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16',
    }))
    setDMirrorsList(res.daemon_json?.registry_mirrors || [])
    setDInsecureText((res.daemon_json?.insecure_registries || []).join('\n'))
    setDClientProxy({
      http_proxy: res.client_proxy?.http_proxy || '',
      https_proxy: res.client_proxy?.https_proxy || '',
      no_proxy: res.client_proxy?.no_proxy || 'localhost,127.0.0.1,.local',
    })
  }, [])

  const loadProxy = useCallback(async () => {
    const res = await api('/api/tools/proxy')
    setProxyData(res)
    setUserProxyForm({
      http_proxy: res.user_profile?.http_proxy || '',
      https_proxy: res.user_profile?.https_proxy || '',
      all_proxy: res.user_profile?.all_proxy || '',
      no_proxy: res.user_profile?.no_proxy || 'localhost,127.0.0.1,.local',
      link_shell_rc: (res.user_profile?.shell_rc_linked || []).length > 0 || !res.user_profile?.exists,
    })
    setSysProxyForm({
      http_proxy: res.system_profile?.http_proxy || '',
      https_proxy: res.system_profile?.https_proxy || '',
      all_proxy: res.system_profile?.all_proxy || '',
      no_proxy: res.system_profile?.no_proxy || 'localhost,127.0.0.1,.local,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16',
    })
    const autoProxy =
      res.user_profile?.https_proxy ||
      res.system_profile?.https_proxy ||
      res.env_current?.https_proxy ||
      res.user_profile?.http_proxy ||
      ''
    setProxyTestUrl((prev) => prev || autoProxy)
  }, [])

  const loadSystemUtil = useCallback(async () => {
    const res = await api('/api/tools/system')
    setSysUtilData(res)
    setIdentityForm({
      hostname: res.hostname || '',
      timezone: res.timezone || 'Asia/Shanghai',
      ntp_enabled: Boolean(res.ntp_enabled),
    })
    if (typeof res.swap?.swappiness === 'number' && res.swap.swappiness >= 0) {
      setSwappinessVal(res.swap.swappiness)
    }
    setHostsText(res.hosts?.content || '')
  }, [])

  const refreshCurrent = useCallback(
    async (targetTab: ToolsTab = tab) => {
      setLoading(true)
      try {
        if (targetTab === 'mirrors') await loadMirrors()
        else if (targetTab === 'docker') await loadDocker()
        else if (targetTab === 'proxy') await loadProxy()
        else if (targetTab === 'system') await loadSystemUtil()
      } catch (err: any) {
        toast.error(err.message)
      } finally {
        setLoading(false)
      }
    },
    [tab, loadMirrors, loadDocker, loadProxy, loadSystemUtil, toast]
  )

  useEffect(() => {
    refreshCurrent(tab)
  }, [tab, status?.sudo?.active])

  // ---- Mirror Handlers ----
  const handleApplySystemMirror = async () => {
    setBusyKey('sys-mirror')
    try {
      const res = await api('/api/tools/mirrors/system', {
        method: 'POST',
        json: {
          preset_id: sysCustomUrl.trim() ? '' : sysPreset,
          custom_url: sysCustomUrl.trim(),
          sync_after: sysSyncAfter,
        },
      })
      toast.success(isZh ? '系统镜像源已更新' : 'System mirror updated')
      if (res.sync_output) {
        setCmdOutputModal({ title: isZh ? '软件索引同步输出' : 'Package Index Sync Output', output: res.sync_output })
      }
      await loadMirrors()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleRestoreSystemMirror = async () => {
    if (!window.confirm(isZh ? '确认恢复首次换源前备份的原始系统镜像配置？' : 'Restore original backed-up system mirror configuration?')) return
    setBusyKey('sys-restore')
    try {
      await api('/api/tools/mirrors/system/restore', { method: 'POST' })
      toast.success(isZh ? '已恢复原始系统镜像源' : 'Restored original system mirrors')
      await loadMirrors()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleApplyLangMirror = async (toolId: string, overridePreset?: string) => {
    const sel = langSelections[toolId] || { preset: 'official', custom: '' }
    const preset_id = overridePreset ?? sel.preset
    setBusyKey(`lang-${toolId}`)
    try {
      await api('/api/tools/mirrors/language', {
        method: 'POST',
        json: {
          tool: toolId,
          preset_id,
          custom_url: preset_id === 'custom' ? sel.custom.trim() : '',
        },
      })
      toast.success(isZh ? `${toolId} 镜像源已保存` : `${toolId} mirror saved`)
      await loadMirrors()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleBenchmarkMirrors = async () => {
    setBusyKey('benchmark')
    try {
      const res = await api('/api/tools/mirrors/benchmark', { method: 'POST' })
      setBenchResults(res.results || [])
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  // ---- Docker Handlers ----
  const handleSaveDockerProxy = async (clear = false) => {
    setBusyKey('docker-proxy')
    try {
      const payload = clear
        ? { http_proxy: '', https_proxy: '', no_proxy: '', restart_docker: dProxyForm.restart_docker }
        : dProxyForm
      const res = await api('/api/tools/docker/proxy', { method: 'PUT', json: payload })
      toast.success(
        clear
          ? isZh ? '已清除 Docker Daemon 代理' : 'Docker daemon proxy cleared'
          : res.restarted
            ? isZh ? 'Docker 代理已保存并重启服务' : 'Docker proxy saved and service restarted'
            : isZh ? 'Docker 代理已保存' : 'Docker proxy saved'
      )
      await loadDocker()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleSaveDockerMirrors = async () => {
    setBusyKey('docker-mirrors')
    try {
      const insecure = dInsecureText
        .split(/[\n,]+/)
        .map((s) => s.trim())
        .filter(Boolean)
      const res = await api('/api/tools/docker/mirrors', {
        method: 'PUT',
        json: {
          registry_mirrors: dMirrorsList,
          insecure_registries: insecure,
          restart_docker: dRestartMirrors,
        },
      })
      toast.success(
        res.restarted
          ? isZh ? 'daemon.json 已保存并重启 Docker' : 'daemon.json saved & Docker restarted'
          : isZh ? 'daemon.json 已保存' : 'daemon.json saved'
      )
      await loadDocker()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleSaveDockerClientProxy = async (clear = false) => {
    setBusyKey('docker-client')
    try {
      await api('/api/tools/docker/client-proxy', {
        method: 'PUT',
        json: clear ? { http_proxy: '', https_proxy: '', no_proxy: '' } : dClientProxy,
      })
      toast.success(clear ? (isZh ? '已清除容器客户端代理' : 'Client proxy cleared') : isZh ? '容器客户端代理已保存' : 'Client proxy saved')
      await loadDocker()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const addDockerMirrorUrl = (u: string) => {
    const clean = u.trim().replace(/\/+$/, '')
    if (!clean) return
    if (!dMirrorsList.includes(clean)) {
      setDMirrorsList((prev) => [...prev, clean])
    }
    setDNewMirror('')
  }

  // ---- Proxy Handlers ----
  const handleSaveProxy = async (scope: 'user' | 'system', clear = false) => {
    setBusyKey(`proxy-${scope}`)
    try {
      const form = scope === 'user' ? userProxyForm : sysProxyForm
      await api('/api/tools/proxy', {
        method: 'PUT',
        json: {
          scope,
          enabled: !clear,
          http_proxy: clear ? '' : form.http_proxy,
          https_proxy: clear ? '' : form.https_proxy,
          all_proxy: clear ? '' : form.all_proxy,
          no_proxy: clear ? '' : form.no_proxy,
          link_shell_rc: scope === 'user' ? userProxyForm.link_shell_rc : false,
        },
      })
      toast.success(
        clear
          ? isZh ? `已清除${scope === 'user' ? '用户' : '系统'}代理配置` : `${scope} proxy cleared`
          : isZh ? `已保存${scope === 'user' ? '用户' : '系统'}代理配置（新终端生效）` : `${scope} proxy saved`
      )
      await loadProxy()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleTestProxy = async (overrideProxy?: string) => {
    setBusyKey('proxy-test')
    setProxyTestResult(null)
    try {
      const res = await api('/api/tools/proxy/test', {
        method: 'POST',
        json: {
          proxy_url: (overrideProxy ?? proxyTestUrl).trim(),
          target_url: proxyTestTarget.trim() || 'https://www.google.com/generate_204',
        },
      })
      setProxyTestResult(res)
      if (res.ok) toast.success(`HTTP ${res.status_code} · ${res.latency_ms} ms`)
      else toast.error(res.error || 'Connection failed')
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const syncUserProxyToDocker = () => {
    const hp = userProxyForm.http_proxy || sysProxyForm.http_proxy || userProxyForm.all_proxy
    const hsp = userProxyForm.https_proxy || sysProxyForm.https_proxy || hp
    const np = userProxyForm.no_proxy || sysProxyForm.no_proxy || 'localhost,127.0.0.1,.local,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16'
    setDProxyForm((prev) => ({ ...prev, http_proxy: hp, https_proxy: hsp, no_proxy: np }))
    setTab('docker')
    toast.info(isZh ? '已填入 Docker 代理表单，点击保存即可生效' : 'Filled into Docker proxy form — click Save to apply')
  }

  // ---- Network Diagnostics Handler ----
  const handleRunDiagnose = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusyKey('diag')
    setDiagResult(null)
    try {
      const res = await api('/api/tools/network/diagnose', {
        method: 'POST',
        json: {
          mode: diagMode,
          target: diagTarget.trim(),
          port: Number(diagPort) || 443,
          proxy_url: diagProxy.trim(),
        },
      })
      setDiagResult(res)
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  // ---- System Utilities Handlers ----
  const handleSaveIdentity = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusyKey('sys-id')
    try {
      await api('/api/tools/system/identity', { method: 'PUT', json: identityForm })
      toast.success(isZh ? '主机名与时区设置已生效' : 'Hostname & timezone updated')
      await loadSystemUtil()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleSwapAction = async (action: 'swappiness' | 'create' | 'remove') => {
    if (action === 'remove' && !window.confirm(isZh ? '确认停用并删除 /swapfile？' : 'Disable and remove /swapfile?')) return
    setBusyKey(`swap-${action}`)
    try {
      await api('/api/tools/system/swap', {
        method: 'POST',
        json: {
          action,
          size_mb: swapSizeMB,
          swappiness: swappinessVal,
          persist_fstab: swapFstab,
        },
      })
      toast.success(isZh ? 'Swap 配置已更新' : 'Swap updated')
      await loadSystemUtil()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const handleSaveHosts = async () => {
    setBusyKey('hosts')
    try {
      await api('/api/tools/system/hosts', { method: 'PUT', json: { content: hostsText } })
      toast.success(isZh ? '/etc/hosts 已备份并保存' : '/etc/hosts backed up and saved')
      await loadSystemUtil()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusyKey('')
    }
  }

  const tabs: { id: ToolsTab; label: string; icon: React.ReactNode }[] = [
    { id: 'mirrors', label: t('tools.tabMirrors'), icon: <Package className="w-3.5 h-3.5" /> },
    { id: 'docker', label: t('tools.tabDocker'), icon: <Container className="w-3.5 h-3.5" /> },
    { id: 'proxy', label: t('tools.tabProxy'), icon: <Globe className="w-3.5 h-3.5" /> },
    { id: 'network', label: t('tools.tabNetwork'), icon: <Activity className="w-3.5 h-3.5" /> },
    { id: 'system', label: t('tools.tabSystem'), icon: <Sliders className="w-3.5 h-3.5" /> },
  ]

  return (
    <div className="space-y-5 animate-fade-in">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-2xl font-semibold m-0 flex items-center gap-2">
              <Wrench className="w-6 h-6" style={{ color: 'var(--md-primary)' }} />
              {t('tools.title')}
            </h1>
            {mirrorsData?.distro?.manager && mirrorsData.distro.manager !== 'none' && (
              <StatusBadge tone="primary">
                {String(mirrorsData.distro.family).toUpperCase()} · {mirrorsData.distro.manager}
              </StatusBadge>
            )}
          </div>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('tools.subtitle')}
          </p>
        </div>

        <button onClick={() => refreshCurrent(tab)} disabled={loading} className="md-btn md-btn-outlined md-btn-sm">
          <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
          {t('common.refresh')}
        </button>
      </div>

      {/* Tab Pill Switcher */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="inline-flex flex-wrap p-1 rounded-2xl gap-0.5" style={{ backgroundColor: 'var(--md-surface-container)' }}>
          {tabs.map((item) => (
            <button
              key={item.id}
              onClick={() => setTab(item.id)}
              className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-xl text-xs font-medium border-0 cursor-pointer transition-colors"
              style={{
                backgroundColor: tab === item.id ? 'var(--md-surface)' : 'transparent',
                color: tab === item.id ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
                boxShadow: tab === item.id ? 'var(--md-shadow-sm)' : 'none',
              }}
            >
              {item.icon}
              <span>{item.label}</span>
            </button>
          ))}
        </div>
      </div>

      {/* Sudo Notice Banner for system-mutating tabs */}
      {!canWriteSystem && (tab === 'mirrors' || tab === 'docker' || tab === 'proxy' || tab === 'system') && status?.sudo?.available && (
        <div
          className="rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs"
          style={{
            backgroundColor: 'var(--md-warning-bg)',
            color: 'var(--md-warning)',
            border: '1px solid color-mix(in srgb, var(--md-warning) 28%, transparent)',
          }}
        >
          <div className="flex items-center gap-2">
            <Shield className="w-4 h-4 shrink-0" />
            <span>{t('tools.sudoBanner')}</span>
          </div>
          <button onClick={requestSudo} className="md-btn md-btn-sm md-btn-tonal">
            <Shield className="w-3.5 h-3.5" />
            {t('tools.enableSudo')}
          </button>
        </div>
      )}

      {/* ==================== TAB 1: MIRRORS ==================== */}
      {tab === 'mirrors' && (
        <div className="space-y-5">
          {/* System Package Manager Mirror */}
          <div className="md-card p-5 space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div>
                <div className="flex items-center gap-2 flex-wrap">
                  <h2 className="text-base font-semibold m-0">{t('tools.sysMirrorTitle')}</h2>
                  {mirrorsData?.system?.supported ? (
                    <StatusBadge tone="primary">
                      {mirrorsData.distro?.distro_name} ({mirrorsData.system.manager})
                    </StatusBadge>
                  ) : (
                    <StatusBadge tone="neutral">{mirrorsData?.distro?.distro_name || '...'}</StatusBadge>
                  )}
                  {mirrorsData?.system?.has_backup && (
                    <StatusBadge tone="success">{isZh ? '已有原始备份' : 'Backup Ready'}</StatusBadge>
                  )}
                </div>
                <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('tools.sysMirrorDesc')}
                </p>
              </div>

              <div className="flex items-center gap-2 flex-wrap">
                <button
                  onClick={handleBenchmarkMirrors}
                  disabled={busyKey === 'benchmark'}
                  className="md-btn md-btn-outlined md-btn-sm"
                >
                  <Gauge className={`w-4 h-4 ${busyKey === 'benchmark' ? 'animate-spin' : ''}`} />
                  {busyKey === 'benchmark' ? t('tools.benchmarking') : t('tools.benchmarkBtn')}
                </button>
                {mirrorsData?.system?.has_backup && (
                  <button
                    onClick={handleRestoreSystemMirror}
                    disabled={!canWriteSystem || busyKey === 'sys-restore'}
                    className="md-btn md-btn-outlined md-btn-sm"
                  >
                    <RotateCcw className="w-4 h-4" />
                    {t('tools.restoreBackup')}
                  </button>
                )}
              </div>
            </div>

            {/* Mirror Benchmark Results */}
            {benchResults && (
              <div className="rounded-2xl p-3.5 space-y-2" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold">{t('tools.benchmarkTitle')}</span>
                  <button onClick={() => setBenchResults(null)} className="text-xs bg-transparent border-0 cursor-pointer" style={{ color: 'var(--md-on-surface-muted)' }}>
                    {t('common.close')}
                  </button>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2">
                  {benchResults.map((r) => (
                    <div
                      key={r.id}
                      onClick={() => {
                        if (mirrorsData?.system?.presets?.some((p: any) => p.id === r.id)) {
                          setSysPreset(r.id)
                          setSysCustomUrl('')
                          toast.info(isZh ? `已选中 ${r.name}` : `Selected ${r.name}`)
                        }
                      }}
                      className="rounded-xl px-3 py-2 flex items-center justify-between gap-2 cursor-pointer transition-colors"
                      style={{ backgroundColor: 'var(--md-surface)', border: '1px solid var(--md-outline-variant)' }}
                    >
                      <span className="text-xs font-medium truncate">{r.name}</span>
                      {r.ok ? (
                        <StatusBadge tone={r.latency_ms < 150 ? 'success' : r.latency_ms < 400 ? 'primary' : 'warning'}>
                          {r.latency_ms} ms
                        </StatusBadge>
                      ) : (
                        <StatusBadge tone="error">Fail</StatusBadge>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}

            {mirrorsData?.system?.supported ? (
              <>
                {/* Active Mirrors */}
                <div className="space-y-1.5">
                  <div className="text-xs font-medium" style={{ color: 'var(--md-on-surface-variant)' }}>
                    {t('tools.activeMirrors')} ({(mirrorsData.system.config_files || []).join(', ')})
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {(mirrorsData.system.active_mirrors || []).length > 0 ? (
                      mirrorsData.system.active_mirrors.map((u: string, i: number) => (
                        <code
                          key={i}
                          className="text-[11px] font-mono px-2.5 py-1 rounded-lg max-w-full truncate"
                          style={{ backgroundColor: 'var(--md-surface-container-low)', color: 'var(--md-on-surface)' }}
                        >
                          {u}
                        </code>
                      ))
                    ) : (
                      <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>
                        {isZh ? '未检测到生效的镜像地址' : 'No active mirror URLs detected'}
                      </span>
                    )}
                  </div>
                </div>

                {/* Preset Grid */}
                <div className="space-y-2">
                  <div className="text-xs font-medium">{t('tools.selectPreset')}</div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2.5">
                    {(mirrorsData.system.presets || []).map((p: any) => {
                      const selected = !sysCustomUrl.trim() && sysPreset === p.id
                      return (
                        <button
                          key={p.id}
                          type="button"
                          onClick={() => {
                            setSysPreset(p.id)
                            setSysCustomUrl('')
                          }}
                          className="text-left p-3 rounded-2xl border cursor-pointer transition-all"
                          style={{
                            backgroundColor: selected ? 'var(--md-primary-container)' : 'var(--md-surface)',
                            borderColor: selected ? 'var(--md-primary)' : 'var(--md-outline-variant)',
                            color: selected ? 'var(--md-on-primary-container)' : 'var(--md-on-surface)',
                          }}
                        >
                          <div className="text-xs font-semibold truncate">{p.name}</div>
                          <div className="text-[11px] mt-0.5 truncate opacity-75 font-mono">
                            {p.base_url === 'OFFICIAL' ? 'deb.debian.org / archive.ubuntu.com' : p.base_url}
                          </div>
                        </button>
                      )
                    })}
                  </div>
                </div>

                {/* Custom URL & Apply Row */}
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3 items-end">
                  <div>
                    <label className="block text-xs font-medium mb-1">{t('tools.customMirrorUrl')}</label>
                    <input
                      value={sysCustomUrl}
                      onChange={(e) => setSysCustomUrl(e.target.value)}
                      placeholder="https://mirrors.tuna.tsinghua.edu.cn/archlinux"
                      className="md-input font-mono text-xs"
                    />
                  </div>
                  <div className="flex flex-wrap items-center justify-between md:justify-end gap-3">
                    <label className="flex items-center gap-2 text-xs cursor-pointer select-none">
                      <input
                        type="checkbox"
                        checked={sysSyncAfter}
                        onChange={(e) => setSysSyncAfter(e.target.checked)}
                      />
                      <span>{t('tools.syncAfterSwitch')}</span>
                    </label>
                    <button
                      onClick={handleApplySystemMirror}
                      disabled={!canWriteSystem || busyKey === 'sys-mirror'}
                      className="md-btn md-btn-filled md-btn-sm"
                    >
                      <Save className="w-4 h-4" />
                      {busyKey === 'sys-mirror' ? t('common.saving') : t('tools.applyMirror')}
                    </button>
                  </div>
                </div>

                {/* Collapsible Config Preview */}
                <div>
                  <button
                    type="button"
                    onClick={() => setShowSysConfig((v) => !v)}
                    className="text-xs font-medium inline-flex items-center gap-1 bg-transparent border-0 cursor-pointer p-0"
                    style={{ color: 'var(--md-primary)' }}
                  >
                    {showSysConfig ? <ChevronUp className="w-3.5 h-3.5" /> : <ChevronDown className="w-3.5 h-3.5" />}
                    {showSysConfig ? t('tools.hideConfig') : t('tools.viewConfig')}
                  </button>
                  {showSysConfig && (
                    <pre
                      className="mt-2 p-3 rounded-xl text-[11px] font-mono overflow-x-auto max-h-60 m-0"
                      style={{ backgroundColor: 'var(--md-surface-container-low)', color: 'var(--md-on-surface-variant)' }}
                    >
                      {mirrorsData.system.current_content || '(empty)'}
                    </pre>
                  )}
                </div>
              </>
            ) : (
              <div className="text-xs py-4" style={{ color: 'var(--md-on-surface-muted)' }}>
                {isZh ? '当前操作系统不是 Linux (Arch/APT/RPM)，仅支持下方语言包管理器换源。' : 'System package mirror switching supports Linux (Arch/APT/RPM); developer mirrors below are available on all platforms.'}
              </div>
            )}
          </div>

          {/* Language / Developer Package Manager Mirrors */}
          <div className="space-y-3">
            <h2 className="text-base font-semibold m-0">{t('tools.langMirrorsTitle')}</h2>
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-3.5">
              {(mirrorsData?.languages || []).map((lang: any) => {
                const sel = langSelections[lang.id] || { preset: lang.current_preset || 'official', custom: '' }
                return (
                  <div key={lang.id} className="md-card p-4 space-y-3">
                    <div className="flex items-center justify-between gap-2">
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className="text-sm font-semibold">{lang.name}</span>
                          <StatusBadge tone={lang.installed ? 'success' : 'neutral'}>
                            {lang.installed ? (isZh ? '已安装' : 'Installed') : isZh ? '未检测到' : 'Not Found'}
                          </StatusBadge>
                        </div>
                        <div className="text-[11px] font-mono truncate mt-0.5" style={{ color: 'var(--md-on-surface-muted)' }}>
                          {lang.config_path}
                        </div>
                      </div>
                      <button
                        type="button"
                        onClick={() => handleApplyLangMirror(lang.id, 'official')}
                        disabled={busyKey === `lang-${lang.id}`}
                        className="md-btn md-btn-outlined md-btn-sm shrink-0"
                      >
                        {t('tools.resetOfficial')}
                      </button>
                    </div>

                    <div className="text-[11px] font-mono px-2.5 py-1.5 rounded-xl truncate" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                      {lang.current_url || (isZh ? '默认（官方源）' : 'Default (Official)')}
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                      <select
                        value={sel.preset}
                        onChange={(e) =>
                          setLangSelections((prev) => ({
                            ...prev,
                            [lang.id]: { ...sel, preset: e.target.value },
                          }))
                        }
                        className="md-input flex-1 min-w-[160px] text-xs py-1.5"
                      >
                        {(lang.presets || []).map((p: any) => (
                          <option key={p.id} value={p.id}>
                            {p.name}
                          </option>
                        ))}
                        <option value="custom">{isZh ? '自定义地址...' : 'Custom URL...'}</option>
                      </select>

                      <button
                        type="button"
                        onClick={() => handleApplyLangMirror(lang.id)}
                        disabled={busyKey === `lang-${lang.id}`}
                        className="md-btn md-btn-filled md-btn-sm"
                      >
                        {busyKey === `lang-${lang.id}` ? t('common.saving') : t('tools.apply')}
                      </button>
                    </div>

                    {sel.preset === 'custom' && (
                      <input
                        value={sel.custom}
                        onChange={(e) =>
                          setLangSelections((prev) => ({
                            ...prev,
                            [lang.id]: { ...sel, custom: e.target.value },
                          }))
                        }
                        placeholder="https://..."
                        className="md-input font-mono text-xs"
                      />
                    )}
                  </div>
                )
              })}
            </div>
          </div>
        </div>
      )}

      {/* ==================== TAB 2: DOCKER PROXY & MIRRORS ==================== */}
      {tab === 'docker' && (
        <div className="space-y-5">
          {/* Status Summary Strip */}
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge tone={dockerData?.installed ? 'success' : 'neutral'}>
              Docker CLI: {dockerData?.installed ? (isZh ? '已安装' : 'Installed') : isZh ? '未安装' : 'Not Installed'}
            </StatusBadge>
            <StatusBadge tone={dockerData?.service_active ? 'success' : 'warning'}>
              docker.service: {dockerData?.service_active ? t('common.active') : t('common.inactive')}
            </StatusBadge>
            {dockerData?.daemon_proxy?.exists && (
              <StatusBadge tone="primary">{isZh ? 'Daemon 代理已配置' : 'Daemon Proxy Configured'}</StatusBadge>
            )}
          </div>

          {/* 2A. Docker Daemon systemd Proxy */}
          <div className="md-card p-5 space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 className="text-base font-semibold m-0">{t('tools.dockerDaemonProxy')}</h2>
                <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('tools.dockerDaemonProxyDesc')}
                </p>
                <code className="text-[11px] font-mono inline-block mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {dockerData?.daemon_proxy?.file_path || '/etc/systemd/system/docker.service.d/http-proxy.conf'}
                </code>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => handleTestProxy(dProxyForm.https_proxy || dProxyForm.http_proxy)}
                  disabled={busyKey === 'proxy-test' || (!dProxyForm.http_proxy && !dProxyForm.https_proxy)}
                  className="md-btn md-btn-outlined md-btn-sm"
                >
                  <FlaskConical className="w-4 h-4" />
                  {busyKey === 'proxy-test' ? t('tools.testing') : t('tools.testProxy')}
                </button>
                <button
                  type="button"
                  onClick={() => handleSaveDockerProxy(true)}
                  disabled={!canWriteSystem || busyKey === 'docker-proxy'}
                  className="md-btn md-btn-outlined md-btn-sm"
                  style={{ color: 'var(--md-error)' }}
                >
                  <Trash2 className="w-4 h-4" />
                  {t('tools.clearProxy')}
                </button>
              </div>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium mb-1">HTTP_PROXY</label>
                <input
                  value={dProxyForm.http_proxy}
                  onChange={(e) => setDProxyForm((prev) => ({ ...prev, http_proxy: e.target.value }))}
                  placeholder="http://127.0.0.1:7890"
                  className="md-input font-mono text-xs"
                />
              </div>
              <div>
                <div className="flex items-center justify-between mb-1">
                  <label className="text-xs font-medium">HTTPS_PROXY</label>
                  {dProxyForm.http_proxy && dProxyForm.https_proxy !== dProxyForm.http_proxy && (
                    <button
                      type="button"
                      onClick={() => setDProxyForm((prev) => ({ ...prev, https_proxy: prev.http_proxy }))}
                      className="text-[11px] bg-transparent border-0 cursor-pointer p-0"
                      style={{ color: 'var(--md-primary)' }}
                    >
                      {isZh ? '同 HTTP_PROXY' : 'Same as HTTP'}
                    </button>
                  )}
                </div>
                <input
                  value={dProxyForm.https_proxy}
                  onChange={(e) => setDProxyForm((prev) => ({ ...prev, https_proxy: e.target.value }))}
                  placeholder="http://127.0.0.1:7890"
                  className="md-input font-mono text-xs"
                />
              </div>
              <div className="md:col-span-2">
                <label className="block text-xs font-medium mb-1">NO_PROXY</label>
                <input
                  value={dProxyForm.no_proxy}
                  onChange={(e) => setDProxyForm((prev) => ({ ...prev, no_proxy: e.target.value }))}
                  placeholder="localhost,127.0.0.1,.local,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
                  className="md-input font-mono text-xs"
                />
              </div>
            </div>

            {proxyTestResult && tab === 'docker' && (
              <div
                className="rounded-xl px-3 py-2 text-xs flex items-center gap-2"
                style={{
                  backgroundColor: proxyTestResult.ok ? 'var(--md-success-bg)' : 'var(--md-error-bg)',
                  color: proxyTestResult.ok ? 'var(--md-success)' : 'var(--md-error)',
                }}
              >
                {proxyTestResult.ok ? <CheckCircle2 className="w-4 h-4" /> : <XCircle className="w-4 h-4" />}
                <span>
                  {proxyTestResult.ok
                    ? `OK · HTTP ${proxyTestResult.status_code} · ${proxyTestResult.latency_ms} ms (${proxyTestResult.target_url})`
                    : proxyTestResult.error}
                </span>
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
              <label className="flex items-center gap-2 text-xs cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={dProxyForm.restart_docker}
                  onChange={(e) => setDProxyForm((prev) => ({ ...prev, restart_docker: e.target.checked }))}
                />
                <span>{t('tools.restartDocker')}</span>
              </label>
              <button
                type="button"
                onClick={() => handleSaveDockerProxy(false)}
                disabled={!canWriteSystem || busyKey === 'docker-proxy'}
                className="md-btn md-btn-filled md-btn-sm"
              >
                <Save className="w-4 h-4" />
                {busyKey === 'docker-proxy' ? t('common.saving') : t('tools.saveProxy')}
              </button>
            </div>
          </div>

          {/* 2B. Docker daemon.json Registry Mirrors */}
          <div className="md-card p-5 space-y-4">
            <div>
              <h2 className="text-base font-semibold m-0">{t('tools.dockerMirrorsTitle')}</h2>
              <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                {t('tools.dockerMirrorsDesc')}
              </p>
            </div>

            {/* Quick-add Presets */}
            <div className="flex flex-wrap gap-1.5">
              {(dockerData?.mirror_presets || []).map((p: any) => {
                const exists = dMirrorsList.includes(p.url)
                return (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => addDockerMirrorUrl(p.url)}
                    disabled={exists}
                    className="md-btn md-btn-outlined md-btn-sm text-xs"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    {p.name}
                  </button>
                )
              })}
            </div>

            {/* Mirror URL Input + List */}
            <div className="flex gap-2">
              <input
                value={dNewMirror}
                onChange={(e) => setDNewMirror(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    addDockerMirrorUrl(dNewMirror)
                  }
                }}
                placeholder={t('tools.addMirrorPlaceholder')}
                className="md-input font-mono text-xs flex-1"
              />
              <button type="button" onClick={() => addDockerMirrorUrl(dNewMirror)} className="md-btn md-btn-tonal md-btn-sm">
                <Plus className="w-4 h-4" />
                {isZh ? '添加' : 'Add'}
              </button>
            </div>

            <div className="space-y-1.5">
              {dMirrorsList.length === 0 ? (
                <div className="text-xs py-2" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {isZh ? '当前未配置 registry-mirrors（直连 Docker Hub 或走上方代理）。' : 'No registry-mirrors configured.'}
                </div>
              ) : (
                dMirrorsList.map((u, idx) => (
                  <div
                    key={u}
                    className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl"
                    style={{ backgroundColor: 'var(--md-surface-container-low)' }}
                  >
                    <span className="text-xs font-mono truncate">
                      {idx + 1}. {u}
                    </span>
                    <button
                      type="button"
                      onClick={() => setDMirrorsList((prev) => prev.filter((x) => x !== u))}
                      className="md-btn-icon p-1"
                      style={{ color: 'var(--md-error)' }}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))
              )}
            </div>

            <div>
              <label className="block text-xs font-medium mb-1">{t('tools.insecureRegistries')}</label>
              <textarea
                rows={2}
                value={dInsecureText}
                onChange={(e) => setDInsecureText(e.target.value)}
                placeholder="192.168.1.10:5000"
                className="md-input font-mono text-xs"
              />
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-4 flex-wrap">
                <label className="flex items-center gap-2 text-xs cursor-pointer select-none">
                  <input
                    type="checkbox"
                    checked={dRestartMirrors}
                    onChange={(e) => setDRestartMirrors(e.target.checked)}
                  />
                  <span>{t('tools.restartDocker')}</span>
                </label>
                <button
                  type="button"
                  onClick={() => setShowDaemonJson((v) => !v)}
                  className="text-xs font-medium bg-transparent border-0 cursor-pointer p-0"
                  style={{ color: 'var(--md-primary)' }}
                >
                  {showDaemonJson ? t('tools.hideConfig') : 'daemon.json'}
                </button>
              </div>
              <button
                type="button"
                onClick={handleSaveDockerMirrors}
                disabled={!canWriteSystem || busyKey === 'docker-mirrors'}
                className="md-btn md-btn-filled md-btn-sm"
              >
                <Save className="w-4 h-4" />
                {busyKey === 'docker-mirrors' ? t('common.saving') : t('tools.saveMirrors')}
              </button>
            </div>

            {showDaemonJson && (
              <pre
                className="p-3 rounded-xl text-[11px] font-mono overflow-x-auto max-h-56 m-0"
                style={{ backgroundColor: 'var(--md-surface-container-low)', color: 'var(--md-on-surface-variant)' }}
              >
                {dockerData?.daemon_json?.raw_json || '{}'}
              </pre>
            )}
          </div>

          {/* 2C. Docker Client / Container Proxy (~/.docker/config.json, no sudo) */}
          <div className="md-card p-5 space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 className="text-base font-semibold m-0">{t('tools.dockerClientProxy')}</h2>
                <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('tools.dockerClientProxyDesc')}
                </p>
              </div>
              <button
                type="button"
                onClick={() => handleSaveDockerClientProxy(true)}
                disabled={busyKey === 'docker-client'}
                className="md-btn md-btn-outlined md-btn-sm"
                style={{ color: 'var(--md-error)' }}
              >
                <Trash2 className="w-4 h-4" />
                {t('tools.clearProxy')}
              </button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
              <div>
                <label className="block text-xs font-medium mb-1">httpProxy</label>
                <input
                  value={dClientProxy.http_proxy}
                  onChange={(e) => setDClientProxy((prev) => ({ ...prev, http_proxy: e.target.value }))}
                  placeholder="http://127.0.0.1:7890"
                  className="md-input font-mono text-xs"
                />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">httpsProxy</label>
                <input
                  value={dClientProxy.https_proxy}
                  onChange={(e) => setDClientProxy((prev) => ({ ...prev, https_proxy: e.target.value }))}
                  placeholder="http://127.0.0.1:7890"
                  className="md-input font-mono text-xs"
                />
              </div>
              <div>
                <label className="block text-xs font-medium mb-1">noProxy</label>
                <input
                  value={dClientProxy.no_proxy}
                  onChange={(e) => setDClientProxy((prev) => ({ ...prev, no_proxy: e.target.value }))}
                  placeholder="localhost,127.0.0.1,.local"
                  className="md-input font-mono text-xs"
                />
              </div>
            </div>

            <div className="flex justify-end">
              <button
                type="button"
                onClick={() => handleSaveDockerClientProxy(false)}
                disabled={busyKey === 'docker-client'}
                className="md-btn md-btn-filled md-btn-sm"
              >
                <Save className="w-4 h-4" />
                {busyKey === 'docker-client' ? t('common.saving') : t('tools.saveProxy')}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ==================== TAB 3: SYSTEM & SHELL PROXY ==================== */}
      {tab === 'proxy' && (
        <div className="space-y-5">
          {/* Current Env Snapshot */}
          <div className="md-card p-4 flex flex-wrap items-center justify-between gap-3">
            <div className="space-y-1">
              <div className="text-xs font-semibold">{t('tools.currentProcessEnv')}</div>
              <div className="flex flex-wrap gap-2 text-[11px] font-mono">
                {(['http_proxy', 'https_proxy', 'all_proxy', 'no_proxy'] as const).map((k) => {
                  const val = proxyData?.env_current?.[k]
                  return (
                    <span
                      key={k}
                      className="px-2 py-0.5 rounded-lg"
                      style={{ backgroundColor: 'var(--md-surface-container-low)', color: val ? 'var(--md-on-surface)' : 'var(--md-on-surface-muted)' }}
                    >
                      {k.toUpperCase()}={val || '—'}
                    </span>
                  )
                })}
              </div>
            </div>
            <button type="button" onClick={syncUserProxyToDocker} className="md-btn md-btn-tonal md-btn-sm">
              <ArrowRightLeft className="w-4 h-4" />
              {t('tools.syncToDocker')}
            </button>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {/* User Shell Proxy */}
            <div className="md-card p-5 space-y-3.5">
              <div>
                <h2 className="text-base font-semibold m-0">{t('tools.userShellProxy')}</h2>
                <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('tools.userShellProxyDesc')}
                </p>
              </div>
              <div className="space-y-2.5">
                <div>
                  <label className="block text-xs font-medium mb-1">HTTP_PROXY</label>
                  <input
                    value={userProxyForm.http_proxy}
                    onChange={(e) => setUserProxyForm((p) => ({ ...p, http_proxy: e.target.value }))}
                    placeholder="http://127.0.0.1:7890"
                    className="md-input font-mono text-xs"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">HTTPS_PROXY</label>
                  <input
                    value={userProxyForm.https_proxy}
                    onChange={(e) => setUserProxyForm((p) => ({ ...p, https_proxy: e.target.value }))}
                    placeholder="http://127.0.0.1:7890"
                    className="md-input font-mono text-xs"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">ALL_PROXY (SOCKS5 / HTTP)</label>
                  <input
                    value={userProxyForm.all_proxy}
                    onChange={(e) => setUserProxyForm((p) => ({ ...p, all_proxy: e.target.value }))}
                    placeholder="socks5://127.0.0.1:7891"
                    className="md-input font-mono text-xs"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">NO_PROXY</label>
                  <input
                    value={userProxyForm.no_proxy}
                    onChange={(e) => setUserProxyForm((p) => ({ ...p, no_proxy: e.target.value }))}
                    className="md-input font-mono text-xs"
                  />
                </div>
                <label className="flex items-center gap-2 text-xs cursor-pointer select-none pt-1">
                  <input
                    type="checkbox"
                    checked={userProxyForm.link_shell_rc}
                    onChange={(e) => setUserProxyForm((p) => ({ ...p, link_shell_rc: e.target.checked }))}
                  />
                  <span>{t('tools.linkShellRc')}</span>
                </label>
              </div>
              <div className="flex justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={() => handleSaveProxy('user', true)}
                  disabled={busyKey === 'proxy-user'}
                  className="md-btn md-btn-outlined md-btn-sm"
                  style={{ color: 'var(--md-error)' }}
                >
                  {t('tools.clearProxy')}
                </button>
                <button
                  type="button"
                  onClick={() => handleSaveProxy('user', false)}
                  disabled={busyKey === 'proxy-user'}
                  className="md-btn md-btn-filled md-btn-sm"
                >
                  <Save className="w-4 h-4" />
                  {t('tools.saveProxy')}
                </button>
              </div>
            </div>

            {/* System Global Proxy */}
            <div className="md-card p-5 space-y-3.5">
              <div>
                <h2 className="text-base font-semibold m-0">{t('tools.systemGlobalProxy')}</h2>
                <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('tools.systemGlobalProxyDesc')}
                </p>
              </div>
              <div className="space-y-2.5">
                <div>
                  <label className="block text-xs font-medium mb-1">HTTP_PROXY</label>
                  <input
                    value={sysProxyForm.http_proxy}
                    onChange={(e) => setSysProxyForm((p) => ({ ...p, http_proxy: e.target.value }))}
                    placeholder="http://127.0.0.1:7890"
                    className="md-input font-mono text-xs"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">HTTPS_PROXY</label>
                  <input
                    value={sysProxyForm.https_proxy}
                    onChange={(e) => setSysProxyForm((p) => ({ ...p, https_proxy: e.target.value }))}
                    placeholder="http://127.0.0.1:7890"
                    className="md-input font-mono text-xs"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">ALL_PROXY</label>
                  <input
                    value={sysProxyForm.all_proxy}
                    onChange={(e) => setSysProxyForm((p) => ({ ...p, all_proxy: e.target.value }))}
                    placeholder="socks5://127.0.0.1:7891"
                    className="md-input font-mono text-xs"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium mb-1">NO_PROXY</label>
                  <input
                    value={sysProxyForm.no_proxy}
                    onChange={(e) => setSysProxyForm((p) => ({ ...p, no_proxy: e.target.value }))}
                    className="md-input font-mono text-xs"
                  />
                </div>
              </div>
              <div className="flex justify-end gap-2 pt-3">
                <button
                  type="button"
                  onClick={() => handleSaveProxy('system', true)}
                  disabled={!canWriteSystem || busyKey === 'proxy-system'}
                  className="md-btn md-btn-outlined md-btn-sm"
                  style={{ color: 'var(--md-error)' }}
                >
                  {t('tools.clearProxy')}
                </button>
                <button
                  type="button"
                  onClick={() => handleSaveProxy('system', false)}
                  disabled={!canWriteSystem || busyKey === 'proxy-system'}
                  className="md-btn md-btn-filled md-btn-sm"
                >
                  <Save className="w-4 h-4" />
                  {t('tools.saveProxy')}
                </button>
              </div>
            </div>
          </div>

          {/* Proxy Connectivity Tester */}
          <div className="md-card p-5 space-y-3.5">
            <h2 className="text-base font-semibold m-0">{t('tools.proxyTestTitle')}</h2>
            <div className="grid grid-cols-1 md:grid-cols-12 gap-3 items-end">
              <div className="md:col-span-5">
                <label className="block text-xs font-medium mb-1">{t('tools.proxyTestUrl')}</label>
                <input
                  value={proxyTestUrl}
                  onChange={(e) => setProxyTestUrl(e.target.value)}
                  placeholder="http://127.0.0.1:7890"
                  className="md-input font-mono text-xs"
                />
              </div>
              <div className="md:col-span-5">
                <div className="flex items-center justify-between mb-1">
                  <label className="text-xs font-medium">{t('tools.proxyTestTarget')}</label>
                  <div className="flex gap-2 text-[11px]">
                    <button type="button" onClick={() => setProxyTestTarget('https://www.google.com/generate_204')} className="bg-transparent border-0 cursor-pointer p-0" style={{ color: 'var(--md-primary)' }}>
                      Google
                    </button>
                    <button type="button" onClick={() => setProxyTestTarget('https://api.github.com')} className="bg-transparent border-0 cursor-pointer p-0" style={{ color: 'var(--md-primary)' }}>
                      GitHub
                    </button>
                    <button type="button" onClick={() => setProxyTestTarget('https://registry-1.docker.io/v2/')} className="bg-transparent border-0 cursor-pointer p-0" style={{ color: 'var(--md-primary)' }}>
                      Docker Hub
                    </button>
                  </div>
                </div>
                <input
                  value={proxyTestTarget}
                  onChange={(e) => setProxyTestTarget(e.target.value)}
                  className="md-input font-mono text-xs"
                />
              </div>
              <div className="md:col-span-2">
                <button
                  type="button"
                  onClick={() => handleTestProxy()}
                  disabled={busyKey === 'proxy-test'}
                  className="md-btn md-btn-filled w-full"
                >
                  <FlaskConical className="w-4 h-4" />
                  {busyKey === 'proxy-test' ? t('tools.testing') : t('tools.testProxy')}
                </button>
              </div>
            </div>
            {proxyTestResult && (
              <div
                className="rounded-xl px-3.5 py-2.5 text-xs flex items-center gap-2 font-mono"
                style={{
                  backgroundColor: proxyTestResult.ok ? 'var(--md-success-bg)' : 'var(--md-error-bg)',
                  color: proxyTestResult.ok ? 'var(--md-success)' : 'var(--md-error)',
                }}
              >
                {proxyTestResult.ok ? <CheckCircle2 className="w-4 h-4 shrink-0" /> : <XCircle className="w-4 h-4 shrink-0" />}
                <span className="break-all">
                  {proxyTestResult.ok
                    ? `HTTP ${proxyTestResult.status_code} · ${proxyTestResult.latency_ms} ms · ${proxyTestResult.target_url}`
                    : `${proxyTestResult.error} (${proxyTestResult.latency_ms} ms)`}
                </span>
              </div>
            )}
          </div>
        </div>
      )}

      {/* ==================== TAB 4: NETWORK DIAGNOSTICS ==================== */}
      {tab === 'network' && (
        <div className="md-card p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-base font-semibold m-0">{t('tools.netDiagTitle')}</h2>
            <div className="inline-flex flex-wrap p-1 rounded-xl gap-0.5" style={{ backgroundColor: 'var(--md-surface-container)' }}>
              {(
                [
                  ['tcp', 'TCP'],
                  ['dns', 'DNS'],
                  ['http', 'HTTP'],
                  ['ping', 'Ping'],
                  ['ip', isZh ? '公网出口 IP' : 'Public IP'],
                ] as const
              ).map(([m, lbl]) => (
                <button
                  key={m}
                  type="button"
                  onClick={() => {
                    setDiagMode(m)
                    setDiagResult(null)
                    if (m === 'http' && !diagTarget.startsWith('http')) setDiagTarget('https://api.github.com')
                    if ((m === 'tcp' || m === 'dns' || m === 'ping') && diagTarget.startsWith('http')) setDiagTarget('github.com')
                  }}
                  className="px-3 py-1 rounded-lg text-xs font-medium border-0 cursor-pointer"
                  style={{
                    backgroundColor: diagMode === m ? 'var(--md-surface)' : 'transparent',
                    color: diagMode === m ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
                  }}
                >
                  {lbl}
                </button>
              ))}
            </div>
          </div>

          <form onSubmit={handleRunDiagnose} className="grid grid-cols-1 md:grid-cols-12 gap-3 items-end">
            {diagMode !== 'ip' && (
              <div className={diagMode === 'tcp' ? 'md:col-span-6' : 'md:col-span-8'}>
                <label className="block text-xs font-medium mb-1">{t('tools.netTarget')}</label>
                <input
                  value={diagTarget}
                  onChange={(e) => setDiagTarget(e.target.value)}
                  required
                  className="md-input font-mono text-xs"
                  placeholder={diagMode === 'http' ? 'https://api.github.com' : 'github.com'}
                />
              </div>
            )}
            {diagMode === 'tcp' && (
              <div className="md:col-span-3">
                <label className="block text-xs font-medium mb-1">{t('tools.netPort')}</label>
                <input
                  type="number"
                  min={1}
                  max={65535}
                  value={diagPort}
                  onChange={(e) => setDiagPort(Number(e.target.value))}
                  className="md-input font-mono text-xs"
                />
              </div>
            )}
            {(diagMode === 'http' || diagMode === 'ip') && (
              <div className={diagMode === 'ip' ? 'md:col-span-9' : 'md:col-span-12'}>
                <label className="block text-xs font-medium mb-1">{t('tools.netOptionalProxy')}</label>
                <input
                  value={diagProxy}
                  onChange={(e) => setDiagProxy(e.target.value)}
                  placeholder="http://127.0.0.1:7890"
                  className="md-input font-mono text-xs"
                />
              </div>
            )}
            <div className="md:col-span-3">
              <button type="submit" disabled={busyKey === 'diag'} className="md-btn md-btn-filled w-full">
                <Activity className={`w-4 h-4 ${busyKey === 'diag' ? 'animate-spin' : ''}`} />
                {busyKey === 'diag' ? t('tools.netRunning') : t('tools.netRun')}
              </button>
            </div>
          </form>

          {diagResult && (
            <div className="rounded-2xl p-4 space-y-2.5" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
              {diagResult.mode === 'tcp' && (
                <div className="flex flex-wrap items-center gap-3 text-xs font-mono">
                  <StatusBadge tone={diagResult.ok ? 'success' : 'error'}>
                    {diagResult.ok ? 'CONNECTED' : 'FAILED'}
                  </StatusBadge>
                  <span>{diagResult.address}</span>
                  {diagResult.remote_addr && <span>→ {diagResult.remote_addr}</span>}
                  <span>{diagResult.latency_ms} ms</span>
                  {diagResult.error && <span style={{ color: 'var(--md-error)' }}>{diagResult.error}</span>}
                </div>
              )}

              {diagResult.mode === 'http' && (
                <div className="flex flex-wrap items-center gap-3 text-xs font-mono">
                  <StatusBadge tone={diagResult.ok ? 'success' : 'error'}>
                    {diagResult.ok ? `HTTP ${diagResult.status_code}` : 'ERROR'}
                  </StatusBadge>
                  <span>{diagResult.latency_ms} ms</span>
                  <span className="truncate">{diagResult.target_url}</span>
                  {diagResult.error && <span style={{ color: 'var(--md-error)' }}>{diagResult.error}</span>}
                </div>
              )}

              {diagResult.mode === 'dns' && (
                <div className="space-y-2 text-xs font-mono">
                  <div className="flex items-center gap-2">
                    <StatusBadge tone={diagResult.ok ? 'success' : 'error'}>{diagResult.ok ? 'OK' : 'FAIL'}</StatusBadge>
                    <span>{diagResult.target}</span>
                    <span>({diagResult.latency_ms} ms)</span>
                  </div>
                  {diagResult.error && <div style={{ color: 'var(--md-error)' }}>{diagResult.error}</div>}
                  {diagResult.a?.length > 0 && <div><strong>A:</strong> {diagResult.a.join(', ')}</div>}
                  {diagResult.aaaa?.length > 0 && <div><strong>AAAA:</strong> {diagResult.aaaa.join(', ')}</div>}
                  {diagResult.cname && <div><strong>CNAME:</strong> {diagResult.cname}</div>}
                  {diagResult.mx?.length > 0 && <div><strong>MX:</strong> {diagResult.mx.join(', ')}</div>}
                  {diagResult.txt?.length > 0 && <div><strong>TXT:</strong> {diagResult.txt.join(' | ')}</div>}
                </div>
              )}

              {diagResult.mode === 'ping' && (
                <pre className="text-[11px] font-mono whitespace-pre-wrap m-0 overflow-x-auto">{diagResult.output}</pre>
              )}

              {diagResult.mode === 'ip' && (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs font-mono">
                  <div className="p-3 rounded-xl" style={{ backgroundColor: 'var(--md-surface)' }}>
                    <div className="text-[11px] mb-1" style={{ color: 'var(--md-on-surface-muted)' }}>
                      {isZh ? '直连出口 IP' : 'Direct Outbound IP'}
                    </div>
                    {diagResult.direct?.ok ? (
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-sm font-semibold">{diagResult.direct.ip}</span>
                        <button
                          type="button"
                          onClick={() => {
                            navigator.clipboard.writeText(diagResult.direct.ip)
                            toast.success(t('common.copied'))
                          }}
                          className="md-btn-icon p-1"
                        >
                          <Copy className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    ) : (
                      <span style={{ color: 'var(--md-error)' }}>{diagResult.direct?.error}</span>
                    )}
                  </div>
                  {diagResult.via_proxy && (
                    <div className="p-3 rounded-xl" style={{ backgroundColor: 'var(--md-surface)' }}>
                      <div className="text-[11px] mb-1" style={{ color: 'var(--md-on-surface-muted)' }}>
                        {isZh ? '经代理出口 IP' : 'Via Proxy Outbound IP'}
                      </div>
                      {diagResult.via_proxy?.ok ? (
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-sm font-semibold">{diagResult.via_proxy.ip}</span>
                          <StatusBadge tone="primary">{diagResult.via_proxy.latency_ms} ms</StatusBadge>
                        </div>
                      ) : (
                        <span style={{ color: 'var(--md-error)' }}>{diagResult.via_proxy?.error}</span>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {/* ==================== TAB 5: SYSTEM UTILITIES ==================== */}
      {tab === 'system' && (
        <div className="space-y-5">
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {/* Hostname & Timezone */}
            <form onSubmit={handleSaveIdentity} className="md-card p-5 space-y-3.5">
              <div className="flex items-center justify-between">
                <h2 className="text-base font-semibold m-0 flex items-center gap-2">
                  <Server className="w-4 h-4" style={{ color: 'var(--md-primary)' }} />
                  {t('tools.identityTitle')}
                </h2>
                <span className="text-[11px] font-mono flex items-center gap-1" style={{ color: 'var(--md-on-surface-muted)' }}>
                  <Clock className="w-3.5 h-3.5" />
                  {sysUtilData?.local_time}
                </span>
              </div>

              <div>
                <label className="block text-xs font-medium mb-1">{t('tools.hostname')}</label>
                <input
                  value={identityForm.hostname}
                  onChange={(e) => setIdentityForm((p) => ({ ...p, hostname: e.target.value }))}
                  className="md-input font-mono text-xs"
                />
              </div>

              <div>
                <label className="block text-xs font-medium mb-1">{t('tools.timezone')}</label>
                <div className="flex gap-2">
                  <input
                    value={identityForm.timezone}
                    onChange={(e) => setIdentityForm((p) => ({ ...p, timezone: e.target.value }))}
                    className="md-input font-mono text-xs flex-1"
                    list="tz-presets"
                  />
                  <datalist id="tz-presets">
                    {(sysUtilData?.timezone_presets || []).map((tz: string) => (
                      <option key={tz} value={tz} />
                    ))}
                  </datalist>
                </div>
              </div>

              <label className="flex items-center gap-2 text-xs cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={identityForm.ntp_enabled}
                  onChange={(e) => setIdentityForm((p) => ({ ...p, ntp_enabled: e.target.checked }))}
                />
                <span>{t('tools.ntpSync')}</span>
              </label>

              <div className="flex justify-end pt-1">
                <button type="submit" disabled={!canWriteSystem || busyKey === 'sys-id'} className="md-btn md-btn-filled md-btn-sm">
                  <Save className="w-4 h-4" />
                  {t('tools.saveIdentity')}
                </button>
              </div>
            </form>

            {/* Swap Management */}
            <div className="md-card p-5 space-y-3.5">
              <div className="flex items-center justify-between gap-2">
                <h2 className="text-base font-semibold m-0 flex items-center gap-2">
                  <HardDrive className="w-4 h-4" style={{ color: 'var(--md-primary)' }} />
                  {t('tools.swapTitle')}
                </h2>
                <StatusBadge tone={sysUtilData?.swap?.total_bytes > 0 ? 'primary' : 'neutral'}>
                  {formatBytes(sysUtilData?.swap?.used_bytes || 0)} / {formatBytes(sysUtilData?.swap?.total_bytes || 0)}
                </StatusBadge>
              </div>

              {(sysUtilData?.swap?.entries || []).length > 0 && (
                <div className="space-y-1">
                  {sysUtilData.swap.entries.map((e: any) => (
                    <div
                      key={e.name}
                      className="flex items-center justify-between text-[11px] font-mono px-2.5 py-1.5 rounded-xl"
                      style={{ backgroundColor: 'var(--md-surface-container-low)' }}
                    >
                      <span>{e.name} ({e.type})</span>
                      <span>{formatBytes(e.used_bytes)} / {formatBytes(e.size_bytes)}</span>
                    </div>
                  ))}
                </div>
              )}

              {/* Swappiness */}
              <div className="flex items-end gap-2">
                <div className="flex-1">
                  <label className="block text-xs font-medium mb-1">{t('tools.swappiness')}</label>
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={swappinessVal}
                    onChange={(e) => setSwappinessVal(Number(e.target.value))}
                    className="md-input font-mono text-xs"
                  />
                </div>
                <button
                  type="button"
                  onClick={() => handleSwapAction('swappiness')}
                  disabled={!canWriteSystem || busyKey === 'swap-swappiness'}
                  className="md-btn md-btn-outlined md-btn-sm"
                >
                  {t('tools.saveSwappiness')}
                </button>
              </div>

              {/* Create / Remove /swapfile */}
              <div className="pt-2 space-y-2" style={{ borderTop: '1px solid var(--md-outline-variant)' }}>
                <div className="flex flex-wrap items-center gap-1.5">
                  {[1024, 2048, 4096, 8192].map((mb) => (
                    <button
                      key={mb}
                      type="button"
                      onClick={() => setSwapSizeMB(mb)}
                      className="md-btn md-btn-sm text-xs"
                      style={{
                        backgroundColor: swapSizeMB === mb ? 'var(--md-primary-container)' : 'var(--md-surface-container-low)',
                        color: swapSizeMB === mb ? 'var(--md-on-primary-container)' : 'var(--md-on-surface)',
                      }}
                    >
                      {mb / 1024} GB
                    </button>
                  ))}
                  <input
                    type="number"
                    min={128}
                    max={65536}
                    value={swapSizeMB}
                    onChange={(e) => setSwapSizeMB(Number(e.target.value))}
                    className="md-input font-mono text-xs w-24 py-1"
                  />
                  <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>MB</span>
                </div>
                <label className="flex items-center gap-2 text-xs cursor-pointer select-none">
                  <input type="checkbox" checked={swapFstab} onChange={(e) => setSwapFstab(e.target.checked)} />
                  <span>{t('tools.persistFstab')}</span>
                </label>
                <div className="flex justify-end gap-2">
                  {sysUtilData?.swap?.swapfile_exists && (
                    <button
                      type="button"
                      onClick={() => handleSwapAction('remove')}
                      disabled={!canWriteSystem || busyKey === 'swap-remove'}
                      className="md-btn md-btn-outlined md-btn-sm"
                      style={{ color: 'var(--md-error)' }}
                    >
                      <Trash2 className="w-4 h-4" />
                      {t('tools.removeSwap')}
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => handleSwapAction('create')}
                    disabled={!canWriteSystem || busyKey === 'swap-create'}
                    className="md-btn md-btn-filled md-btn-sm"
                  >
                    <Plus className="w-4 h-4" />
                    {busyKey === 'swap-create' ? t('common.saving') : t('tools.createSwap')}
                  </button>
                </div>
              </div>
            </div>
          </div>

          {/* DNS & /etc/hosts */}
          <div className="md-card p-5 space-y-3.5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2 className="text-base font-semibold m-0 flex items-center gap-2">
                  <FileText className="w-4 h-4" style={{ color: 'var(--md-primary)' }} />
                  {t('tools.hostsTitle')}
                </h2>
                <div className="flex flex-wrap items-center gap-1.5 mt-1.5">
                  <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>{t('tools.currentDns')}:</span>
                  {(sysUtilData?.dns_servers || []).length > 0 ? (
                    sysUtilData.dns_servers.map((d: string) => (
                      <StatusBadge key={d} tone="neutral">{d}</StatusBadge>
                    ))
                  ) : (
                    <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>—</span>
                  )}
                </div>
              </div>
              <button
                type="button"
                onClick={handleSaveHosts}
                disabled={!canWriteSystem || busyKey === 'hosts'}
                className="md-btn md-btn-filled md-btn-sm"
              >
                <Save className="w-4 h-4" />
                {busyKey === 'hosts' ? t('common.saving') : t('tools.saveHosts')}
              </button>
            </div>

            <CodeEditor
              value={hostsText}
              onChange={setHostsText}
              onSave={canWriteSystem ? handleSaveHosts : undefined}
              label={sysUtilData?.hosts?.path || '/etc/hosts'}
              minHeight="240px"
              readOnly={!canWriteSystem}
            />
          </div>
        </div>
      )}

      {/* Command Output Modal */}
      <Modal
        open={Boolean(cmdOutputModal)}
        onClose={() => setCmdOutputModal(null)}
        title={cmdOutputModal?.title || ''}
        maxWidth="max-w-2xl"
      >
        <pre
          className="text-xs font-mono p-3.5 rounded-xl overflow-auto max-h-[60vh] whitespace-pre-wrap m-0"
          style={{ backgroundColor: 'var(--md-surface-container-low)' }}
        >
          {cmdOutputModal?.output}
        </pre>
      </Modal>
    </div>
  )
}

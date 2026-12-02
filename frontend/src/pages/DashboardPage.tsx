import { useEffect, useState } from 'react'
import {
  Cpu,
  MemoryStick,
  HardDrive,
  ArrowDownUp,
  Server,
  Globe,
  Container,
  Cog,
  Terminal,
  FolderOpen,
  ShieldCheck,
  AlertTriangle,
  RefreshCw,
} from 'lucide-react'
import { api, buildWsUrl } from '../lib/api'
import { formatBytes, formatRate, formatTimestamp, formatUptime } from '../lib/format'
import { useI18n } from '../contexts/I18nContext'
import { MetricChart, ProgressBar } from '../components/MetricChart'
import { StatusBadge } from '../components/StatusBadge'
import type { NavPage } from '../components/Layout'

interface HistoryPoint {
  ts: number
  cpu: number
  mem: number
  net_rx: number
  net_tx: number
}

export function DashboardPage({ onNavigate }: { onNavigate: (p: NavPage) => void }) {
  const { t } = useI18n()
  const [host, setHost] = useState<any>(null)
  const [metrics, setMetrics] = useState<any>(null)
  const [disks, setDisks] = useState<any[]>([])
  const [history, setHistory] = useState<HistoryPoint[]>([])
  const [wsLive, setWsLive] = useState(false)

  const [containerSummary, setContainerSummary] = useState<{ running: number; total: number; runtimes: string[] }>({ running: 0, total: 0, runtimes: [] })
  const [systemdSummary, setSystemdSummary] = useState<{ active: number; failed: number; available: boolean }>({ active: 0, failed: 0, available: false })
  const [sitesSummary, setSitesSummary] = useState<{ count: number; reachable: boolean }>({ count: 0, reachable: false })
  const [recentAudits, setRecentAudits] = useState<any[]>([])

  const loadSummaries = async () => {
    const [cRes, sRes, siteRes, caddyRes, auditRes] = await Promise.allSettled([
      api('/api/containers'),
      api('/api/systemd/units?unit_type=service'),
      api('/api/caddy/sites'),
      api('/api/caddy/status'),
      api('/api/system/audit?limit=6'),
    ])
    if (cRes.status === 'fulfilled') {
      const list = cRes.value.containers || []
      const rts = (cRes.value.runtimes || []).filter((r: any) => r.available).map((r: any) => r.name)
      setContainerSummary({
        running: list.filter((x: any) => x.state === 'running').length,
        total: list.length,
        runtimes: rts,
      })
    }
    if (sRes.status === 'fulfilled') {
      const units = sRes.value.units || []
      setSystemdSummary({
        available: Boolean(sRes.value.available),
        active: units.filter((u: any) => u.active === 'active').length,
        failed: units.filter((u: any) => u.active === 'failed').length,
      })
    }
    if (siteRes.status === 'fulfilled') {
      setSitesSummary((prev) => ({ ...prev, count: (siteRes.value.sites || []).length }))
    }
    if (caddyRes.status === 'fulfilled') {
      setSitesSummary((prev) => ({ ...prev, reachable: Boolean(caddyRes.value.admin_reachable) }))
    }
    if (auditRes.status === 'fulfilled') {
      setRecentAudits(auditRes.value.logs || [])
    }
  }

  useEffect(() => {
    api('/api/system/overview')
      .then((data) => {
        setHost(data.host)
        setMetrics(data.metrics)
        setDisks(data.disks || [])
        setHistory(data.history || [])
      })
      .catch(() => {})

    loadSummaries()

    let ws: WebSocket | null = null
    let closed = false
    const connect = () => {
      if (closed) return
      ws = new WebSocket(buildWsUrl('/api/system/ws/metrics'))
      ws.onopen = () => setWsLive(true)
      ws.onmessage = (evt) => {
        try {
          const msg = JSON.parse(evt.data)
          if (msg.host) setHost(msg.host)
          if (msg.metrics) {
            setMetrics(msg.metrics)
            if (msg.type === 'init' && Array.isArray(msg.history)) {
              setHistory(msg.history)
            } else {
              setHistory((prev) => [
                ...prev.slice(-59),
                {
                  ts: msg.metrics.ts,
                  cpu: msg.metrics.cpu_percent,
                  mem: msg.metrics.memory.percent,
                  net_rx: msg.metrics.network.rx_rate,
                  net_tx: msg.metrics.network.tx_rate,
                },
              ])
            }
          }
          if (msg.disks) setDisks(msg.disks)
        } catch {
          // ignore
        }
      }
      ws.onclose = () => {
        setWsLive(false)
        if (!closed) setTimeout(connect, 3000)
      }
    }
    connect()
    return () => {
      closed = true
      ws?.close()
    }
  }, [])

  const primaryDisk = disks[0]
  const cpuPct = metrics?.cpu_percent ?? 0
  const memPct = metrics?.memory?.percent ?? 0

  return (
    <div className="space-y-6 animate-fade-in">
      {/* Header Row */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-2xl font-semibold m-0 tracking-tight">
              {host?.hostname || t('dash.titleFallback')}
            </h1>
            <StatusBadge tone={wsLive ? 'success' : 'neutral'} dot>
              {wsLive ? t('dash.liveTelemetry') : t('dash.connecting')}
            </StatusBadge>
            {host?.package_manager && host.package_manager !== 'none' && (
              <StatusBadge tone="primary">
                {host.distro_family.toUpperCase()} · {host.package_manager}
              </StatusBadge>
            )}
          </div>
          <p className="text-sm mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {host
              ? `${host.os} · ${host.arch} · ${t('dash.kernel')} ${host.kernel} · ${t('dash.uptime')} ${formatUptime(host.uptime_seconds)}`
              : t('dash.loadingEnv')}
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button onClick={() => onNavigate('files')} className="md-btn md-btn-outlined md-btn-sm">
            <FolderOpen className="w-4 h-4" />
            {t('dash.filesBtn')}
          </button>
          <button onClick={() => onNavigate('terminal')} className="md-btn md-btn-tonal md-btn-sm">
            <Terminal className="w-4 h-4" />
            {t('dash.webshellBtn')}
          </button>
          <button onClick={loadSummaries} className="md-btn-icon" title={t('common.refresh')}>
            <RefreshCw className="w-4 h-4" />
          </button>
        </div>
      </div>

      {/* Top 4 KPI Metric Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-3">
            <span className="text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('dash.cpu')}
            </span>
            <div className="w-9 h-9 rounded-xl flex items-center justify-center" style={{ backgroundColor: 'var(--md-primary-container)', color: 'var(--md-on-primary-container)' }}>
              <Cpu className="w-4 h-4" />
            </div>
          </div>
          <div className="text-3xl font-semibold tabular-nums mb-1">{cpuPct.toFixed(1)}%</div>
          <ProgressBar percent={cpuPct} color="#1a73e8" />
          <div className="flex items-center justify-between text-xs mt-2.5" style={{ color: 'var(--md-on-surface-muted)' }}>
            <span>{host?.cpu_cores_logical || '—'} vCPU ({host?.cpu_cores_physical || '—'} {t('dash.cores')})</span>
            <span className="tabular-nums">{t('dash.load')} {metrics?.load_avg?.join(' / ') || '—'}</span>
          </div>
        </div>

        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-3">
            <span className="text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('dash.memory')}
            </span>
            <div className="w-9 h-9 rounded-xl flex items-center justify-center" style={{ backgroundColor: 'var(--md-success-bg)', color: 'var(--md-success)' }}>
              <MemoryStick className="w-4 h-4" />
            </div>
          </div>
          <div className="text-3xl font-semibold tabular-nums mb-1">{memPct.toFixed(1)}%</div>
          <ProgressBar percent={memPct} color="#1e8e3e" />
          <div className="flex items-center justify-between text-xs mt-2.5 tabular-nums" style={{ color: 'var(--md-on-surface-muted)' }}>
            <span>{formatBytes(metrics?.memory?.used)} / {formatBytes(metrics?.memory?.total)}</span>
            <span>{t('dash.swap')} {metrics?.memory?.swap_percent ?? 0}%</span>
          </div>
        </div>

        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-3">
            <span className="text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('dash.storage')} ({primaryDisk?.mountpoint || '/'})
            </span>
            <div className="w-9 h-9 rounded-xl flex items-center justify-center" style={{ backgroundColor: 'var(--md-warning-bg)', color: 'var(--md-warning)' }}>
              <HardDrive className="w-4 h-4" />
            </div>
          </div>
          <div className="text-3xl font-semibold tabular-nums mb-1">{primaryDisk ? `${primaryDisk.percent}%` : '—'}</div>
          <ProgressBar percent={primaryDisk?.percent || 0} color="#e37400" />
          <div className="flex items-center justify-between text-xs mt-2.5 tabular-nums" style={{ color: 'var(--md-on-surface-muted)' }}>
            <span>{primaryDisk ? `${formatBytes(primaryDisk.used)} / ${formatBytes(primaryDisk.total)}` : t('dash.noVolumes')}</span>
            <span>{disks.length} {t('dash.mounts')}</span>
          </div>
        </div>

        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-3">
            <span className="text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('dash.networkIo')}
            </span>
            <div className="w-9 h-9 rounded-xl flex items-center justify-center" style={{ backgroundColor: 'var(--md-purple-bg)', color: 'var(--md-purple)' }}>
              <ArrowDownUp className="w-4 h-4" />
            </div>
          </div>
          <div className="text-xl font-semibold tabular-nums leading-tight">
            ↓ {formatRate(metrics?.network?.rx_rate)}
          </div>
          <div className="text-sm font-medium tabular-nums mt-0.5 mb-2" style={{ color: 'var(--md-on-surface-variant)' }}>
            ↑ {formatRate(metrics?.network?.tx_rate)}
          </div>
          <div className="text-xs truncate font-mono" style={{ color: 'var(--md-on-surface-muted)' }}>
            {host?.primary_interface ? `${host.primary_interface} · ` : 'IP: '}
            {host?.ip_addresses?.slice(0, 2).join(', ') || '127.0.0.1'}
          </div>
        </div>
      </div>

      {/* Real-time Telemetry Charts */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-base font-semibold m-0">{t('dash.computeChart')}</h2>
            <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>{t('dash.rollingWindow')}</span>
          </div>
          <MetricChart
            maxValue={100}
            series={[
              { label: 'CPU', color: '#1a73e8', values: history.map((h) => h.cpu) },
              { label: t('dash.memory'), color: '#1e8e3e', values: history.map((h) => h.mem) },
            ]}
          />
        </div>

        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-base font-semibold m-0">{t('dash.netChart')}</h2>
            <span className="text-xs tabular-nums" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('dash.totalTraffic')} ↓ {formatBytes(metrics?.network?.bytes_recv)} · ↑ {formatBytes(metrics?.network?.bytes_sent)}
            </span>
          </div>
          <MetricChart
            formatValue={(v) => formatRate(v)}
            series={[
              { label: t('dash.inbound'), color: '#1a73e8', values: history.map((h) => h.net_rx) },
              { label: t('dash.outbound'), color: '#9334e6', values: history.map((h) => h.net_tx) },
            ]}
          />
        </div>
      </div>

      {/* Infrastructure Summary Tiles */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <button
          onClick={() => onNavigate('websites')}
          className="md-card md-card-interactive p-5 text-left cursor-pointer"
        >
          <div className="flex items-center justify-between mb-3">
            <div className="flex items-center gap-2.5">
              <Globe className="w-5 h-5" style={{ color: 'var(--md-primary)' }} />
              <span className="font-semibold text-sm">{t('dash.caddySites')}</span>
            </div>
            <StatusBadge tone={sitesSummary.reachable ? 'success' : 'neutral'} dot>
              {sitesSummary.reachable ? t('dash.adminApiLive') : t('dash.dropinReady')}
            </StatusBadge>
          </div>
          <div className="text-2xl font-semibold tabular-nums">{sitesSummary.count}</div>
          <div className="text-xs mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('dash.caddySitesDesc')}
          </div>
        </button>

        <button
          onClick={() => onNavigate('containers')}
          className="md-card md-card-interactive p-5 text-left cursor-pointer"
        >
          <div className="flex items-center justify-between mb-3">
            <div className="flex items-center gap-2.5">
              <Container className="w-5 h-5" style={{ color: 'var(--md-purple)' }} />
              <span className="font-semibold text-sm">{t('dash.dockerPodman')}</span>
            </div>
            <StatusBadge tone={containerSummary.runtimes.length ? 'purple' : 'neutral'}>
              {containerSummary.runtimes.length ? containerSummary.runtimes.join(' + ') : t('dash.noDaemon')}
            </StatusBadge>
          </div>
          <div className="text-2xl font-semibold tabular-nums">
            {containerSummary.running}{' '}
            <span className="text-sm font-normal" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('dash.runningOf', { total: containerSummary.total })}
            </span>
          </div>
          <div className="text-xs mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('dash.containersDesc')}
          </div>
        </button>

        <button
          onClick={() => onNavigate('systemd')}
          className="md-card md-card-interactive p-5 text-left cursor-pointer"
        >
          <div className="flex items-center justify-between mb-3">
            <div className="flex items-center gap-2.5">
              <Cog className="w-5 h-5" style={{ color: 'var(--md-success)' }} />
              <span className="font-semibold text-sm">{t('dash.systemdServices')}</span>
            </div>
            {systemdSummary.failed > 0 ? (
              <StatusBadge tone="error">
                <AlertTriangle className="w-3 h-3" />
                {t('dash.failedCount', { count: systemdSummary.failed })}
              </StatusBadge>
            ) : (
              <StatusBadge tone={systemdSummary.available ? 'success' : 'neutral'}>
                {systemdSummary.available ? t('dash.healthy') : t('dash.linuxOnly')}
              </StatusBadge>
            )}
          </div>
          <div className="text-2xl font-semibold tabular-nums">{systemdSummary.active}</div>
          <div className="text-xs mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('dash.systemdDesc')}
          </div>
        </button>
      </div>

      {/* Disks + Recent Audit Trail */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-4">
            <h2 className="text-base font-semibold m-0 flex items-center gap-2">
              <Server className="w-4 h-4" style={{ color: 'var(--md-primary)' }} />
              {t('dash.mountedVolumes')}
            </h2>
            <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('dash.filesystemsCount', { count: disks.length })}
            </span>
          </div>
          <div className="space-y-3.5">
            {disks.map((d) => (
              <div key={d.mountpoint}>
                <div className="flex items-center justify-between text-xs mb-1">
                  <div className="flex items-center gap-2 min-w-0">
                    <span className="font-mono font-medium truncate">{d.mountpoint}</span>
                    <span className="px-1.5 py-0.5 rounded text-[10px] font-mono" style={{ backgroundColor: 'var(--md-surface-container)', color: 'var(--md-on-surface-muted)' }}>
                      {d.fstype}
                    </span>
                  </div>
                  <span className="tabular-nums shrink-0" style={{ color: 'var(--md-on-surface-variant)' }}>
                    {formatBytes(d.used)} / {formatBytes(d.total)} ({d.percent}%)
                  </span>
                </div>
                <ProgressBar percent={d.percent} />
              </div>
            ))}
          </div>
        </div>

        <div className="md-card p-5">
          <div className="flex items-center justify-between mb-4">
            <h2 className="text-base font-semibold m-0 flex items-center gap-2">
              <ShieldCheck className="w-4 h-4" style={{ color: 'var(--md-success)' }} />
              {t('dash.recentAudit')}
            </h2>
            <button onClick={() => onNavigate('logs')} className="md-btn md-btn-text md-btn-sm">
              {t('common.viewAll')}
            </button>
          </div>
          {recentAudits.length === 0 ? (
            <p className="text-sm m-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('dash.noAudit')}</p>
          ) : (
            <div className="divide-y" style={{ borderColor: 'var(--md-outline-variant)' }}>
              {recentAudits.map((log) => (
                <div key={log.id} className="py-2.5 flex items-center justify-between gap-3 text-xs">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold">{log.action}</span>
                      <span className="font-mono truncate" style={{ color: 'var(--md-on-surface-muted)' }}>
                        {log.resource}
                      </span>
                    </div>
                    <div className="truncate mt-0.5" style={{ color: 'var(--md-on-surface-muted)' }}>
                      {log.actor} · {log.detail || log.ip_address || 'local'}
                    </div>
                  </div>
                  <span className="shrink-0 tabular-nums" style={{ color: 'var(--md-on-surface-muted)' }}>
                    {formatTimestamp(log.timestamp).slice(11)}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

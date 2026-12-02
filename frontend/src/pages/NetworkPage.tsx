import { useEffect, useState } from 'react'
import { Network, Shield, RefreshCw, ChevronDown, ChevronRight } from 'lucide-react'
import { api } from '../lib/api'
import { formatBytes } from '../lib/format'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'

function InterfaceCard({ iface }: { iface: any }) {
  return (
    <div className="md-card p-4 space-y-2.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <span className="font-mono font-semibold text-sm truncate">{iface.name}</span>
          {iface.kind === 'tunnel' && <StatusBadge tone="purple">VPN</StatusBadge>}
        </div>
        <StatusBadge tone={iface.is_up ? 'success' : 'neutral'} dot>
          {iface.is_up ? 'UP' : 'DOWN'}
        </StatusBadge>
      </div>
      <div className="space-y-1 text-xs font-mono">
        {iface.ipv4.length > 0 && (
          <div className="truncate">
            <span style={{ color: 'var(--md-on-surface-muted)' }}>IPv4: </span>
            {iface.ipv4.join(', ')}
          </div>
        )}
        {iface.ipv6.length > 0 && (
          <div className="truncate">
            <span style={{ color: 'var(--md-on-surface-muted)' }}>IPv6: </span>
            {iface.ipv6[0]}
          </div>
        )}
        {iface.mac && (
          <div className="truncate">
            <span style={{ color: 'var(--md-on-surface-muted)' }}>MAC: </span>
            {iface.mac}
          </div>
        )}
      </div>
      <div
        className="flex items-center justify-between text-[11px] pt-2 tabular-nums"
        style={{ borderTop: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}
      >
        <span>↓ {formatBytes(iface.bytes_recv)}</span>
        <span>↑ {formatBytes(iface.bytes_sent)}</span>
        <span>MTU {iface.mtu}</span>
      </div>
    </div>
  )
}

export function NetworkPage() {
  const toast = useToast()
  const { t } = useI18n()
  const [interfaces, setInterfaces] = useState<any[]>([])
  const [firewall, setFirewall] = useState<any>(null)
  const [loading, setLoading] = useState(true)
  const [showVirtual, setShowVirtual] = useState(false)

  const load = async () => {
    setLoading(true)
    try {
      const res = await api('/api/system/network')
      setInterfaces(res.interfaces || [])
      setFirewall(res.firewall || null)
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load()
  }, [])

  const primaryInterfaces = interfaces.filter((i) => !i.is_virtual)
  const virtualInterfaces = interfaces.filter((i) => i.is_virtual)

  return (
    <div className="space-y-6 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold m-0">{t('net.title')}</h1>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('net.subtitle')}</p>
        </div>
        <button onClick={load} className="md-btn md-btn-outlined md-btn-sm">
          <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
          {t('common.refresh')}
        </button>
      </div>

      {/* Firewall Card */}
      <div className="md-card p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2.5">
            <Shield className="w-5 h-5" style={{ color: 'var(--md-primary)' }} />
            <h2 className="text-base font-semibold m-0">{t('net.firewall')}</h2>
            {firewall?.backend && firewall.backend !== 'none' && <StatusBadge tone="primary">{firewall.backend}</StatusBadge>}
            <StatusBadge tone={firewall?.active ? 'success' : 'neutral'} dot>
              {firewall?.active ? t('net.fwActive') : t('net.fwInactive')}
            </StatusBadge>
          </div>
        </div>

        {firewall?.rules?.length > 0 ? (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr style={{ borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                  <th className="py-2 pr-3 font-medium">#</th>
                  <th className="py-2 px-3 font-medium">{t('net.colTo')}</th>
                  <th className="py-2 px-3 font-medium">{t('net.colAction')}</th>
                  <th className="py-2 px-3 font-medium">{t('net.colFrom')}</th>
                  <th className="py-2 pl-3 font-medium">{t('net.colNote')}</th>
                </tr>
              </thead>
              <tbody>
                {firewall.rules.map((r: any, i: number) => (
                  <tr key={i} style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                    <td className="py-2 pr-3 font-mono opacity-65">{r.id}</td>
                    <td className="py-2 px-3 font-mono font-semibold">{r.to}</td>
                    <td className="py-2 px-3">
                      <StatusBadge tone={r.action.includes('ALLOW') ? 'success' : r.action.includes('LIMIT') ? 'warning' : 'error'}>
                        {r.action}
                      </StatusBadge>
                    </td>
                    <td className="py-2 px-3 font-mono">{r.from}</td>
                    <td className="py-2 pl-3" style={{ color: 'var(--md-on-surface-muted)' }}>{r.comment || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : firewall?.raw ? (
          <pre
            className="p-4 rounded-2xl text-xs font-mono overflow-auto max-h-72 m-0"
            style={{ backgroundColor: 'var(--md-surface-container-low)', color: 'var(--md-on-surface-variant)' }}
          >
            {firewall.raw}
          </pre>
        ) : (
          <p className="text-xs m-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {firewall?.note || firewall?.reason || t('net.noRules')}
          </p>
        )}
      </div>

      {/* Primary / Physical Interfaces */}
      <div>
        <h2 className="text-base font-semibold mt-0 mb-3 flex items-center gap-2">
          <Network className="w-4 h-4" style={{ color: 'var(--md-primary)' }} />
          {t('net.interfaces', { count: primaryInterfaces.length })}
        </h2>
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {primaryInterfaces.map((iface) => (
            <InterfaceCard key={iface.name} iface={iface} />
          ))}
        </div>
      </div>

      {/* Collapsed Virtual / Container / Bridge / Loopback Interfaces */}
      {virtualInterfaces.length > 0 && (
        <div className="md-card overflow-hidden">
          <button
            type="button"
            onClick={() => setShowVirtual((v) => !v)}
            className="w-full flex items-center justify-between px-5 py-3.5 bg-transparent border-0 cursor-pointer text-left hover:bg-black/[0.02] dark:hover:bg-white/[0.03]"
            style={{ color: 'var(--md-on-surface)' }}
          >
            <div className="flex items-center gap-2">
              {showVirtual ? <ChevronDown className="w-4 h-4 opacity-70" /> : <ChevronRight className="w-4 h-4 opacity-70" />}
              <span className="text-sm font-semibold">
                {t('net.virtualInterfaces', { count: virtualInterfaces.length })}
              </span>
              <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>
                {t('net.virtualHint')}
              </span>
            </div>
            <span className="text-xs" style={{ color: 'var(--md-primary)' }}>
              {showVirtual ? t('net.collapse') : t('net.expand')}
            </span>
          </button>

          {showVirtual && (
            <div
              className="p-4 grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3.5"
              style={{ borderTop: '1px solid var(--md-outline-variant)', backgroundColor: 'var(--md-surface-container-low)' }}
            >
              {virtualInterfaces.map((iface) => (
                <InterfaceCard key={iface.name} iface={iface} />
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  )
}

import { useEffect, useState } from 'react'
import { Activity, RefreshCw, Skull, Network } from 'lucide-react'
import { api } from '../lib/api'
import { formatBytes } from '../lib/format'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'

export function ProcessesPage() {
  const toast = useToast()
  const { t } = useI18n()
  const [tab, setTab] = useState<'processes' | 'ports'>('processes')
  const [processes, setProcesses] = useState<any[]>([])
  const [ports, setPorts] = useState<any[]>([])
  const [search, setSearch] = useState('')
  const [sortBy, setSortBy] = useState<'cpu' | 'memory' | 'pid' | 'name'>('cpu')
  const [loading, setLoading] = useState(true)

  const load = async () => {
    setLoading(true)
    try {
      if (tab === 'processes') {
        const res = await api(`/api/system/processes?search=${encodeURIComponent(search)}&sort_by=${sortBy}&limit=150`)
        setProcesses(res.processes || [])
      } else {
        const res = await api('/api/system/ports')
        setPorts(res.ports || [])
      }
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load()
  }, [tab, sortBy])

  const sendSignal = async (pid: number, name: string, sig: 'TERM' | 'KILL') => {
    if (!window.confirm(t('proc.confirmSignal', { name, pid, sig }))) return
    try {
      await api(`/api/system/processes/${pid}/signal`, { method: 'POST', json: { signal: sig } })
      toast.success(`SIG${sig} → ${name} (${pid})`)
      load()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const visiblePorts = ports.filter((p) => {
    if (!search.trim()) return true
    const q = search.trim().toLowerCase()
    return String(p.port).includes(q) || (p.process || '').toLowerCase().includes(q) || (p.address || '').toLowerCase().includes(q)
  })

  return (
    <div className="space-y-5 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold m-0">{t('proc.title')}</h1>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('proc.subtitle')}</p>
        </div>
        <button onClick={load} className="md-btn md-btn-outlined md-btn-sm">
          <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
          {t('common.refresh')}
        </button>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex p-1 rounded-full" style={{ backgroundColor: 'var(--md-surface-container)' }}>
          <button
            onClick={() => setTab('processes')}
            className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer"
            style={{
              backgroundColor: tab === 'processes' ? 'var(--md-surface)' : 'transparent',
              color: tab === 'processes' ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
            }}
          >
            <Activity className="w-3.5 h-3.5" />
            {t('proc.tabProcesses', { count: processes.length })}
          </button>
          <button
            onClick={() => setTab('ports')}
            className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer"
            style={{
              backgroundColor: tab === 'ports' ? 'var(--md-surface)' : 'transparent',
              color: tab === 'ports' ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
            }}
          >
            <Network className="w-3.5 h-3.5" />
            {t('proc.tabPorts', { count: ports.length })}
          </button>
        </div>

        <div className="flex items-center gap-2">
          {tab === 'processes' && (
            <select value={sortBy} onChange={(e) => setSortBy(e.target.value as any)} className="md-select py-1.5 text-xs w-40">
              <option value="cpu">{t('proc.sortCpu')}</option>
              <option value="memory">{t('proc.sortMem')}</option>
              <option value="pid">{t('proc.sortPid')}</option>
              <option value="name">{t('proc.sortName')}</option>
            </select>
          )}
          <form
            onSubmit={(e) => {
              e.preventDefault()
              load()
            }}
            className="w-full sm:w-auto"
          >
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={tab === 'processes' ? t('proc.searchProc') : t('proc.searchPort')}
              className="md-input py-1.5 text-xs w-full sm:w-52"
            />
          </form>
        </div>
      </div>

      {tab === 'processes' ? (
        <div className="md-card overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-sm">
              <thead>
                <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                  <th className="py-3 px-4 font-medium">PID</th>
                  <th className="py-3 px-3 font-medium">{t('proc.colCmd')}</th>
                  <th className="py-3 px-3 font-medium hidden md:table-cell">{t('proc.colUser')}</th>
                  <th className="py-3 px-3 font-medium">CPU %</th>
                  <th className="py-3 px-3 font-medium">{t('proc.colMem')}</th>
                  <th className="py-3 px-4 text-right font-medium">{t('proc.colSignal')}</th>
                </tr>
              </thead>
              <tbody>
                {processes.map((p) => (
                  <tr key={p.pid} className="hover:bg-black/[0.02] dark:hover:bg-white/[0.03]" style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                    <td className="py-2.5 px-4 font-mono text-xs tabular-nums">{p.pid}</td>
                    <td className="py-2.5 px-3 max-w-md">
                      <div className="font-medium text-xs truncate">{p.name}</div>
                      <div className="text-[11px] font-mono truncate" style={{ color: 'var(--md-on-surface-muted)' }}>{p.cmdline}</div>
                    </td>
                    <td className="py-2.5 px-3 text-xs hidden md:table-cell" style={{ color: 'var(--md-on-surface-muted)' }}>{p.username || '—'}</td>
                    <td className="py-2.5 px-3 font-mono text-xs tabular-nums">{p.cpu_percent.toFixed(1)}%</td>
                    <td className="py-2.5 px-3 font-mono text-xs tabular-nums">
                      {formatBytes(p.memory_rss)} <span className="opacity-60">({p.memory_percent}%)</span>
                    </td>
                    <td className="py-2.5 px-4 text-right">
                      <div className="inline-flex items-center gap-1">
                        <button onClick={() => sendSignal(p.pid, p.name, 'TERM')} className="md-btn md-btn-outlined md-btn-sm py-0.5 px-2 text-[11px]">
                          TERM
                        </button>
                        <button onClick={() => sendSignal(p.pid, p.name, 'KILL')} className="md-btn-icon p-1" style={{ color: 'var(--md-error)' }} title="SIGKILL">
                          <Skull className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        <div className="md-card overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-sm">
              <thead>
                <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                  <th className="py-3 px-4 font-medium">{t('proc.colPort')}</th>
                  <th className="py-3 px-3 font-medium">{t('proc.colProto')}</th>
                  <th className="py-3 px-3 font-medium">{t('proc.colBind')}</th>
                  <th className="py-3 px-3 font-medium">PID</th>
                  <th className="py-3 px-4 font-medium">{t('proc.colProcess')}</th>
                </tr>
              </thead>
              <tbody>
                {visiblePorts.map((p, idx) => (
                  <tr key={`${p.proto}-${p.address}-${p.port}-${idx}`} style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                    <td className="py-2.5 px-4 font-mono text-xs font-semibold tabular-nums" style={{ color: 'var(--md-primary)' }}>{p.port}</td>
                    <td className="py-2.5 px-3"><StatusBadge tone={p.proto.startsWith('tcp') ? 'primary' : 'purple'}>{p.proto.toUpperCase()}</StatusBadge></td>
                    <td className="py-2.5 px-3 font-mono text-xs">{p.address}</td>
                    <td className="py-2.5 px-3 font-mono text-xs tabular-nums" style={{ color: 'var(--md-on-surface-muted)' }}>{p.pid || '—'}</td>
                    <td className="py-2.5 px-4 text-xs font-medium">{p.process || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  )
}

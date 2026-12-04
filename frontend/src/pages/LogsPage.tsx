import { useEffect, useState } from 'react'
import { ScrollText, ShieldCheck, RefreshCw } from 'lucide-react'
import { api } from '../lib/api'
import { formatTimestamp } from '../lib/format'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'

export function LogsPage() {
  const toast = useToast()
  const { t } = useI18n()
  const [tab, setTab] = useState<'audit' | 'journal'>('audit')
  const [audits, setAudits] = useState<any[]>([])
  const [journal, setJournal] = useState<any>(null)
  const [search, setSearch] = useState('')
  const [unitFilter, setUnitFilter] = useState('')
  const [priority, setPriority] = useState('')
  const [loading, setLoading] = useState(true)

  const load = async () => {
    setLoading(true)
    try {
      if (tab === 'audit') {
        const res = await api(`/api/system/audit?limit=150&search=${encodeURIComponent(search)}`)
        setAudits(res.logs || [])
      } else {
        const qs = new URLSearchParams({ lines: '150' })
        if (unitFilter.trim()) qs.set('unit', unitFilter.trim())
        if (priority) qs.set('priority', priority)
        setJournal(await api(`/api/systemd/journal?${qs.toString()}`))
      }
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load()
  }, [tab, priority])

  return (
    <div className="space-y-5 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold m-0">{t('logs.title')}</h1>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('logs.subtitle')}</p>
        </div>
        <button onClick={load} className="md-btn md-btn-outlined md-btn-sm">
          <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
          {t('common.refresh')}
        </button>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex p-1 rounded-full" style={{ backgroundColor: 'var(--md-surface-container)' }}>
          <button
            onClick={() => setTab('audit')}
            className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer"
            style={{
              backgroundColor: tab === 'audit' ? 'var(--md-surface)' : 'transparent',
              color: tab === 'audit' ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
            }}
          >
            <ShieldCheck className="w-3.5 h-3.5" />
            {t('logs.tabAudit')}
          </button>
          <button
            onClick={() => setTab('journal')}
            className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer"
            style={{
              backgroundColor: tab === 'journal' ? 'var(--md-surface)' : 'transparent',
              color: tab === 'journal' ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
            }}
          >
            <ScrollText className="w-3.5 h-3.5" />
            {t('logs.tabJournal')}
          </button>
        </div>

        {tab === 'audit' ? (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              load()
            }}
            className="flex items-center gap-2 w-full sm:w-auto"
          >
            <input value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('logs.searchAudit')} className="md-input py-1.5 text-xs flex-1 sm:flex-none sm:w-60" />
            <button type="submit" className="md-btn md-btn-tonal md-btn-sm">{t('common.search')}</button>
          </form>
        ) : (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              load()
            }}
            className="flex flex-wrap items-center gap-2 w-full sm:w-auto"
          >
            <input value={unitFilter} onChange={(e) => setUnitFilter(e.target.value)} placeholder={t('logs.unitPlaceholder')} className="md-input py-1.5 text-xs flex-1 sm:flex-none sm:w-48 font-mono" />
            <select value={priority} onChange={(e) => setPriority(e.target.value)} className="md-select py-1.5 text-xs w-32">
              <option value="">{t('logs.allLevels')}</option>
              <option value="err">Error+</option>
              <option value="warning">Warning+</option>
              <option value="info">Info+</option>
            </select>
            <button type="submit" className="md-btn md-btn-tonal md-btn-sm">{t('common.filter')}</button>
          </form>
        )}
      </div>

      {tab === 'audit' ? (
        <div className="md-card overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                  <th className="py-3 px-4 font-medium">{t('logs.colTime')}</th>
                  <th className="py-3 px-3 font-medium">{t('logs.colActor')}</th>
                  <th className="py-3 px-3 font-medium">{t('logs.colAction')}</th>
                  <th className="py-3 px-3 font-medium">{t('logs.colResource')}</th>
                  <th className="py-3 px-3 font-medium hidden md:table-cell">{t('logs.colDetail')}</th>
                  <th className="py-3 px-4 font-medium">{t('common.status')}</th>
                </tr>
              </thead>
              <tbody>
                {audits.map((log) => (
                  <tr key={log.id} style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                    <td className="py-2.5 px-4 font-mono tabular-nums whitespace-nowrap" style={{ color: 'var(--md-on-surface-muted)' }}>
                      {formatTimestamp(log.timestamp)}
                    </td>
                    <td className="py-2.5 px-3 font-medium">
                      {log.actor} <span className="opacity-55 font-mono">({log.auth_method})</span>
                    </td>
                    <td className="py-2.5 px-3 font-mono font-semibold">{log.action}</td>
                    <td className="py-2.5 px-3 font-mono max-w-xs truncate">{log.resource || '—'}</td>
                    <td className="py-2.5 px-3 max-w-md truncate hidden md:table-cell" style={{ color: 'var(--md-on-surface-muted)' }}>
                      {log.detail || log.ip_address || '—'}
                    </td>
                    <td className="py-2.5 px-4">
                      <StatusBadge tone={log.status === 'ok' ? 'success' : 'error'}>{log.status}</StatusBadge>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        <div className="md-card p-4">
          {!journal?.available ? (
            <div className="py-10 text-center text-sm" style={{ color: 'var(--md-on-surface-muted)' }}>
              {journal?.reason || 'journalctl unavailable'}
            </div>
          ) : (
            <div className="rounded-2xl p-4 font-mono text-xs overflow-auto max-h-[65vh] space-y-1.5" style={{ backgroundColor: '#131314', color: '#e8eaed' }}>
              {(journal.entries || []).map((e: any, i: number) => (
                <div key={i} className="leading-relaxed break-all">
                  <span className="opacity-50 mr-2">{typeof e.ts === 'number' ? new Date(e.ts * 1000).toLocaleString() : e.ts}</span>
                  <span className="text-sky-300 mr-2">[{e.unit || 'kernel'}]</span>
                  <span>{e.message}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  )
}

import React, { useEffect, useState } from 'react'
import { Package, RefreshCw, ArrowUpCircle, Search, Download, Trash2, Sparkles, Copy, CheckCircle2 } from 'lucide-react'
import { api } from '../lib/api'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'
import { Modal } from '../components/Modal'

export function PackagesPage() {
  const toast = useToast()
  const { t } = useI18n()
  const [data, setData] = useState<any>(null)
  const [tab, setTab] = useState<'updates' | 'installed' | 'search'>('updates')
  const [installedFilter, setInstalledFilter] = useState('')
  const [repoQuery, setRepoQuery] = useState('')
  const [repoResults, setRepoResults] = useState<any[]>([])
  const [loading, setLoading] = useState(true)
  const [running, setRunning] = useState(false)
  const [cmdOutput, setCmdOutput] = useState<{ title: string; output: string } | null>(null)

  const load = async (q = installedFilter) => {
    setLoading(true)
    try {
      setData(await api(`/api/packages?search=${encodeURIComponent(q)}`))
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load('')
  }, [])

  const runAction = async (action: string, packages: string[] = []) => {
    if (action === 'remove' && !window.confirm(t('pkg.confirmRemove', { pkgs: packages.join(', ') }))) return
    setRunning(true)
    try {
      const res = await api('/api/packages/action', { method: 'POST', json: { action, packages } })
      setCmdOutput({ title: res.command || action, output: res.output || 'OK' })
      toast.success(`${action} OK`)
      load()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setRunning(false)
    }
  }

  const handleRepoSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    if (repoQuery.trim().length < 2) return
    setRunning(true)
    try {
      const res = await api(`/api/packages/search?q=${encodeURIComponent(repoQuery.trim())}`)
      setRepoResults(res.results || [])
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setRunning(false)
    }
  }

  const distro = data?.distro
  const updates = data?.updates || []
  const installed = data?.installed || []

  return (
    <div className="space-y-5 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-2xl font-semibold m-0">{t('pkg.title')}</h1>
            {distro?.manager && distro.manager !== 'none' && (
              <StatusBadge tone="primary">
                {distro.family.toUpperCase()} · {distro.manager}
                {distro.aur_helper ? ` + ${distro.aur_helper}` : ''}
              </StatusBadge>
            )}
          </div>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('pkg.subtitle', { distro: distro?.distro_name || '...' })}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button onClick={() => runAction('refresh')} disabled={!data?.available || running} className="md-btn md-btn-outlined md-btn-sm">
            <RefreshCw className={`w-4 h-4 ${running || loading ? 'animate-spin' : ''}`} />
            {t('pkg.syncMeta')}
          </button>
          <button onClick={() => runAction('clean')} disabled={!data?.available || running} className="md-btn md-btn-outlined md-btn-sm">
            {t('pkg.cleanCache')}
          </button>
          <button onClick={() => runAction('upgrade')} disabled={!data?.available || running} className="md-btn md-btn-filled md-btn-sm">
            <ArrowUpCircle className="w-4 h-4" />
            {t('pkg.upgradeAll', { count: updates.length })}
          </button>
        </div>
      </div>

      {distro?.install_hints && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
          {(['caddy', 'podman', 'docker'] as const).map((tool) => (
            <div key={tool} className="md-card p-4 flex flex-col gap-2">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold uppercase tracking-wider flex items-center gap-1.5">
                  <Sparkles className="w-3.5 h-3.5" style={{ color: 'var(--md-primary)' }} />
                  {t('pkg.installHint', { tool, family: distro.family })}
                </span>
                <button
                  onClick={() => {
                    navigator.clipboard.writeText(distro.install_hints[tool])
                    toast.success(t('common.copied'))
                  }}
                  className="md-btn-icon p-1"
                  title={t('common.copy')}
                >
                  <Copy className="w-3.5 h-3.5" />
                </button>
              </div>
              <code className="text-[11px] font-mono p-2 rounded-xl overflow-x-auto whitespace-nowrap" style={{ backgroundColor: 'var(--md-surface-container-low)', color: 'var(--md-on-surface-variant)' }}>
                {distro.install_hints[tool]}
              </code>
            </div>
          ))}
        </div>
      )}

      {!data?.available ? (
        <div className="md-card p-10 text-center">
          <Package className="w-10 h-10 mx-auto mb-3 opacity-45" />
          <div className="font-semibold">{t('pkg.unavailableTitle')}</div>
          <p className="text-xs max-w-lg mx-auto mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>{t('pkg.unavailableDesc')}</p>
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex p-1 rounded-full overflow-x-auto max-w-full" style={{ backgroundColor: 'var(--md-surface-container)' }}>
              {(
                [
                  ['updates', t('pkg.tabUpdates', { count: updates.length })],
                  ['installed', t('pkg.tabInstalled', { count: data.installed_count || installed.length })],
                  ['search', t('pkg.tabSearch')],
                ] as const
              ).map(([id, label]) => (
                <button
                  key={id}
                  onClick={() => setTab(id)}
                  className="px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer whitespace-nowrap"
                  style={{
                    backgroundColor: tab === id ? 'var(--md-surface)' : 'transparent',
                    color: tab === id ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
                  }}
                >
                  {label}
                </button>
              ))}
            </div>

            {tab === 'installed' && (
              <form
                onSubmit={(e) => {
                  e.preventDefault()
                  load(installedFilter)
                }}
                className="flex items-center gap-2 w-full sm:w-auto"
              >
                <input value={installedFilter} onChange={(e) => setInstalledFilter(e.target.value)} placeholder={t('pkg.filterInstalled')} className="md-input py-1.5 text-xs flex-1 sm:flex-none sm:w-56" />
                <button type="submit" className="md-btn md-btn-tonal md-btn-sm">{t('common.filter')}</button>
              </form>
            )}
          </div>

          {tab === 'updates' && (
            <div className="md-card overflow-hidden">
              {updates.length === 0 ? (
                <div className="p-10 text-center">
                  <CheckCircle2 className="w-9 h-9 mx-auto mb-2" style={{ color: 'var(--md-success)' }} />
                  <div className="font-semibold">{t('pkg.upToDate')}</div>
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-left border-collapse text-sm">
                    <thead>
                      <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                        <th className="py-3 px-4 font-medium">{t('pkg.colPackage')}</th>
                        <th className="py-3 px-3 font-medium">{t('pkg.colCurrent')}</th>
                        <th className="py-3 px-3 font-medium">{t('pkg.colAvailable')}</th>
                        <th className="py-3 px-3 font-medium">{t('pkg.colRepo')}</th>
                        <th className="py-3 px-4 text-right font-medium">{t('common.actions')}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {updates.map((u: any) => (
                        <tr key={u.name} style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                          <td className="py-2.5 px-4 font-mono text-xs font-semibold">{u.name}</td>
                          <td className="py-2.5 px-3 font-mono text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>{u.current_version}</td>
                          <td className="py-2.5 px-3 font-mono text-xs" style={{ color: 'var(--md-success)' }}>{u.new_version}</td>
                          <td className="py-2.5 px-3"><StatusBadge tone="neutral">{u.repo}</StatusBadge></td>
                          <td className="py-2.5 px-4 text-right">
                            <button onClick={() => runAction('upgrade', [u.name])} disabled={running} className="md-btn md-btn-tonal md-btn-sm py-1 text-xs">
                              {t('pkg.upgrade')}
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}

          {tab === 'installed' && (
            <div className="md-card overflow-hidden">
              <div className="overflow-x-auto">
                <table className="w-full text-left border-collapse text-sm">
                  <thead>
                    <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                      <th className="py-3 px-4 font-medium">{t('pkg.colPackage')}</th>
                      <th className="py-3 px-3 font-medium">{t('pkg.colVersion')}</th>
                      <th className="py-3 px-3 font-medium hidden md:table-cell">{t('common.description')}</th>
                      <th className="py-3 px-4 text-right font-medium">{t('common.actions')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {installed.map((p: any) => (
                      <tr key={p.name} style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                        <td className="py-2.5 px-4 font-mono text-xs font-semibold">{p.name}</td>
                        <td className="py-2.5 px-3 font-mono text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>{p.version}</td>
                        <td className="py-2.5 px-3 text-xs hidden md:table-cell truncate max-w-md" style={{ color: 'var(--md-on-surface-variant)' }}>{p.description || '—'}</td>
                        <td className="py-2.5 px-4 text-right">
                          <button onClick={() => runAction('remove', [p.name])} disabled={running} className="md-btn-icon p-1.5" style={{ color: 'var(--md-error)' }} title={t('common.delete')}>
                            <Trash2 className="w-4 h-4" />
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {tab === 'search' && (
            <div className="space-y-4">
              <form onSubmit={handleRepoSearch} className="flex gap-2 max-w-xl">
                <div className="relative flex-1">
                  <Search className="w-4 h-4 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" style={{ color: 'var(--md-on-surface-muted)' }} />
                  <input value={repoQuery} onChange={(e) => setRepoQuery(e.target.value)} placeholder={t('pkg.searchRepoPlaceholder', { mgr: distro.manager })} className="md-input pl-10" />
                </div>
                <button type="submit" disabled={running} className="md-btn md-btn-filled">{t('common.search')}</button>
              </form>

              {repoResults.length > 0 && (
                <div className="md-card overflow-hidden">
                  <div className="overflow-x-auto">
                    <table className="w-full text-left border-collapse text-sm">
                      <thead>
                        <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                          <th className="py-3 px-4 font-medium">{t('pkg.colPackage')}</th>
                          <th className="py-3 px-3 font-medium">{t('pkg.colRepo')}</th>
                          <th className="py-3 px-3 font-medium">{t('common.description')}</th>
                          <th className="py-3 px-4 text-right font-medium">{t('pkg.install')}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {repoResults.map((r, i) => (
                          <tr key={`${r.name}-${i}`} style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                            <td className="py-2.5 px-4 font-mono text-xs font-semibold">{r.name} {r.version && <span className="opacity-60">{r.version}</span>}</td>
                            <td className="py-2.5 px-3"><StatusBadge tone="neutral">{r.repo}</StatusBadge></td>
                            <td className="py-2.5 px-3 text-xs" style={{ color: 'var(--md-on-surface-variant)' }}>{r.description}</td>
                            <td className="py-2.5 px-4 text-right">
                              <button onClick={() => runAction('install', [r.name])} disabled={running} className="md-btn md-btn-tonal md-btn-sm py-1 text-xs">
                                <Download className="w-3.5 h-3.5" />
                                {t('pkg.install')}
                              </button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}
            </div>
          )}
        </>
      )}

      <Modal open={Boolean(cmdOutput)} onClose={() => setCmdOutput(null)} title={t('pkg.outputTitle')} subtitle={cmdOutput?.title} maxWidth="max-w-3xl">
        <pre className="p-4 rounded-2xl text-xs font-mono overflow-auto max-h-[60vh] m-0" style={{ backgroundColor: '#131314', color: '#e8eaed' }}>
          {cmdOutput?.output}
        </pre>
      </Modal>
    </div>
  )
}

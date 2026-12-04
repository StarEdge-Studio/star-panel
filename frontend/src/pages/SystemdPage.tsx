import React, { useEffect, useState } from 'react'
import {
  Cog,
  Play,
  Square,
  RotateCw,
  RefreshCw,
  Plus,
  FileCode2,
  Power,
  AlertTriangle,
  Save,
} from 'lucide-react'
import { api } from '../lib/api'
import { formatBytes } from '../lib/format'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'
import { Modal, SideDrawer } from '../components/Modal'
import { CodeEditor } from '../components/CodeEditor'

export function SystemdPage() {
  const toast = useToast()
  const { t } = useI18n()
  const [scope, setScope] = useState<'system' | 'user'>('system')
  const [unitType, setUnitType] = useState<'service' | 'timer' | 'socket' | 'all'>('service')
  const [stateFilter, setStateFilter] = useState<'all' | 'active' | 'failed' | 'inactive'>('all')
  const [search, setSearch] = useState('')
  const [units, setUnits] = useState<any[]>([])
  const [available, setAvailable] = useState(true)
  const [reason, setReason] = useState('')
  const [loading, setLoading] = useState(true)

  const [selectedUnit, setSelectedUnit] = useState<any>(null)
  const [drawerTab, setDrawerTab] = useState<'unit' | 'dropin' | 'logs'>('unit')
  const [dropinText, setDropinText] = useState('')
  const [unitLogs, setUnitLogs] = useState<any[]>([])

  const [createOpen, setCreateOpen] = useState(false)
  const [svcForm, setSvcForm] = useState({
    name: '',
    description: '',
    exec_start: '',
    working_directory: '',
    user: '',
    restart: 'on-failure',
    envText: '',
  })

  const loadUnits = async () => {
    setLoading(true)
    try {
      const qs = new URLSearchParams({ scope, unit_type: unitType, search })
      const data = await api(`/api/systemd/units?${qs.toString()}`)
      setAvailable(Boolean(data.available))
      setReason(data.reason || '')
      setUnits(data.units || [])
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    loadUnits()
  }, [scope, unitType])

  const openUnitDrawer = async (unitName: string) => {
    setDrawerTab('unit')
    try {
      const [detail, logs] = await Promise.all([
        api(`/api/systemd/units/${encodeURIComponent(unitName)}/detail?scope=${scope}`),
        api(`/api/systemd/journal?unit=${encodeURIComponent(unitName)}&scope=${scope}&lines=120`),
      ])
      setSelectedUnit(detail)
      setDropinText(detail.dropin_content || '# Drop-in override (e.g. Environment or Restart)\n[Service]\n')
      setUnitLogs(logs.entries || [])
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const runUnitAction = async (unitName: string, action: string) => {
    try {
      await api(`/api/systemd/units/${encodeURIComponent(unitName)}/action`, { method: 'POST', json: { action, scope } })
      toast.success(`systemctl ${action} ${unitName}`)
      loadUnits()
      if (selectedUnit?.unit === unitName) openUnitDrawer(unitName)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const saveDropin = async () => {
    if (!selectedUnit) return
    try {
      await api(`/api/systemd/units/${encodeURIComponent(selectedUnit.unit)}/dropin`, { method: 'PUT', json: { content: dropinText, scope } })
      toast.success(t('sysd.saveDropin'))
      openUnitDrawer(selectedUnit.unit)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleCreateService = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      const res = await api('/api/systemd/services', {
        method: 'POST',
        json: {
          ...svcForm,
          environment: svcForm.envText.split('\n').map((s) => s.trim()).filter(Boolean),
          scope,
        },
      })
      toast.success(res.unit)
      setCreateOpen(false)
      setSvcForm({ name: '', description: '', exec_start: '', working_directory: '', user: '', restart: 'on-failure', envText: '' })
      loadUnits()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const visibleUnits = units.filter((u) => {
    if (stateFilter !== 'all' && u.active !== stateFilter) return false
    if (search.trim()) {
      const q = search.trim().toLowerCase()
      return u.unit.toLowerCase().includes(q) || (u.description || '').toLowerCase().includes(q)
    }
    return true
  })

  const failedCount = units.filter((u) => u.active === 'failed').length

  return (
    <div className="space-y-5 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-2xl font-semibold m-0">{t('sysd.title')}</h1>
            {failedCount > 0 && (
              <StatusBadge tone="error">
                <AlertTriangle className="w-3 h-3" />
                {t('dash.failedCount', { count: failedCount })}
              </StatusBadge>
            )}
          </div>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('sysd.subtitle')}</p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button onClick={() => runUnitAction('daemon', 'daemon-reload')} disabled={!available} className="md-btn md-btn-outlined md-btn-sm">
            <RefreshCw className="w-4 h-4" />
            daemon-reload
          </button>
          <button onClick={() => setCreateOpen(true)} disabled={!available} className="md-btn md-btn-filled md-btn-sm">
            <Plus className="w-4 h-4" />
            {t('sysd.newService')}
          </button>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex p-1 rounded-full" style={{ backgroundColor: 'var(--md-surface-container)' }}>
            {(['system', 'user'] as const).map((sc) => (
              <button
                key={sc}
                onClick={() => setScope(sc)}
                className="px-3 py-1 rounded-full text-xs font-medium border-0 cursor-pointer"
                style={{
                  backgroundColor: scope === sc ? 'var(--md-surface)' : 'transparent',
                  color: scope === sc ? 'var(--md-on-surface)' : 'var(--md-on-surface-variant)',
                }}
              >
                {sc === 'system' ? t('sysd.scopeSystem') : t('sysd.scopeUser')}
              </button>
            ))}
          </div>

          <div className="flex p-1 rounded-full" style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}>
            {(['service', 'timer', 'socket', 'all'] as const).map((ut) => (
              <button
                key={ut}
                onClick={() => setUnitType(ut)}
                className="px-3 py-1 rounded-full text-xs font-medium border-0 cursor-pointer capitalize"
                style={{
                  backgroundColor: unitType === ut ? 'var(--md-nav-active-bg)' : 'transparent',
                  color: unitType === ut ? 'var(--md-nav-active-fg)' : 'var(--md-on-surface-variant)',
                }}
              >
                {ut === 'all' ? t('common.all') : ut}
              </button>
            ))}
          </div>

          <div className="flex p-1 rounded-full" style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}>
            {(['all', 'active', 'failed', 'inactive'] as const).map((st) => (
              <button
                key={st}
                onClick={() => setStateFilter(st)}
                className="px-2.5 py-1 rounded-full text-xs font-medium border-0 cursor-pointer"
                style={{
                  backgroundColor: stateFilter === st ? 'var(--md-surface-container-high)' : 'transparent',
                  color: stateFilter === st ? 'var(--md-on-surface)' : 'var(--md-on-surface-muted)',
                }}
              >
                {st === 'all' ? t('common.all') : st === 'active' ? t('common.active') : st === 'failed' ? t('common.failed') : t('common.inactive')}
              </button>
            ))}
          </div>
        </div>

        <div className="flex items-center gap-2 w-full sm:w-auto">
          <input value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('sysd.searchPlaceholder')} className="md-input py-1.5 text-xs flex-1 sm:flex-none sm:w-56" />
          <button onClick={loadUnits} className="md-btn-icon shrink-0" title={t('common.refresh')}>
            <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {!available ? (
        <div className="md-card p-10 text-center">
          <Cog className="w-10 h-10 mx-auto mb-3 opacity-45" />
          <div className="font-semibold text-base">{t('sysd.unavailableTitle')}</div>
          <p className="text-xs max-w-lg mx-auto mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>{reason}</p>
        </div>
      ) : (
        <div className="md-card overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-sm">
              <thead>
                <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                  <th className="py-3 px-4 font-medium">{t('sysd.colUnit')}</th>
                  <th className="py-3 px-3 font-medium">{t('sysd.colState')}</th>
                  <th className="py-3 px-3 font-medium hidden sm:table-cell">{t('sysd.colBoot')}</th>
                  <th className="py-3 px-3 font-medium hidden md:table-cell">{t('sysd.colDesc')}</th>
                  <th className="py-3 px-4 text-right font-medium">{t('common.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {visibleUnits.map((u) => {
                  const tone = u.active === 'active' ? 'success' : u.active === 'failed' ? 'error' : 'neutral'
                  const isEnabled = u.enabled === 'enabled'
                  return (
                    <tr key={u.unit} className="hover:bg-black/[0.02] dark:hover:bg-white/[0.03]" style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                      <td className="py-3 px-4">
                        <button onClick={() => openUnitDrawer(u.unit)} className="font-mono text-xs font-semibold bg-transparent border-0 p-0 cursor-pointer hover:underline text-left" style={{ color: 'var(--md-primary)' }}>
                          {u.unit}
                        </button>
                      </td>
                      <td className="py-3 px-3">
                        <StatusBadge tone={tone} dot>{u.active} ({u.sub})</StatusBadge>
                      </td>
                      <td className="py-3 px-3 hidden sm:table-cell">
                        <StatusBadge tone={isEnabled ? 'primary' : 'neutral'}>{u.enabled}</StatusBadge>
                      </td>
                      <td className="py-3 px-3 text-xs hidden md:table-cell max-w-md truncate" style={{ color: 'var(--md-on-surface-variant)' }}>
                        {u.description || '—'}
                      </td>
                      <td className="py-3 px-4 text-right">
                        <div className="inline-flex items-center gap-0.5">
                          {u.active === 'active' ? (
                            <>
                              <button onClick={() => runUnitAction(u.unit, 'restart')} className="md-btn-icon p-1.5" title={t('cnt.restart')}>
                                <RotateCw className="w-4 h-4" />
                              </button>
                              <button onClick={() => runUnitAction(u.unit, 'stop')} className="md-btn-icon p-1.5" title={t('cnt.stop')}>
                                <Square className="w-4 h-4" />
                              </button>
                            </>
                          ) : (
                            <button onClick={() => runUnitAction(u.unit, 'start')} className="md-btn-icon p-1.5" style={{ color: 'var(--md-success)' }} title={t('cnt.start')}>
                              <Play className="w-4 h-4" />
                            </button>
                          )}
                          <button onClick={() => runUnitAction(u.unit, isEnabled ? 'disable' : 'enable')} className="md-btn-icon p-1.5" title={isEnabled ? t('sysd.disableBoot') : t('sysd.enableBoot')}>
                            <Power className="w-4 h-4" style={{ color: isEnabled ? 'var(--md-primary)' : undefined }} />
                          </button>
                          <button onClick={() => openUnitDrawer(u.unit)} className="md-btn-icon p-1.5" title={t('sysd.inspectLogs')}>
                            <FileCode2 className="w-4 h-4" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}

      <SideDrawer open={Boolean(selectedUnit)} onClose={() => setSelectedUnit(null)} title={selectedUnit?.unit || ''} subtitle={selectedUnit?.properties?.FragmentPath || selectedUnit?.properties?.Description} width="max-w-3xl">
        {selectedUnit && (
          <div className="space-y-4">
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
              {[
                [t('sysd.colState'), `${selectedUnit.properties?.ActiveState || '—'} (${selectedUnit.properties?.SubState || ''})`],
                [t('sysd.colBoot'), selectedUnit.properties?.UnitFileState || '—'],
                ['Main PID', selectedUnit.properties?.MainPID || '—'],
                [t('dash.memory'), selectedUnit.properties?.MemoryCurrent && selectedUnit.properties.MemoryCurrent !== '[not set]' ? formatBytes(Number(selectedUnit.properties.MemoryCurrent)) : '—'],
              ].map(([k, v]) => (
                <div key={k} className="p-3 rounded-xl" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                  <div className="text-[11px]" style={{ color: 'var(--md-on-surface-muted)' }}>{k}</div>
                  <div className="text-xs font-semibold font-mono mt-0.5 truncate">{v}</div>
                </div>
              ))}
            </div>

            <div className="flex items-center gap-2 border-b pb-2" style={{ borderColor: 'var(--md-outline-variant)' }}>
              {(
                [
                  ['unit', t('sysd.tabUnitFile')],
                  ['dropin', t('sysd.tabDropin')],
                  ['logs', t('sysd.tabLogs', { count: unitLogs.length })],
                ] as const
              ).map(([id, label]) => (
                <button key={id} onClick={() => setDrawerTab(id)} className={`md-btn md-btn-sm ${drawerTab === id ? 'md-btn-tonal' : 'md-btn-text'}`}>
                  {label}
                </button>
              ))}
            </div>

            {drawerTab === 'unit' && <CodeEditor value={selectedUnit.unit_file || '# Empty unit file'} readOnly minHeight="55vh" label={selectedUnit.unit} />}

            {drawerTab === 'dropin' && (
              <div className="space-y-3">
                <p className="text-xs m-0" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {t('sysd.dropinHint', { path: selectedUnit.dropin_path || '99-star-panel.conf' })}
                </p>
                <CodeEditor value={dropinText} onChange={setDropinText} onSave={saveDropin} minHeight="48vh" label="99-star-panel.conf" />
                <div className="flex justify-end">
                  <button onClick={saveDropin} className="md-btn md-btn-filled md-btn-sm">
                    <Save className="w-4 h-4" />
                    {t('sysd.saveDropin')}
                  </button>
                </div>
              </div>
            )}

            {drawerTab === 'logs' && (
              <div className="rounded-2xl p-4 font-mono text-xs overflow-auto max-h-[60vh] space-y-1.5" style={{ backgroundColor: '#131314', color: '#e8eaed' }}>
                {unitLogs.length === 0 ? (
                  <div className="opacity-60">{t('sysd.noLogs')}</div>
                ) : (
                  unitLogs.map((l, i) => (
                    <div key={i} className="leading-relaxed break-all">
                      <span className="opacity-50 mr-2">{typeof l.ts === 'number' ? new Date(l.ts * 1000).toLocaleTimeString() : l.ts}</span>
                      <span
                        className="px-1.5 py-0.5 rounded text-[10px] mr-2 uppercase"
                        style={{
                          backgroundColor: l.priority === 'err' || l.priority === 'crit' ? 'rgba(242,139,130,0.2)' : 'rgba(138,180,248,0.16)',
                          color: l.priority === 'err' || l.priority === 'crit' ? '#f28b82' : '#8ab4f8',
                        }}
                      >
                        {l.priority}
                      </span>
                      <span>{l.message}</span>
                    </div>
                  ))
                )}
              </div>
            )}
          </div>
        )}
      </SideDrawer>

      <Modal open={createOpen} onClose={() => setCreateOpen(false)} title={t('sysd.createTitle')} subtitle={t('sysd.createSub', { scope })}>
        <form onSubmit={handleCreateService} className="space-y-3.5">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium mb-1">{t('sysd.serviceName')}</label>
              <input required value={svcForm.name} onChange={(e) => setSvcForm({ ...svcForm, name: e.target.value })} className="md-input font-mono" placeholder="my-api.service" />
            </div>
            <div>
              <label className="block text-xs font-medium mb-1">{t('cnt.restartPolicy')}</label>
              <select value={svcForm.restart} onChange={(e) => setSvcForm({ ...svcForm, restart: e.target.value })} className="md-select">
                <option value="on-failure">on-failure</option>
                <option value="always">always</option>
                <option value="no">no</option>
              </select>
            </div>
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('common.description')}</label>
            <input value={svcForm.description} onChange={(e) => setSvcForm({ ...svcForm, description: e.target.value })} className="md-input" />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('sysd.execStart')}</label>
            <input required value={svcForm.exec_start} onChange={(e) => setSvcForm({ ...svcForm, exec_start: e.target.value })} className="md-input font-mono" placeholder="/usr/bin/python3 -m uvicorn app:app --port 8000" />
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium mb-1">{t('sysd.workingDir')}</label>
              <input value={svcForm.working_directory} onChange={(e) => setSvcForm({ ...svcForm, working_directory: e.target.value })} className="md-input font-mono" placeholder="/opt/my-api" />
            </div>
            <div>
              <label className="block text-xs font-medium mb-1">{t('sysd.runAsUser')}</label>
              <input value={svcForm.user} onChange={(e) => setSvcForm({ ...svcForm, user: e.target.value })} className="md-input" placeholder="www-data" />
            </div>
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('cnt.envVars')}</label>
            <textarea rows={2} value={svcForm.envText} onChange={(e) => setSvcForm({ ...svcForm, envText: e.target.value })} className="md-textarea font-mono" placeholder="NODE_ENV=production" />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={() => setCreateOpen(false)} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
            <button type="submit" className="md-btn md-btn-filled">{t('sysd.createReload')}</button>
          </div>
        </form>
      </Modal>
    </div>
  )
}

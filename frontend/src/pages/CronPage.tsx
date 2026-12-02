import React, { useEffect, useState } from 'react'
import { Clock, Plus, RefreshCw, Trash2, Power } from 'lucide-react'
import { api } from '../lib/api'
import { describeCron } from '../lib/format'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'
import { Modal } from '../components/Modal'

export function CronPage() {
  const toast = useToast()
  const { t } = useI18n()
  const [data, setData] = useState<any>(null)
  const [loading, setLoading] = useState(true)
  const [createOpen, setCreateOpen] = useState(false)
  const [form, setForm] = useState({ schedule: '0 3 * * *', command: '', comment: '', enabled: true })

  const presets = [
    [t('cron.preset5m'), '*/5 * * * *'],
    [t('cron.preset1h'), '0 * * * *'],
    [t('cron.presetDaily3'), '0 3 * * *'],
    [t('cron.presetWeekly'), '0 4 * * 0'],
    [t('cron.presetReboot'), '@reboot'],
  ]

  const load = async () => {
    setLoading(true)
    try {
      setData(await api('/api/cron'))
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load()
  }, [])

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      await api('/api/cron', { method: 'POST', json: form })
      toast.success(t('cron.saveJob'))
      setCreateOpen(false)
      setForm({ schedule: '0 3 * * *', command: '', comment: '', enabled: true })
      load()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleToggle = async (idx: number) => {
    try {
      await api(`/api/cron/${idx}/toggle`, { method: 'POST' })
      toast.success(t('common.save'))
      load()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleDelete = async (idx: number) => {
    if (!window.confirm(t('cron.confirmDelete'))) return
    try {
      await api(`/api/cron/${idx}`, { method: 'DELETE' })
      toast.success(t('common.delete'))
      load()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  return (
    <div className="space-y-5 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold m-0">{t('cron.title')}</h1>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>{t('cron.subtitle')}</p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={load} className="md-btn-icon" title={t('common.refresh')}>
            <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
          </button>
          <button onClick={() => setCreateOpen(true)} disabled={!data?.crontab_available} className="md-btn md-btn-filled md-btn-sm">
            <Plus className="w-4 h-4" />
            {t('cron.addJob')}
          </button>
        </div>
      </div>

      {!data?.available ? (
        <div className="md-card p-10 text-center">
          <Clock className="w-10 h-10 mx-auto mb-3 opacity-45" />
          <div className="font-semibold">{t('cron.unavailableTitle')}</div>
          <p className="text-xs max-w-md mx-auto mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>{data?.reason}</p>
        </div>
      ) : (
        <div className="space-y-5">
          <div className="md-card overflow-hidden">
            <div className="px-5 py-3.5 flex items-center justify-between" style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
              <h2 className="text-sm font-semibold m-0">{t('cron.userCrontab', { count: (data.crontab || []).length })}</h2>
            </div>
            {(data.crontab || []).length === 0 ? (
              <div className="p-8 text-center text-sm" style={{ color: 'var(--md-on-surface-muted)' }}>{t('cron.noJobs')}</div>
            ) : (
              <div className="divide-y" style={{ borderColor: 'var(--md-outline-variant)' }}>
                {(data.crontab || []).map((job: any) => (
                  <div key={job.id} className="px-5 py-3.5 flex flex-wrap items-center justify-between gap-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2 flex-wrap">
                        <code className="text-xs font-mono font-semibold px-2 py-0.5 rounded-lg" style={{ backgroundColor: 'var(--md-primary-container)', color: 'var(--md-on-primary-container)' }}>
                          {job.schedule}
                        </code>
                        <span className="text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>{describeCron(job.schedule)}</span>
                        <StatusBadge tone={job.enabled ? 'success' : 'neutral'} dot>{job.enabled ? t('common.active') : t('cron.paused')}</StatusBadge>
                      </div>
                      <div className="font-mono text-xs mt-1.5 break-all">{job.command}</div>
                      {job.comment && <div className="text-xs mt-0.5" style={{ color: 'var(--md-on-surface-muted)' }}>{job.comment}</div>}
                    </div>
                    <div className="flex items-center gap-1">
                      <button onClick={() => handleToggle(job.line_index)} className="md-btn-icon p-1.5" title={t('common.enable')}>
                        <Power className="w-4 h-4" />
                      </button>
                      <button onClick={() => handleDelete(job.line_index)} className="md-btn-icon p-1.5" style={{ color: 'var(--md-error)' }} title={t('common.delete')}>
                        <Trash2 className="w-4 h-4" />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          {(data.timers || []).length > 0 && (
            <div className="md-card overflow-hidden">
              <div className="px-5 py-3.5" style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                <h2 className="text-sm font-semibold m-0">{t('cron.timersTitle', { count: data.timers.length })}</h2>
              </div>
              <div className="divide-y" style={{ borderColor: 'var(--md-outline-variant)' }}>
                {data.timers.map((item: any, i: number) => (
                  <div key={i} className="px-5 py-3 flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div>
                      <span className="font-mono font-semibold">{item.unit}</span>
                      <span className="mx-2 opacity-40">→</span>
                      <span className="font-mono" style={{ color: 'var(--md-on-surface-muted)' }}>{item.activates}</span>
                    </div>
                    <span className="font-mono" style={{ color: 'var(--md-on-surface-variant)' }}>
                      {item.next ? `${item.next} (${item.left})` : item.summary}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      <Modal open={createOpen} onClose={() => setCreateOpen(false)} title={t('cron.modalTitle')} maxWidth="max-w-lg">
        <form onSubmit={handleAdd} className="space-y-4">
          <div>
            <label className="block text-xs font-medium mb-1">{t('cron.scheduleExpr')}</label>
            <input required value={form.schedule} onChange={(e) => setForm({ ...form, schedule: e.target.value })} className="md-input font-mono" placeholder="0 3 * * *" />
            <div className="text-xs mt-1" style={{ color: 'var(--md-primary)' }}>{describeCron(form.schedule)}</div>
            <div className="flex flex-wrap gap-1.5 mt-2">
              {presets.map(([label, expr]) => (
                <button
                  key={expr}
                  type="button"
                  onClick={() => setForm({ ...form, schedule: expr })}
                  className="text-[11px] px-2.5 py-1 rounded-full border-0 cursor-pointer"
                  style={{ backgroundColor: 'var(--md-surface-container)', color: 'var(--md-on-surface-variant)' }}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('cron.command')}</label>
            <input required value={form.command} onChange={(e) => setForm({ ...form, command: e.target.value })} className="md-input font-mono" placeholder="/usr/local/bin/backup.sh" />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('cron.comment')}</label>
            <input value={form.comment} onChange={(e) => setForm({ ...form, comment: e.target.value })} className="md-input" />
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setCreateOpen(false)} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
            <button type="submit" className="md-btn md-btn-filled">{t('cron.saveJob')}</button>
          </div>
        </form>
      </Modal>
    </div>
  )
}

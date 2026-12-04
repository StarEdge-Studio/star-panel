import React, { useEffect, useRef, useState } from 'react'
import {
  Container,
  Play,
  Square,
  RotateCw,
  Trash2,
  Terminal,
  ScrollText,
  Info,
  Plus,
  Download,
  RefreshCw,
  Layers,
  HardDrive,
  Network,
  Box,
} from 'lucide-react'
import { api, buildWsUrl } from '../lib/api'
import { formatBytes } from '../lib/format'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { StatusBadge } from '../components/StatusBadge'
import { Modal, SideDrawer } from '../components/Modal'
import { CodeEditor } from '../components/CodeEditor'

export function ContainersPage({
  onExecContainer,
}: {
  onExecContainer: (runtime: string, containerId: string, name: string) => void
}) {
  const toast = useToast()
  const { t } = useI18n()
  const [tab, setTab] = useState<'containers' | 'stacks' | 'images' | 'resources'>('containers')
  const [runtimeFilter, setRuntimeFilter] = useState<'all' | 'docker' | 'podman'>('all')
  const [runtimes, setRuntimes] = useState<any[]>([])
  const [containers, setContainers] = useState<any[]>([])
  const [images, setImages] = useState<any[]>([])
  const [stacks, setStacks] = useState<any[]>([])
  const [resources, setResources] = useState<{ networks: any[]; volumes: any[] }>({ networks: [], volumes: [] })
  const [search, setSearch] = useState('')
  const [loading, setLoading] = useState(true)

  const [inspectTarget, setInspectTarget] = useState<{ title: string; json: string } | null>(null)
  const [logsTarget, setLogsTarget] = useState<{ runtime: string; id: string; name: string } | null>(null)
  const [logsText, setLogsText] = useState('')
  const [logsFollow, setLogsFollow] = useState(true)
  const logsWsRef = useRef<WebSocket | null>(null)

  const [createOpen, setCreateOpen] = useState(false)
  const [createForm, setCreateForm] = useState({
    runtime: 'docker',
    name: '',
    image: '',
    portsText: '',
    envText: '',
    volumesText: '',
    restart_policy: 'unless-stopped',
    network: '',
    command: '',
  })
  const [pullOpen, setPullOpen] = useState(false)
  const [pullForm, setPullForm] = useState({ runtime: 'docker', image: '' })
  const [busy, setBusy] = useState(false)

  const loadData = async () => {
    setLoading(true)
    try {
      const cData = await api(`/api/containers?runtime=${runtimeFilter}`)
      setRuntimes(cData.runtimes || [])
      setContainers(cData.containers || [])

      const avail = (cData.runtimes || []).find((r: any) => r.available)
      if (avail) {
        setCreateForm((prev) => ({ ...prev, runtime: avail.name }))
        setPullForm((prev) => ({ ...prev, runtime: avail.name }))
      }

      if (tab === 'images') {
        const iData = await api(`/api/containers/images?runtime=${runtimeFilter}`)
        setImages(iData.images || [])
      } else if (tab === 'stacks') {
        const sData = await api('/api/containers/stacks')
        setStacks(sData.stacks || [])
      } else if (tab === 'resources') {
        const rData = await api(`/api/containers/resources?runtime=${runtimeFilter}`)
        setResources({ networks: rData.networks || [], volumes: rData.volumes || [] })
      }
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    loadData()
  }, [runtimeFilter, tab])

  useEffect(() => {
    logsWsRef.current?.close()
    if (!logsTarget) return
    setLogsText('')

    if (!logsFollow) {
      api(`/api/containers/${logsTarget.id}/logs?runtime=${logsTarget.runtime}&tail=300`)
        .then((res) => setLogsText(res.logs || ''))
        .catch((err) => setLogsText(`Error: ${err.message}`))
      return
    }

    const ws = new WebSocket(buildWsUrl(`/api/containers/ws/logs/${logsTarget.runtime}/${logsTarget.id}`, { tail: 150 }))
    logsWsRef.current = ws
    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data)
        if (msg.type === 'log') setLogsText((prev) => (prev + msg.line).slice(-120000))
        if (msg.type === 'error') setLogsText((prev) => prev + `\n[Error] ${msg.message}`)
      } catch {
        // ignore
      }
    }
    return () => ws.close()
  }, [logsTarget, logsFollow])

  const runAction = async (runtime: string, id: string, action: string, force = false) => {
    if (action === 'remove' && !window.confirm(t('cnt.confirmRemove', { id }))) return
    try {
      await api(`/api/containers/${id}/action`, { method: 'POST', json: { runtime, action, force } })
      toast.success(`${action} OK`)
      loadData()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const openInspect = async (runtime: string, id: string, name: string) => {
    try {
      const data = await api(`/api/containers/${id}/inspect?runtime=${runtime}`)
      setInspectTarget({ title: `${name} (${runtime})`, json: JSON.stringify(data.inspect, null, 2) })
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await api('/api/containers/create', {
        method: 'POST',
        json: {
          runtime: createForm.runtime,
          name: createForm.name,
          image: createForm.image,
          ports: createForm.portsText.split('\n').map((s) => s.trim()).filter(Boolean),
          env: createForm.envText.split('\n').map((s) => s.trim()).filter(Boolean),
          volumes: createForm.volumesText.split('\n').map((s) => s.trim()).filter(Boolean),
          restart_policy: createForm.restart_policy,
          network: createForm.network,
          command: createForm.command,
        },
      })
      toast.success(createForm.name || createForm.image)
      setCreateOpen(false)
      loadData()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusy(false)
    }
  }

  const handlePull = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await api('/api/containers/images/pull', { method: 'POST', json: pullForm })
      toast.success(pullForm.image)
      setPullOpen(false)
      loadData()
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setBusy(false)
    }
  }

  const handleRemoveImage = async (runtime: string, imageId: string) => {
    if (!window.confirm(t('cnt.confirmRemoveImage', { id: imageId }))) return
    try {
      await api('/api/containers/images/remove', { method: 'POST', json: { runtime, image_id: imageId, force: false } })
      toast.success(t('common.delete'))
      loadData()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const filteredContainers = containers.filter((c) => {
    if (!search.trim()) return true
    const q = search.trim().toLowerCase()
    return c.name.toLowerCase().includes(q) || c.image.toLowerCase().includes(q) || c.id.toLowerCase().includes(q) || (c.compose_project || '').toLowerCase().includes(q)
  })

  return (
    <div className="space-y-5 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-2xl font-semibold m-0">{t('cnt.title')}</h1>
            {runtimes.map((rt) => (
              <StatusBadge key={rt.name} tone={rt.available ? (rt.name === 'podman' ? 'purple' : 'primary') : 'neutral'} dot>
                {rt.name === 'docker' ? 'Docker' : 'Podman'}
                {rt.available ? ` ${rt.version || ''} (${rt.mode}${rt.rootless ? '·rootless' : ''})` : ` ${t('cnt.offline')}`}
              </StatusBadge>
            ))}
          </div>
          <p className="text-xs mt-1 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('cnt.subtitle')}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button onClick={() => setPullOpen(true)} className="md-btn md-btn-outlined md-btn-sm">
            <Download className="w-4 h-4" />
            {t('cnt.pullImage')}
          </button>
          <button onClick={() => setCreateOpen(true)} className="md-btn md-btn-filled md-btn-sm">
            <Plus className="w-4 h-4" />
            {t('cnt.runContainer')}
          </button>
          <button onClick={loadData} className="md-btn-icon" title={t('common.refresh')}>
            <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-1 p-1 rounded-full" style={{ backgroundColor: 'var(--md-surface-container)' }}>
          {(
            [
              ['containers', t('cnt.tabContainers'), <Box key="b" className="w-3.5 h-3.5" />],
              ['stacks', t('cnt.tabStacks'), <Layers key="l" className="w-3.5 h-3.5" />],
              ['images', t('cnt.tabImages'), <HardDrive key="h" className="w-3.5 h-3.5" />],
              ['resources', t('cnt.tabResources'), <Network key="n" className="w-3.5 h-3.5" />],
            ] as const
          ).map(([id, label, icon]) => (
            <button
              key={id}
              onClick={() => setTab(id)}
              className="flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-medium border-0 cursor-pointer transition-colors"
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

        <div className="flex items-center gap-2">
          <div className="flex items-center gap-1 p-1 rounded-full" style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}>
            {(['all', 'docker', 'podman'] as const).map((rt) => (
              <button
                key={rt}
                onClick={() => setRuntimeFilter(rt)}
                className="px-3 py-1 rounded-full text-xs font-medium border-0 cursor-pointer capitalize"
                style={{
                  backgroundColor: runtimeFilter === rt ? 'var(--md-nav-active-bg)' : 'transparent',
                  color: runtimeFilter === rt ? 'var(--md-nav-active-fg)' : 'var(--md-on-surface-variant)',
                }}
              >
                {rt === 'all' ? t('common.all') : rt}
              </button>
            ))}
          </div>
          {tab === 'containers' && (
            <input value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('cnt.filterPlaceholder')} className="md-input py-1.5 text-xs w-44" />
          )}
        </div>
      </div>

      {tab === 'containers' && (
        <div className="md-card overflow-hidden">
          {filteredContainers.length === 0 ? (
            <div className="p-12 text-center">
              <Container className="w-10 h-10 mx-auto mb-3 opacity-45" />
              <div className="font-semibold text-base">{t('cnt.emptyTitle')}</div>
              <p className="text-xs max-w-md mx-auto mt-1" style={{ color: 'var(--md-on-surface-muted)' }}>{t('cnt.emptyDesc')}</p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse text-sm">
                <thead>
                  <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                    <th className="py-3 px-4 font-medium">{t('cnt.colContainer')}</th>
                    <th className="py-3 px-3 font-medium">{t('cnt.colRuntime')}</th>
                    <th className="py-3 px-3 font-medium">{t('cnt.colState')}</th>
                    <th className="py-3 px-3 font-medium hidden md:table-cell">{t('cnt.colImage')}</th>
                    <th className="py-3 px-3 font-medium hidden lg:table-cell">{t('cnt.colPorts')}</th>
                    <th className="py-3 px-4 text-right font-medium">{t('common.actions')}</th>
                  </tr>
                </thead>
                <tbody>
                  {filteredContainers.map((c) => {
                    const isRunning = c.state === 'running'
                    return (
                      <tr key={`${c.runtime}-${c.id}`} className="hover:bg-black/[0.02] dark:hover:bg-white/[0.03]" style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                        <td className="py-3 px-4">
                          <div className="font-semibold">{c.name}</div>
                          <div className="text-[11px] font-mono flex items-center gap-2" style={{ color: 'var(--md-on-surface-muted)' }}>
                            <span>{c.id}</span>
                            {c.compose_project && (
                              <span className="px-1.5 rounded" style={{ backgroundColor: 'var(--md-surface-container)' }}>
                                stack:{c.compose_project}
                              </span>
                            )}
                          </div>
                        </td>
                        <td className="py-3 px-3">
                          <StatusBadge tone={c.runtime === 'podman' ? 'purple' : 'primary'}>{c.runtime}</StatusBadge>
                        </td>
                        <td className="py-3 px-3">
                          <StatusBadge tone={isRunning ? 'success' : c.state === 'paused' ? 'warning' : 'neutral'} dot>{c.state}</StatusBadge>
                          <div className="text-[11px] mt-0.5 truncate max-w-44" style={{ color: 'var(--md-on-surface-muted)' }}>{c.status}</div>
                        </td>
                        <td className="py-3 px-3 font-mono text-xs hidden md:table-cell max-w-xs truncate" style={{ color: 'var(--md-on-surface-variant)' }}>{c.image}</td>
                        <td className="py-3 px-3 hidden lg:table-cell">
                          <div className="flex flex-wrap gap-1">
                            {(c.ports || []).slice(0, 3).map((p: any, i: number) => (
                              <span key={i} className="text-[11px] font-mono px-1.5 py-0.5 rounded" style={{ backgroundColor: 'var(--md-surface-container)', color: 'var(--md-on-surface-variant)' }}>
                                {p.host_port ? `${p.host_port}→${p.container_port}/${p.proto}` : `${p.container_port}/${p.proto}`}
                              </span>
                            ))}
                          </div>
                        </td>
                        <td className="py-3 px-4 text-right">
                          <div className="inline-flex items-center gap-0.5">
                            {isRunning ? (
                              <>
                                <button onClick={() => onExecContainer(c.runtime, c.id, c.name)} className="md-btn-icon p-1.5" style={{ color: 'var(--md-primary)' }} title={t('cnt.execShell')}>
                                  <Terminal className="w-4 h-4" />
                                </button>
                                <button onClick={() => runAction(c.runtime, c.id, 'restart')} className="md-btn-icon p-1.5" title={t('cnt.restart')}>
                                  <RotateCw className="w-4 h-4" />
                                </button>
                                <button onClick={() => runAction(c.runtime, c.id, 'stop')} className="md-btn-icon p-1.5" title={t('cnt.stop')}>
                                  <Square className="w-4 h-4" />
                                </button>
                              </>
                            ) : (
                              <button onClick={() => runAction(c.runtime, c.id, 'start')} className="md-btn-icon p-1.5" style={{ color: 'var(--md-success)' }} title={t('cnt.start')}>
                                <Play className="w-4 h-4" />
                              </button>
                            )}
                            <button onClick={() => setLogsTarget({ runtime: c.runtime, id: c.id, name: c.name })} className="md-btn-icon p-1.5" title={t('cnt.liveLogs')}>
                              <ScrollText className="w-4 h-4" />
                            </button>
                            <button onClick={() => openInspect(c.runtime, c.id, c.name)} className="md-btn-icon p-1.5" title={t('cnt.inspectJson')}>
                              <Info className="w-4 h-4" />
                            </button>
                            <button onClick={() => runAction(c.runtime, c.id, 'remove', true)} className="md-btn-icon p-1.5" style={{ color: 'var(--md-error)' }} title={t('cnt.remove')}>
                              <Trash2 className="w-4 h-4" />
                            </button>
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {tab === 'stacks' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {stacks.length === 0 ? (
            <div className="md-card p-10 text-center col-span-full text-sm" style={{ color: 'var(--md-on-surface-muted)' }}>{t('cnt.noStacks')}</div>
          ) : (
            stacks.map((st) => (
              <div key={`${st.runtime}-${st.name}`} className="md-card p-5 space-y-3">
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <Layers className="w-4 h-4" style={{ color: 'var(--md-primary)' }} />
                    <span className="font-semibold">{st.name}</span>
                    <StatusBadge tone={st.runtime === 'podman' ? 'purple' : 'primary'}>{st.runtime}</StatusBadge>
                  </div>
                  <StatusBadge tone={st.running === st.total ? 'success' : 'warning'}>
                    {t('cnt.runningFraction', { running: st.running, total: st.total })}
                  </StatusBadge>
                </div>
                <div className="space-y-1.5">
                  {st.containers.map((m: any) => (
                    <div key={m.id} className="flex items-center justify-between text-xs px-3 py-2 rounded-xl" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                      <span className="font-medium">{m.name}</span>
                      <span className="font-mono opacity-75">{m.image}</span>
                      <StatusBadge tone={m.state === 'running' ? 'success' : 'neutral'} dot>{m.state}</StatusBadge>
                    </div>
                  ))}
                </div>
              </div>
            ))
          )}
        </div>
      )}

      {tab === 'images' && (
        <div className="md-card overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-sm">
              <thead>
                <tr className="text-xs" style={{ backgroundColor: 'var(--md-surface-container-low)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                  <th className="py-3 px-4 font-medium">{t('cnt.repoTag')}</th>
                  <th className="py-3 px-3 font-medium">{t('cnt.colRuntime')}</th>
                  <th className="py-3 px-3 font-medium">{t('cnt.imageId')}</th>
                  <th className="py-3 px-3 font-medium">{t('cnt.size')}</th>
                  <th className="py-3 px-4 text-right font-medium">{t('common.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {images.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="py-12 text-center text-sm" style={{ color: 'var(--md-on-surface-muted)' }}>{t('cnt.noImages')}</td>
                  </tr>
                ) : (
                  images.map((img, idx) => (
                    <tr key={`${img.runtime}-${img.id}-${idx}`} style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                      <td className="py-3 px-4 font-mono text-xs font-medium">{(img.tags || []).join(', ')}</td>
                      <td className="py-3 px-3"><StatusBadge tone={img.runtime === 'podman' ? 'purple' : 'primary'}>{img.runtime}</StatusBadge></td>
                      <td className="py-3 px-3 font-mono text-xs" style={{ color: 'var(--md-on-surface-muted)' }}>{img.id}</td>
                      <td className="py-3 px-3 text-xs tabular-nums">{formatBytes(img.size)}</td>
                      <td className="py-3 px-4 text-right">
                        <button onClick={() => handleRemoveImage(img.runtime, img.id)} className="md-btn-icon p-1.5" style={{ color: 'var(--md-error)' }} title={t('cnt.remove')}>
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {tab === 'resources' && (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          <div className="md-card p-5">
            <h3 className="text-base font-semibold mt-0 mb-3">{t('cnt.networks', { count: resources.networks.length })}</h3>
            <div className="space-y-2">
              {resources.networks.map((n, i) => (
                <div key={i} className="flex items-center justify-between text-xs p-3 rounded-xl" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                  <div>
                    <div className="font-semibold">{n.name}</div>
                    <div className="font-mono opacity-70">{n.id} · driver: {n.driver}</div>
                  </div>
                  <StatusBadge tone={n.runtime === 'podman' ? 'purple' : 'primary'}>{n.runtime}</StatusBadge>
                </div>
              ))}
            </div>
          </div>
          <div className="md-card p-5">
            <h3 className="text-base font-semibold mt-0 mb-3">{t('cnt.volumes', { count: resources.volumes.length })}</h3>
            <div className="space-y-2">
              {resources.volumes.map((v, i) => (
                <div key={i} className="flex items-center justify-between text-xs p-3 rounded-xl gap-2" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                  <div className="min-w-0">
                    <div className="font-semibold truncate">{v.name}</div>
                    <div className="font-mono opacity-70 truncate">{v.mountpoint || v.driver}</div>
                  </div>
                  <StatusBadge tone={v.runtime === 'podman' ? 'purple' : 'primary'}>{v.runtime}</StatusBadge>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      <SideDrawer
        open={Boolean(logsTarget)}
        onClose={() => setLogsTarget(null)}
        title={t('cnt.logsTitle', { name: logsTarget?.name || '' })}
        subtitle={`${logsTarget?.runtime}:${logsTarget?.id}`}
        width="max-w-3xl"
      >
        <div className="flex items-center justify-between mb-3">
          <label className="flex items-center gap-2 text-xs cursor-pointer">
            <input type="checkbox" checked={logsFollow} onChange={(e) => setLogsFollow(e.target.checked)} />
            {t('cnt.followLogs')}
          </label>
          <button onClick={() => setLogsText('')} className="md-btn md-btn-outlined md-btn-sm py-1 text-xs">{t('common.clear')}</button>
        </div>
        <pre className="p-3 sm:p-4 rounded-2xl text-xs font-mono leading-relaxed overflow-auto h-[65dvh] sm:h-[72vh] m-0 whitespace-pre-wrap break-all" style={{ backgroundColor: '#131314', color: '#e8eaed' }}>
          {logsText || t('cnt.waitingLogs')}
        </pre>
      </SideDrawer>

      <SideDrawer open={Boolean(inspectTarget)} onClose={() => setInspectTarget(null)} title={`Inspect: ${inspectTarget?.title || ''}`} width="max-w-3xl">
        {inspectTarget && <CodeEditor value={inspectTarget.json} readOnly minHeight="78vh" label="inspect.json" />}
      </SideDrawer>

      <Modal open={createOpen} onClose={() => setCreateOpen(false)} title={t('cnt.runModalTitle')} subtitle={t('cnt.runModalSub')}>
        <form onSubmit={handleCreate} className="space-y-3.5">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium mb-1">{t('cnt.colRuntime')}</label>
              <select value={createForm.runtime} onChange={(e) => setCreateForm({ ...createForm, runtime: e.target.value })} className="md-select">
                <option value="docker">Docker</option>
                <option value="podman">Podman</option>
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium mb-1">{t('cnt.containerName')}</label>
              <input value={createForm.name} onChange={(e) => setCreateForm({ ...createForm, name: e.target.value })} className="md-input" placeholder="my-nginx" />
            </div>
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('cnt.colImage')}</label>
            <input required value={createForm.image} onChange={(e) => setCreateForm({ ...createForm, image: e.target.value })} className="md-input font-mono" placeholder="docker.io/library/nginx:alpine" />
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium mb-1">{t('cnt.portMappings')}</label>
              <textarea rows={2} value={createForm.portsText} onChange={(e) => setCreateForm({ ...createForm, portsText: e.target.value })} className="md-textarea font-mono" placeholder="8080:80" />
            </div>
            <div>
              <label className="block text-xs font-medium mb-1">{t('cnt.volumeMounts')}</label>
              <textarea rows={2} value={createForm.volumesText} onChange={(e) => setCreateForm({ ...createForm, volumesText: e.target.value })} className="md-textarea font-mono" placeholder="/srv/data:/data" />
            </div>
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('cnt.envVars')}</label>
            <textarea rows={2} value={createForm.envText} onChange={(e) => setCreateForm({ ...createForm, envText: e.target.value })} className="md-textarea font-mono" placeholder="TZ=Asia/Shanghai" />
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium mb-1">{t('cnt.restartPolicy')}</label>
              <select value={createForm.restart_policy} onChange={(e) => setCreateForm({ ...createForm, restart_policy: e.target.value })} className="md-select">
                <option value="unless-stopped">unless-stopped</option>
                <option value="always">always</option>
                <option value="on-failure">on-failure</option>
                <option value="no">no</option>
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium mb-1">{t('cnt.networkOpt')}</label>
              <input value={createForm.network} onChange={(e) => setCreateForm({ ...createForm, network: e.target.value })} className="md-input" placeholder="bridge" />
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={() => setCreateOpen(false)} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
            <button type="submit" disabled={busy} className="md-btn md-btn-filled">{busy ? t('cnt.starting') : t('cnt.runContainer')}</button>
          </div>
        </form>
      </Modal>

      <Modal open={pullOpen} onClose={() => setPullOpen(false)} title={t('cnt.pullModalTitle')} maxWidth="max-w-md">
        <form onSubmit={handlePull} className="space-y-3.5">
          <div>
            <label className="block text-xs font-medium mb-1">{t('cnt.colRuntime')}</label>
            <select value={pullForm.runtime} onChange={(e) => setPullForm({ ...pullForm, runtime: e.target.value })} className="md-select">
              <option value="docker">Docker</option>
              <option value="podman">Podman</option>
            </select>
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('cnt.imageRef')}</label>
            <input required value={pullForm.image} onChange={(e) => setPullForm({ ...pullForm, image: e.target.value })} className="md-input font-mono" placeholder="caddy:2-alpine" />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={() => setPullOpen(false)} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
            <button type="submit" disabled={busy} className="md-btn md-btn-filled">{busy ? t('cnt.pulling') : t('cnt.pullImage')}</button>
          </div>
        </form>
      </Modal>
    </div>
  )
}

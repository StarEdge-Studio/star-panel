import React, { useEffect, useState } from 'react'
import { Plus, X, Terminal as TermIcon, Play, Trash2, BookMarked, Minus, ShieldCheck } from 'lucide-react'
import { TerminalInstance, type TerminalLaunchTarget } from '../components/TerminalInstance'
import { api } from '../lib/api'
import { useAuth } from '../contexts/AuthContext'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { Modal, SideDrawer } from '../components/Modal'

let tabCounter = 1

export function TerminalPage({
  externalLaunch,
  onExternalLaunchConsumed,
}: {
  externalLaunch: Omit<TerminalLaunchTarget, 'id'> | null
  onExternalLaunchConsumed: () => void
}) {
  const { status } = useAuth()
  const toast = useToast()
  const { t } = useI18n()
  const [tabs, setTabs] = useState<TerminalLaunchTarget[]>(() => [
    { id: `term-${tabCounter++}`, title: t('term.hostShell') },
  ])
  const [activeId, setActiveId] = useState<string>(tabs[0].id)
  const [fontSize, setFontSize] = useState(13.5)
  const [isMobile, setIsMobile] = useState(() => typeof window !== 'undefined' && window.innerWidth < 1024)
  const [showSnippets, setShowSnippets] = useState(() => typeof window === 'undefined' || window.innerWidth >= 1024)
  const [snippets, setSnippets] = useState<any[]>([])
  const [pendingCmd, setPendingCmd] = useState<{ id: number; text: string } | null>(null)
  const [newSnippetOpen, setNewSnippetOpen] = useState(false)
  const [snippetForm, setSnippetForm] = useState({ name: '', command: '', category: 'General', description: '' })

  useEffect(() => {
    const mq = window.matchMedia('(max-width: 1023px)')
    const onChange = (e: MediaQueryListEvent) => setIsMobile(e.matches)
    setIsMobile(mq.matches)
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])

  const loadSnippets = async () => {
    try {
      const data = await api('/api/terminal/snippets')
      setSnippets(data.snippets || [])
    } catch {
      // ignore
    }
  }

  useEffect(() => {
    loadSnippets()
  }, [])

  useEffect(() => {
    if (!externalLaunch) return
    const newTab: TerminalLaunchTarget = { ...externalLaunch, id: `term-${tabCounter++}` }
    setTabs((prev) => [...prev, newTab])
    setActiveId(newTab.id)
    onExternalLaunchConsumed()
  }, [externalLaunch, onExternalLaunchConsumed])

  const addHostTab = (useSudo = false) => {
    const item: TerminalLaunchTarget = {
      id: `term-${tabCounter++}`,
      title: useSudo ? `root (sudo) #${tabCounter - 1}` : `${t('term.hostShell')} #${tabCounter - 1}`,
      sudo: useSudo,
    }
    setTabs((prev) => [...prev, item])
    setActiveId(item.id)
  }

  const closeTab = (id: string) => {
    setTabs((prev) => {
      const next = prev.filter((item) => item.id !== id)
      if (next.length === 0) {
        const fresh = { id: `term-${tabCounter++}`, title: t('term.hostShell') }
        setActiveId(fresh.id)
        return [fresh]
      }
      if (activeId === id) setActiveId(next[next.length - 1].id)
      return next
    })
  }

  const createSnippet = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!snippetForm.name.trim() || !snippetForm.command.trim()) return
    try {
      await api('/api/terminal/snippets', { method: 'POST', json: snippetForm })
      toast.success(t('term.saveSnippet'))
      setSnippetForm({ name: '', command: '', category: 'General', description: '' })
      setNewSnippetOpen(false)
      loadSnippets()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const deleteSnippet = async (id: number) => {
    try {
      await api(`/api/terminal/snippets/${id}`, { method: 'DELETE' })
      loadSnippets()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  return (
    <div className="flex flex-col h-full gap-3 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold m-0">{t('term.title')}</h1>
          <p className="text-xs mt-0.5 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('term.subtitle')}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center rounded-full px-1" style={{ backgroundColor: 'var(--md-surface-container)' }}>
            <button onClick={() => setFontSize((f) => Math.max(10, f - 1))} className="md-btn-icon p-1.5">
              <Minus className="w-3.5 h-3.5" />
            </button>
            <span className="text-xs font-mono px-1.5 tabular-nums">{fontSize}px</span>
            <button onClick={() => setFontSize((f) => Math.min(22, f + 1))} className="md-btn-icon p-1.5">
              <Plus className="w-3.5 h-3.5" />
            </button>
          </div>
          <button onClick={() => setShowSnippets((v) => !v)} className={`md-btn md-btn-sm ${showSnippets ? 'md-btn-tonal' : 'md-btn-outlined'}`}>
            <BookMarked className="w-4 h-4" />
            {t('term.snippets')}
          </button>
          {status?.sudo?.active && !status.sudo.is_root && (
            <button
              onClick={() => addHostTab(true)}
              className="md-btn md-btn-sm"
              style={{ backgroundColor: 'var(--md-warning-bg)', color: 'var(--md-warning)' }}
            >
              <ShieldCheck className="w-4 h-4" />
              {t('sudo.rootShellBtn')}
            </button>
          )}
          <button onClick={() => addHostTab(false)} className="md-btn md-btn-filled md-btn-sm">
            <Plus className="w-4 h-4" />
            {t('term.newTab')}
          </button>
        </div>
      </div>

      <div className="flex-1 min-h-[360px] sm:min-h-[480px] flex gap-3 overflow-hidden">
        <div className="flex-1 min-w-0 rounded-2xl overflow-hidden flex flex-col" style={{ border: '1px solid var(--md-outline-variant)', backgroundColor: '#131314' }}>
          <div className="flex items-center gap-1 px-2.5 pt-2 pb-1.5 overflow-x-auto" style={{ backgroundColor: '#1e1f20', borderBottom: '1px solid #2d2f31' }}>
            {tabs.map((item) => {
              const isActive = item.id === activeId
              return (
                <div
                  key={item.id}
                  onClick={() => setActiveId(item.id)}
                  className="flex items-center gap-2 px-3 py-1.5 rounded-full text-xs cursor-pointer transition-colors shrink-0"
                  style={{
                    backgroundColor: isActive ? '#004a77' : 'transparent',
                    color: isActive ? '#c2e7ff' : '#c4c7c5',
                  }}
                >
                  <TermIcon className="w-3.5 h-3.5" />
                  <span className="max-w-44 truncate font-medium">{item.title}</span>
                  <button
                    onClick={(e) => {
                      e.stopPropagation()
                      closeTab(item.id)
                    }}
                    className="p-0.5 rounded-full hover:bg-white/15 border-0 bg-transparent text-inherit cursor-pointer"
                  >
                    <X className="w-3 h-3" />
                  </button>
                </div>
              )
            })}
          </div>

          <div className="flex-1 min-h-0 relative">
            {tabs.map((item) => (
              <TerminalInstance
                key={item.id}
                target={item}
                active={item.id === activeId}
                fontSize={fontSize}
                pendingCommand={item.id === activeId ? pendingCmd : null}
                onCommandSent={() => setPendingCmd(null)}
              />
            ))}
          </div>
        </div>

        {showSnippets && (
          <div className="hidden lg:flex flex-col w-72 shrink-0 md-card p-4 overflow-hidden">
            <div className="flex items-center justify-between mb-3">
              <span className="font-semibold text-sm">{t('term.quickSnippets')}</span>
              <button onClick={() => setNewSnippetOpen(true)} className="md-btn md-btn-tonal md-btn-sm py-1 px-2.5 text-xs">
                <Plus className="w-3.5 h-3.5" />
                {t('term.add')}
              </button>
            </div>
            <div className="flex-1 overflow-y-auto space-y-2">
              {snippets.map((s) => (
                <div key={s.id} className="p-3 rounded-xl group transition-colors" style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}>
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-xs font-semibold truncate">{s.name}</div>
                      {s.description && <div className="text-[11px] truncate mt-0.5" style={{ color: 'var(--md-on-surface-muted)' }}>{s.description}</div>}
                    </div>
                    <div className="flex items-center gap-0.5 shrink-0">
                      <button onClick={() => setPendingCmd({ id: Date.now(), text: s.command })} className="md-btn-icon p-1" style={{ color: 'var(--md-primary)' }} title={t('term.runInActive')}>
                        <Play className="w-3.5 h-3.5" />
                      </button>
                      <button onClick={() => deleteSnippet(s.id)} className="md-btn-icon p-1 lg:opacity-0 lg:group-hover:opacity-100" style={{ color: 'var(--md-error)' }} title={t('common.delete')}>
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                  <code className="block mt-2 text-[11px] font-mono px-2 py-1 rounded-lg truncate" style={{ backgroundColor: 'var(--md-surface)', color: 'var(--md-on-surface-variant)' }}>
                    {s.command}
                  </code>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>

      {/* Mobile Snippets Drawer (strictly < 1024px so PC layout is untouched) */}
      <SideDrawer open={isMobile && showSnippets} onClose={() => setShowSnippets(false)} title={t('term.quickSnippets')} width="max-w-sm">
        <div className="space-y-3">
          <div className="flex justify-end">
            <button onClick={() => setNewSnippetOpen(true)} className="md-btn md-btn-tonal md-btn-sm py-1 px-2.5 text-xs">
              <Plus className="w-3.5 h-3.5" />
              {t('term.add')}
            </button>
          </div>
          <div className="space-y-2">
            {snippets.map((s) => (
              <div key={s.id} className="p-3 rounded-xl" style={{ backgroundColor: 'var(--md-surface-container-low)', border: '1px solid var(--md-outline-variant)' }}>
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="text-xs font-semibold truncate">{s.name}</div>
                    {s.description && <div className="text-[11px] truncate mt-0.5" style={{ color: 'var(--md-on-surface-muted)' }}>{s.description}</div>}
                  </div>
                  <div className="flex items-center gap-0.5 shrink-0">
                    <button
                      onClick={() => {
                        setPendingCmd({ id: Date.now(), text: s.command })
                        setShowSnippets(false)
                      }}
                      className="md-btn-icon p-1"
                      style={{ color: 'var(--md-primary)' }}
                      title={t('term.runInActive')}
                    >
                      <Play className="w-3.5 h-3.5" />
                    </button>
                    <button onClick={() => deleteSnippet(s.id)} className="md-btn-icon p-1" style={{ color: 'var(--md-error)' }} title={t('common.delete')}>
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
                <code className="block mt-2 text-[11px] font-mono px-2 py-1 rounded-lg truncate" style={{ backgroundColor: 'var(--md-surface)', color: 'var(--md-on-surface-variant)' }}>
                  {s.command}
                </code>
              </div>
            ))}
          </div>
        </div>
      </SideDrawer>

      <Modal open={newSnippetOpen} onClose={() => setNewSnippetOpen(false)} title={t('term.addModalTitle')} maxWidth="max-w-md">
        <form onSubmit={createSnippet} className="space-y-3.5">
          <div>
            <label className="block text-xs font-medium mb-1">{t('term.snippetName')}</label>
            <input required value={snippetForm.name} onChange={(e) => setSnippetForm({ ...snippetForm, name: e.target.value })} className="md-input" placeholder="重载 Caddy" />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('term.snippetCmd')}</label>
            <input required value={snippetForm.command} onChange={(e) => setSnippetForm({ ...snippetForm, command: e.target.value })} className="md-input font-mono" placeholder="sudo systemctl reload caddy" />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">{t('term.snippetDesc')}</label>
            <input value={snippetForm.description} onChange={(e) => setSnippetForm({ ...snippetForm, description: e.target.value })} className="md-input" />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={() => setNewSnippetOpen(false)} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
            <button type="submit" className="md-btn md-btn-filled">{t('term.saveSnippet')}</button>
          </div>
        </form>
      </Modal>
    </div>
  )
}

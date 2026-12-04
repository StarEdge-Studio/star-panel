import React, { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Search, ArrowRight } from 'lucide-react'
import { useI18n } from '../contexts/I18nContext'

export interface CommandItem {
  id: string
  label: string
  description: string
  category: string
  icon: React.ReactNode
  onSelect: () => void
}

export function CommandPalette({
  open,
  onClose,
  items,
}: {
  open: boolean
  onClose: () => void
  items: CommandItem[]
}) {
  const { t } = useI18n()
  const [query, setQuery] = useState('')
  const [selectedIdx, setSelectedIdx] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (open) {
      setQuery('')
      setSelectedIdx(0)
      requestAnimationFrame(() => inputRef.current?.focus())
    }
  }, [open])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return items
    return items.filter(
      (i) =>
        i.label.toLowerCase().includes(q) ||
        i.description.toLowerCase().includes(q) ||
        i.category.toLowerCase().includes(q)
    )
  }, [items, query])

  useEffect(() => {
    setSelectedIdx(0)
  }, [query])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose()
      } else if (e.key === 'ArrowDown') {
        e.preventDefault()
        setSelectedIdx((i) => Math.min(filtered.length - 1, i + 1))
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        setSelectedIdx((i) => Math.max(0, i - 1))
      } else if (e.key === 'Enter' && filtered[selectedIdx]) {
        e.preventDefault()
        filtered[selectedIdx].onSelect()
        onClose()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, filtered, selectedIdx, onClose])

  if (!open) return null

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-start justify-center pt-[8vh] sm:pt-[12vh] p-3 sm:p-4"
      style={{ backgroundColor: 'rgba(15, 23, 42, 0.42)', backdropFilter: 'blur(3px)' }}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        className="animate-fade-in w-full max-w-xl rounded-2xl sm:rounded-3xl overflow-hidden"
        style={{
          backgroundColor: 'var(--md-surface)',
          border: '1px solid var(--md-outline-variant)',
          boxShadow: 'var(--md-shadow-lg)',
        }}
      >
        <div
          className="flex items-center gap-3 px-4 sm:px-5 py-3 sm:py-3.5"
          style={{ borderBottom: '1px solid var(--md-outline-variant)' }}
        >
          <Search className="w-5 h-5 shrink-0" style={{ color: 'var(--md-on-surface-muted)' }} />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('layout.cmdPalettePlaceholder')}
            className="flex-1 min-w-0 bg-transparent border-0 outline-none text-base sm:text-sm"
            style={{ color: 'var(--md-on-surface)' }}
          />
          <kbd
            className="hidden sm:inline-block text-[11px] px-2 py-0.5 rounded-md font-mono"
            style={{ backgroundColor: 'var(--md-surface-container)', color: 'var(--md-on-surface-muted)' }}
          >
            ESC
          </kbd>
        </div>
        <div className="max-h-[65dvh] sm:max-h-80 overflow-y-auto p-2">
          {filtered.length === 0 ? (
            <div className="py-10 text-center text-sm" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('layout.cmdPaletteEmpty')}
            </div>
          ) : (
            filtered.map((item, idx) => (
              <button
                key={item.id}
                onMouseEnter={() => setSelectedIdx(idx)}
                onClick={() => {
                  item.onSelect()
                  onClose()
                }}
                className="w-full flex items-center gap-3 px-3.5 py-2.5 rounded-2xl text-left border-0 cursor-pointer transition-colors"
                style={{
                  backgroundColor: idx === selectedIdx ? 'var(--md-nav-active-bg)' : 'transparent',
                  color: idx === selectedIdx ? 'var(--md-nav-active-fg)' : 'var(--md-on-surface)',
                }}
              >
                <span className="shrink-0 opacity-85">{item.icon}</span>
                <div className="flex-1 min-w-0">
                  <div className="text-sm font-medium truncate">{item.label}</div>
                  <div className="text-xs opacity-70 truncate">{item.description}</div>
                </div>
                <span className="text-[11px] px-2 py-0.5 rounded-full opacity-75">{item.category}</span>
                <ArrowRight className="w-3.5 h-3.5 opacity-60 shrink-0" />
              </button>
            ))
          )}
        </div>
      </div>
    </div>,
    document.body
  )
}

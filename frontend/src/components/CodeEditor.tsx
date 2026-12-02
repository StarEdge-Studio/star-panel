import React, { useRef, useState } from 'react'
import { Copy, Check } from 'lucide-react'
import { useI18n } from '../contexts/I18nContext'

export function CodeEditor({
  value,
  onChange,
  onSave,
  readOnly = false,
  minHeight = '360px',
  placeholder = '',
  label,
}: {
  value: string
  onChange?: (val: string) => void
  onSave?: () => void
  readOnly?: boolean
  minHeight?: string
  placeholder?: string
  label?: string
}) {
  const [copied, setCopied] = useState(false)
  const { t, locale } = useI18n()
  const gutterRef = useRef<HTMLDivElement>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  const lines = value.split('\n')

  const handleScroll = () => {
    if (gutterRef.current && textareaRef.current) {
      gutterRef.current.scrollTop = textareaRef.current.scrollTop
    }
  }

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
      e.preventDefault()
      onSave?.()
      return
    }
    if (e.key === 'Tab' && !readOnly && onChange) {
      e.preventDefault()
      const el = e.currentTarget
      const start = el.selectionStart
      const end = el.selectionEnd
      const next = value.substring(0, start) + '  ' + value.substring(end)
      onChange(next)
      requestAnimationFrame(() => {
        el.selectionStart = el.selectionEnd = start + 2
      })
    }
  }

  const handleCopy = () => {
    navigator.clipboard.writeText(value)
    setCopied(true)
    setTimeout(() => setCopied(false), 1800)
  }

  return (
    <div
      className="rounded-2xl overflow-hidden flex flex-col"
      style={{
        border: '1px solid var(--md-outline-variant)',
        backgroundColor: 'var(--md-surface-dim)',
      }}
    >
      <div
        className="flex items-center justify-between px-3.5 py-2 text-xs"
        style={{
          borderBottom: '1px solid var(--md-outline-variant)',
          backgroundColor: 'var(--md-surface-container-low)',
          color: 'var(--md-on-surface-muted)',
        }}
      >
        <span className="font-mono truncate">{label || `${lines.length} lines`}</span>
        <div className="flex items-center gap-2">
          {!readOnly && onSave && <span className="hidden sm:inline">{locale === 'zh-CN' ? 'Ctrl+S 保存' : 'Ctrl+S to save'}</span>}
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer border-0 bg-transparent"
            style={{ color: 'var(--md-on-surface-variant)' }}
          >
            {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
            {copied ? t('common.copied') : t('common.copy')}
          </button>
        </div>
      </div>
      <div className="flex relative flex-1" style={{ minHeight }}>
        <div
          ref={gutterRef}
          className="select-none py-3 px-2.5 text-right font-mono text-xs leading-6 overflow-hidden shrink-0"
          style={{
            minWidth: '3rem',
            color: 'var(--md-on-surface-muted)',
            backgroundColor: 'var(--md-surface-container-low)',
            borderRight: '1px solid var(--md-outline-variant)',
          }}
        >
          {lines.map((_, idx) => (
            <div key={idx}>{idx + 1}</div>
          ))}
        </div>
        <textarea
          ref={textareaRef}
          value={value}
          readOnly={readOnly}
          onChange={(e) => onChange?.(e.target.value)}
          onScroll={handleScroll}
          onKeyDown={handleKeyDown}
          spellCheck={false}
          placeholder={placeholder}
          className="flex-1 py-3 px-4 font-mono text-xs leading-6 bg-transparent border-0 outline-none resize-none whitespace-pre overflow-auto"
          style={{ color: 'var(--md-on-surface)', minHeight }}
        />
      </div>
    </div>
  )
}

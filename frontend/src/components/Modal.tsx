import React, { useEffect } from 'react'
import { createPortal } from 'react-dom'
import { X } from 'lucide-react'

export function Modal({
  open,
  onClose,
  title,
  subtitle,
  children,
  footer,
  maxWidth = 'max-w-xl',
}: {
  open: boolean
  onClose: () => void
  title: string
  subtitle?: string
  children: React.ReactNode
  footer?: React.ReactNode
  maxWidth?: string
}) {
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null
  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-2.5 sm:p-4"
      style={{ backgroundColor: 'rgba(15, 23, 42, 0.48)', backdropFilter: 'blur(3px)' }}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        className={`animate-fade-in w-full ${maxWidth} max-h-[92dvh] sm:max-h-[88vh] flex flex-col rounded-2xl sm:rounded-3xl overflow-hidden`}
        style={{
          backgroundColor: 'var(--md-surface)',
          border: '1px solid var(--md-outline-variant)',
          boxShadow: 'var(--md-shadow-lg)',
        }}
      >
        <div
          className="flex items-start justify-between gap-3 sm:gap-4 px-4 py-3.5 sm:px-6 sm:py-4"
          style={{ borderBottom: '1px solid var(--md-outline-variant)' }}
        >
          <div className="min-w-0">
            <h2 className="text-base sm:text-lg font-semibold m-0 break-words" style={{ color: 'var(--md-on-surface)' }}>
              {title}
            </h2>
            {subtitle && (
              <p className="text-xs mt-1 mb-0 break-all" style={{ color: 'var(--md-on-surface-muted)' }}>
                {subtitle}
              </p>
            )}
          </div>
          <button onClick={onClose} className="md-btn-icon shrink-0" aria-label="Close">
            <X className="w-5 h-5" />
          </button>
        </div>
        <div className="px-4 py-4 sm:px-6 sm:py-5 overflow-y-auto flex-1">{children}</div>
        {footer && (
          <div
            className="flex flex-wrap items-center justify-end gap-2 sm:gap-2.5 px-4 py-3 sm:px-6 sm:py-3.5 shrink-0"
            style={{ borderTop: '1px solid var(--md-outline-variant)', backgroundColor: 'var(--md-surface-container-low)' }}
          >
            {footer}
          </div>
        )}
      </div>
    </div>,
    document.body
  )
}

export function SideDrawer({
  open,
  onClose,
  title,
  subtitle,
  children,
  width = 'max-w-2xl',
}: {
  open: boolean
  onClose: () => void
  title: string
  subtitle?: string
  children: React.ReactNode
  width?: string
}) {
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null
  return createPortal(
    <div
      className="fixed inset-0 z-50 flex justify-end"
      style={{ backgroundColor: 'rgba(15, 23, 42, 0.42)', backdropFilter: 'blur(2px)' }}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        className={`w-full ${width} h-full flex flex-col`}
        style={{
          backgroundColor: 'var(--md-surface)',
          borderLeft: '1px solid var(--md-outline-variant)',
          boxShadow: 'var(--md-shadow-lg)',
        }}
      >
        <div
          className="flex items-start justify-between gap-3 sm:gap-4 px-4 py-3.5 sm:px-6 sm:py-4"
          style={{ borderBottom: '1px solid var(--md-outline-variant)' }}
        >
          <div className="min-w-0">
            <h2 className="text-base font-semibold m-0 truncate" style={{ color: 'var(--md-on-surface)' }}>
              {title}
            </h2>
            {subtitle && (
              <p className="text-xs mt-0.5 mb-0 truncate font-mono" style={{ color: 'var(--md-on-surface-muted)' }}>
                {subtitle}
              </p>
            )}
          </div>
          <button onClick={onClose} className="md-btn-icon shrink-0" aria-label="Close drawer">
            <X className="w-5 h-5" />
          </button>
        </div>
        <div className="flex-1 overflow-y-auto p-4 sm:p-6">{children}</div>
      </div>
    </div>,
    document.body
  )
}

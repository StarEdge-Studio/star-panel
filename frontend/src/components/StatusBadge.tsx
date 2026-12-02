import React from 'react'

export type BadgeTone = 'success' | 'warning' | 'error' | 'primary' | 'purple' | 'neutral'

const TONE_STYLES: Record<BadgeTone, React.CSSProperties> = {
  success: { backgroundColor: 'var(--md-success-bg)', color: 'var(--md-success)' },
  warning: { backgroundColor: 'var(--md-warning-bg)', color: 'var(--md-warning)' },
  error: { backgroundColor: 'var(--md-error-bg)', color: 'var(--md-error)' },
  primary: { backgroundColor: 'var(--md-primary-container)', color: 'var(--md-on-primary-container)' },
  purple: { backgroundColor: 'var(--md-purple-bg)', color: 'var(--md-purple)' },
  neutral: { backgroundColor: 'var(--md-surface-container)', color: 'var(--md-on-surface-variant)' },
}

export function StatusBadge({
  tone = 'neutral',
  dot = false,
  children,
  className = '',
}: {
  tone?: BadgeTone
  dot?: boolean
  children: React.ReactNode
  className?: string
}) {
  return (
    <span
      className={`inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-medium whitespace-nowrap ${className}`}
      style={TONE_STYLES[tone]}
    >
      {dot && (
        <span
          className="w-1.5 h-1.5 rounded-full shrink-0"
          style={{ backgroundColor: 'currentColor' }}
        />
      )}
      {children}
    </span>
  )
}

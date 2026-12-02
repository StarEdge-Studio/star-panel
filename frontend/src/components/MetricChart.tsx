import { useId } from 'react'
import { useI18n } from '../contexts/I18nContext'

export interface SeriesConfig {
  label: string
  color: string
  values: number[]
}

export function MetricChart({
  series,
  maxValue,
  height = 170,
  unit = '%',
  formatValue,
}: {
  series: SeriesConfig[]
  maxValue?: number
  height?: number
  unit?: string
  formatValue?: (v: number) => string
}) {
  const uid = useId().replace(/:/g, '')
  const { t } = useI18n()
  const width = 560
  const padL = 8
  const padR = 8
  const padT = 12
  const padB = 12
  const plotW = width - padL - padR
  const plotH = height - padT - padB

  const maxLen = Math.max(2, ...series.map((s) => s.values.length))
  const computedMax = maxValue ?? Math.max(10, ...series.flatMap((s) => s.values)) * 1.15

  const buildPath = (vals: number[]) => {
    if (vals.length === 0) return { line: '', area: '' }
    const pts = vals.map((v, i) => {
      const x = padL + (vals.length === 1 ? plotW : (i / (maxLen - 1)) * plotW)
      const ratio = Math.min(1, Math.max(0, v / (computedMax || 1)))
      const y = padT + plotH - ratio * plotH
      return [x, y] as const
    })
    const line = pts.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
    const last = pts[pts.length - 1]
    const first = pts[0]
    const area = `${line} L${last[0].toFixed(1)},${(padT + plotH).toFixed(1)} L${first[0].toFixed(1)},${(padT + plotH).toFixed(1)} Z`
    return { line, area }
  }

  return (
    <div className="w-full">
      <div className="flex flex-wrap items-center justify-between gap-2 mb-2">
        <div className="flex items-center gap-4">
          {series.map((s) => {
            const latest = s.values.length ? s.values[s.values.length - 1] : 0
            return (
              <div key={s.label} className="flex items-center gap-1.5 text-xs">
                <span className="w-2.5 h-2.5 rounded-full" style={{ backgroundColor: s.color }} />
                <span style={{ color: 'var(--md-on-surface-variant)' }}>{s.label}</span>
                <span className="font-semibold tabular-nums" style={{ color: 'var(--md-on-surface)' }}>
                  {formatValue ? formatValue(latest) : `${latest.toFixed(1)}${unit}`}
                </span>
              </div>
            )
          })}
        </div>
        <span className="text-[11px] tabular-nums" style={{ color: 'var(--md-on-surface-muted)' }}>
          {t('dash.peak')} {formatValue ? formatValue(computedMax) : `${Math.round(computedMax)}${unit}`}
        </span>
      </div>

      <svg
        viewBox={`0 0 ${width} ${height}`}
        className="w-full overflow-visible"
        style={{ height }}
        preserveAspectRatio="none"
      >
        <defs>
          {series.map((s, idx) => (
            <linearGradient key={s.label} id={`grad-${uid}-${idx}`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor={s.color} stopOpacity="0.24" />
              <stop offset="100%" stopColor={s.color} stopOpacity="0.01" />
            </linearGradient>
          ))}
        </defs>

        {/* Subtle Google-style horizontal gridlines */}
        {[0, 0.25, 0.5, 0.75, 1].map((frac) => {
          const y = padT + frac * plotH
          return (
            <line
              key={frac}
              x1={padL}
              y1={y}
              x2={width - padR}
              y2={y}
              stroke="var(--md-outline-variant)"
              strokeWidth="1"
              strokeDasharray={frac === 1 ? undefined : '3 3'}
            />
          )
        })}

        {series.map((s, idx) => {
          const { line, area } = buildPath(s.values)
          if (!line) return null
          return (
            <g key={s.label}>
              <path d={area} fill={`url(#grad-${uid}-${idx})`} />
              <path
                d={line}
                fill="none"
                stroke={s.color}
                strokeWidth="2.2"
                strokeLinejoin="round"
                strokeLinecap="round"
              />
            </g>
          )
        })}
      </svg>
    </div>
  )
}

export function ProgressBar({
  percent,
  color = 'var(--md-primary)',
  height = 6,
}: {
  percent: number
  color?: string
  height?: number
}) {
  const clamped = Math.min(100, Math.max(0, percent || 0))
  const autoColor =
    clamped >= 90 ? 'var(--md-error)' : clamped >= 75 ? 'var(--md-warning)' : color
  return (
    <div
      className="w-full rounded-full overflow-hidden"
      style={{ height, backgroundColor: 'var(--md-surface-container-high)' }}
    >
      <div
        className="h-full rounded-full transition-all duration-300"
        style={{ width: `${clamped}%`, backgroundColor: autoColor }}
      />
    </div>
  )
}

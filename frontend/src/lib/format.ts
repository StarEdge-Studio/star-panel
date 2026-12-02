export function formatBytes(bytes: number | string | undefined | null, decimals = 1): string {
  if (bytes === undefined || bytes === null || bytes === '') return '0 B'
  if (typeof bytes === 'string') {
    const n = Number(bytes)
    if (Number.isNaN(n)) return bytes
    bytes = n
  }
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const k = 1024
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(k)), units.length - 1)
  return `${(bytes / Math.pow(k, i)).toFixed(i === 0 ? 0 : decimals)} ${units[i]}`
}

export function formatRate(bytesPerSec: number | undefined | null): string {
  return `${formatBytes(bytesPerSec || 0)}/s`
}

export function formatUptime(seconds: number | undefined | null): string {
  if (!seconds || seconds <= 0) return '0m'
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const mins = Math.floor((seconds % 3600) / 60)
  const parts: string[] = []
  if (days > 0) parts.push(`${days}d`)
  if (hours > 0) parts.push(`${hours}h`)
  parts.push(`${mins}m`)
  return parts.join(' ')
}

export function formatTimestamp(ts: number | string | undefined | null): string {
  if (!ts) return '—'
  if (typeof ts === 'string' && Number.isNaN(Number(ts))) {
    return ts.slice(0, 19).replace('T', ' ')
  }
  const num = Number(ts)
  const date = new Date(num > 1e12 ? num : num * 1000)
  if (Number.isNaN(date.getTime())) return String(ts)
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

export function describeCron(expr: string): string {
  const s = expr.trim()
  const presets: Record<string, string> = {
    '@reboot': 'At system startup',
    '@hourly': 'Every hour (minute 0)',
    '@daily': 'Every day at 00:00',
    '@midnight': 'Every day at 00:00',
    '@weekly': 'Every Sunday at 00:00',
    '@monthly': '1st of every month at 00:00',
    '@yearly': 'Jan 1st every year at 00:00',
    '* * * * *': 'Every minute',
    '*/5 * * * *': 'Every 5 minutes',
    '*/15 * * * *': 'Every 15 minutes',
    '0 * * * *': 'Every hour',
    '0 0 * * *': 'Daily at 00:00',
    '0 3 * * *': 'Daily at 03:00',
    '0 4 * * 0': 'Weekly on Sunday at 04:00',
  }
  if (presets[s]) return presets[s]
  const parts = s.split(/\s+/)
  if (parts.length !== 5) return s
  const [min, hr, dom, mon, dow] = parts
  if (min.startsWith('*/') && hr === '*' && dom === '*' && mon === '*' && dow === '*') {
    return `Every ${min.slice(2)} minutes`
  }
  if (/^\d+$/.test(min) && /^\d+$/.test(hr) && dom === '*' && mon === '*' && dow === '*') {
    return `Daily at ${hr.padStart(2, '0')}:${min.padStart(2, '0')}`
  }
  return `Schedule: ${s}`
}

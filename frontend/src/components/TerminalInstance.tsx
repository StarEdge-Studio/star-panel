import { useEffect, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebLinksAddon } from '@xterm/addon-web-links'
import { Unicode11Addon } from '@xterm/addon-unicode11'
import { WebglAddon } from '@xterm/addon-webgl'
import { buildWsUrl } from '../lib/api'
import { RotateCw } from 'lucide-react'
import { useI18n } from '../contexts/I18nContext'

const TERMINAL_FONT_FAMILY =
  "'MesloLGS NF', 'JetBrainsMono Nerd Font Mono', 'JetBrainsMono Nerd Font', 'FiraCode Nerd Font Mono', 'CaskaydiaCove Nerd Font Mono', 'Hack Nerd Font Mono', 'JetBrains Mono', 'Symbols Nerd Font Mono', ui-monospace, SFMono-Regular, Menlo, Consolas, monospace"

export interface TerminalLaunchTarget {
  id: string
  title: string
  cwd?: string
  runtime?: string
  container?: string
  shell?: string
  sudo?: boolean
}

export function TerminalInstance({
  target,
  active,
  fontSize = 13.5,
  pendingCommand,
  onCommandSent,
}: {
  target: TerminalLaunchTarget
  active: boolean
  fontSize?: number
  pendingCommand?: { id: number; text: string } | null
  onCommandSent?: () => void
}) {
  const { t } = useI18n()
  const containerRef = useRef<HTMLDivElement>(null)
  const termRef = useRef<Terminal | null>(null)
  const fitRef = useRef<FitAddon | null>(null)
  const wsRef = useRef<WebSocket | null>(null)
  const [status, setStatus] = useState<'connecting' | 'connected' | 'closed'>('connecting')
  const [reconnectSeq, setReconnectSeq] = useState(0)

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    let disposed = false

    const term = new Terminal({
      allowProposedApi: true,
      cursorBlink: true,
      fontSize,
      fontFamily: TERMINAL_FONT_FAMILY,
      lineHeight: 1.08,
      customGlyphs: true,
      rescaleOverlappingGlyphs: true,
      scrollback: 5000,
      theme: {
        background: '#131314',
        foreground: '#e8eaed',
        cursor: '#8ab4f8',
        selectionBackground: 'rgba(138, 180, 248, 0.28)',
        black: '#202124',
        red: '#f28b82',
        green: '#81c995',
        yellow: '#fdd663',
        blue: '#8ab4f8',
        magenta: '#d7aefb',
        cyan: '#78d9ec',
        white: '#e8eaed',
        brightBlack: '#5f6368',
        brightRed: '#f6aea9',
        brightGreen: '#a8dab5',
        brightYellow: '#fde293',
        brightBlue: '#aecbfa',
        brightMagenta: '#e9d2fd',
        brightCyan: '#a1e4f2',
        brightWhite: '#ffffff',
      },
    })

    const fit = new FitAddon()
    const unicode11 = new Unicode11Addon()
    term.loadAddon(fit)
    term.loadAddon(unicode11)
    term.unicode.activeVersion = '11'
    term.loadAddon(new WebLinksAddon())
    term.open(el)

    let webgl: WebglAddon | null = null
    try {
      webgl = new WebglAddon()
      webgl.onContextLoss(() => {
        webgl?.dispose()
        webgl = null
      })
      term.loadAddon(webgl)
    } catch {
      webgl = null
    }

    fit.fit()

    termRef.current = term
    fitRef.current = fit

    const wsUrl = buildWsUrl('/api/terminal/ws', {
      cwd: target.cwd,
      runtime: target.runtime,
      container: target.container,
      shell: target.shell,
      sudo: target.sudo ? '1' : undefined,
      cols: term.cols,
      rows: term.rows,
    })

    setStatus('connecting')
    const ws = new WebSocket(wsUrl)
    wsRef.current = ws

    // Eagerly load Nerd Font & monospace fonts, then rebuild texture atlas so Powerline / p10k icons render cleanly
    if (typeof document !== 'undefined' && 'fonts' in document) {
      const sampleIcons = '\uE0B0\uE0B2\uE0A0\uF303\uF07C\uF126'
      Promise.allSettled([
        document.fonts.load(`400 ${fontSize}px 'Symbols Nerd Font Mono'`, sampleIcons),
        document.fonts.load(`400 ${fontSize}px 'JetBrains Mono'`, 'Ag'),
        document.fonts.ready,
      ]).then(() => {
        if (disposed) return
        try {
          term.clearTextureAtlas()
          fit.fit()
          term.refresh(0, Math.max(0, term.rows - 1))
          if (ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
          }
        } catch {
          // ignore if terminal is hidden or disposed
        }
      })
    }

    ws.onopen = () => {
      setStatus('connected')
      ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
      term.focus()
    }

    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data)
        if (msg.type === 'output' && typeof msg.data === 'string') {
          term.write(msg.data)
        }
      } catch {
        term.write(String(evt.data))
      }
    }

    ws.onclose = () => {
      setStatus('closed')
      term.writeln('\r\n\x1b[90m[Session disconnected]\x1b[0m')
    }

    ws.onerror = () => {
      setStatus('closed')
    }

    const inputDisp = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'input', data }))
      }
    })

    const resizeObserver = new ResizeObserver(() => {
      try {
        fit.fit()
        if (ws.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
        }
      } catch {
        // ignore resize errors while hidden
      }
    })
    resizeObserver.observe(el)

    return () => {
      disposed = true
      resizeObserver.disconnect()
      inputDisp.dispose()
      ws.close()
      try {
        webgl?.dispose()
      } catch {
        // ignore
      }
      term.dispose()
      termRef.current = null
      fitRef.current = null
      wsRef.current = null
    }
  }, [target.id, target.cwd, target.runtime, target.container, target.shell, target.sudo, reconnectSeq])

  // Update fontSize live
  useEffect(() => {
    if (termRef.current && fitRef.current) {
      termRef.current.options.fontSize = fontSize
      termRef.current.clearTextureAtlas()
      fitRef.current.fit()
    }
  }, [fontSize])

  // Re-fit & focus when switching active tab
  useEffect(() => {
    if (active && fitRef.current && termRef.current) {
      requestAnimationFrame(() => {
        fitRef.current?.fit()
        termRef.current?.focus()
        const ws = wsRef.current
        if (ws && ws.readyState === WebSocket.OPEN && termRef.current) {
          ws.send(JSON.stringify({ type: 'resize', cols: termRef.current.cols, rows: termRef.current.rows }))
        }
      })
    }
  }, [active])

  // Send snippet command
  useEffect(() => {
    if (active && pendingCommand && wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
      wsRef.current.send(JSON.stringify({ type: 'input', data: pendingCommand.text + '\r' }))
      termRef.current?.focus()
      onCommandSent?.()
    }
  }, [active, pendingCommand, onCommandSent])

  return (
    <div
      className="relative w-full h-full flex flex-col"
      style={{ display: active ? 'flex' : 'none', backgroundColor: '#131314' }}
    >
      <span
        aria-hidden="true"
        style={{
          fontFamily: "'Symbols Nerd Font Mono'",
          position: 'absolute',
          opacity: 0,
          pointerEvents: 'none',
          width: 0,
          height: 0,
          overflow: 'hidden',
        }}
      >
        {'\uE0B0\uE0B2\uE0A0\uF303\uF07C'}
      </span>
      <div ref={containerRef} className="flex-1 w-full h-full p-2.5 overflow-hidden" />
      {status === 'closed' && (
        <div className="absolute top-3 right-3 z-10">
          <button
            onClick={() => setReconnectSeq((s) => s + 1)}
            className="md-btn md-btn-filled md-btn-sm"
          >
            <RotateCw className="w-3.5 h-3.5" />
            {t('term.reconnect')}
          </button>
        </div>
      )}
    </div>
  )
}

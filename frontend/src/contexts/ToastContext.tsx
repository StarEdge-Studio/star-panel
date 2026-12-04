import React, { createContext, useCallback, useContext, useState } from 'react'
import { createPortal } from 'react-dom'
import { CheckCircle2, AlertCircle, Info, X } from 'lucide-react'

type ToastKind = 'success' | 'error' | 'info'

interface ToastItem {
  id: number
  kind: ToastKind
  message: string
}

interface ToastContextValue {
  toast: (message: string, kind?: ToastKind) => void
  success: (message: string) => void
  error: (message: string) => void
  info: (message: string) => void
}

const ToastContext = createContext<ToastContextValue>({
  toast: () => {},
  success: () => {},
  error: () => {},
  info: () => {},
})

let nextId = 1

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])

  const dismiss = useCallback((id: number) => {
    setItems((prev) => prev.filter((t) => t.id !== id))
  }, [])

  const toast = useCallback((message: string, kind: ToastKind = 'info') => {
    const id = nextId++
    setItems((prev) => [...prev.slice(-3), { id, kind, message }])
    window.setTimeout(() => dismiss(id), 4200)
  }, [dismiss])

  const success = useCallback((m: string) => toast(m, 'success'), [toast])
  const error = useCallback((m: string) => toast(m, 'error'), [toast])
  const info = useCallback((m: string) => toast(m, 'info'), [toast])

  return (
    <ToastContext.Provider value={{ toast, success, error, info }}>
      {children}
      {/* Google Material 3 bottom-left snackbar container portaled above all modals/drawers */}
      {typeof document !== 'undefined' &&
        createPortal(
          <div
            className="fixed bottom-3 left-3 right-3 sm:right-auto sm:bottom-5 sm:left-5 z-[9999] flex flex-col gap-2 sm:max-w-md pointer-events-none"
            style={{ zIndex: 9999 }}
          >
            {items.map((item) => (
              <div
                key={item.id}
                className="pointer-events-auto animate-fade-in flex items-center gap-3 px-4 py-3 rounded-xl text-sm shadow-lg"
                style={{
                  backgroundColor: '#303134',
                  color: '#f1f3f4',
                  boxShadow: 'var(--md-shadow-lg)',
                }}
              >
                {item.kind === 'success' && <CheckCircle2 className="w-4 h-4 shrink-0 text-emerald-400" />}
                {item.kind === 'error' && <AlertCircle className="w-4 h-4 shrink-0 text-red-400" />}
                {item.kind === 'info' && <Info className="w-4 h-4 shrink-0 text-sky-400" />}
                <span className="flex-1 leading-snug">{item.message}</span>
                <button
                  onClick={() => dismiss(item.id)}
                  className="p-1 rounded-full hover:bg-white/10 text-gray-300 cursor-pointer border-0 bg-transparent"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
          </div>,
          document.body
        )}
    </ToastContext.Provider>
  )
}

export function useToast() {
  return useContext(ToastContext)
}

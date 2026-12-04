import React, { createContext, useCallback, useContext, useEffect, useState } from 'react'
import { api, setUnauthorizedHandler } from '../lib/api'

export interface UserProfile {
  username: string
  display_name: string
  email: string
  avatar_url: string
  auth_method: 'local' | 'oidc'
}

export interface SudoStatus {
  available: boolean
  is_root: boolean
  nopasswd: boolean
  user: string
  active: boolean
  mode: 'none' | 'root' | 'nopasswd' | 'password'
  elevated_at: number
}

export interface AuthStatus {
  authenticated: boolean
  setup_required: boolean
  panel_title: string
  version?: string
  auto_sudo_on_enter: boolean
  sudo: SudoStatus | null
  allow_local_login: boolean
  oidc: {
    enabled: boolean
    provider_name: string
    preset: string
    auto_redirect: boolean
    redirect_uri: string
  }
  user: UserProfile | null
}

export interface SudoEnableResult {
  ok: boolean
  active: boolean
  is_root?: boolean
  mode?: string
  needs_password?: boolean
  user?: string
}

interface AuthContextValue {
  status: AuthStatus | null
  loading: boolean
  refresh: () => Promise<void>
  logout: () => Promise<void>
  enableSudo: (password?: string) => Promise<SudoEnableResult>
  disableSudo: () => Promise<void>
}

const AuthContext = createContext<AuthContextValue>({
  status: null,
  loading: true,
  refresh: async () => {},
  logout: async () => {},
  enableSudo: async () => ({ ok: false, active: false }),
  disableSudo: async () => {},
})

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [status, setStatus] = useState<AuthStatus | null>(null)
  const [loading, setLoading] = useState(true)

  const refresh = useCallback(async () => {
    try {
      const data = await api<AuthStatus>('/api/auth/status')
      setStatus(data)
      if (data.panel_title) {
        document.title = data.panel_title
      }
    } catch {
      setStatus(null)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    setUnauthorizedHandler(() => {
      setStatus((prev) => (prev ? { ...prev, authenticated: false, user: null, sudo: null } : prev))
    })
  }, [refresh])

  const logout = useCallback(async () => {
    try {
      await api('/api/auth/logout', { method: 'POST' })
    } catch {
      // ignore
    }
    await refresh()
  }, [refresh])

  const enableSudo = useCallback(
    async (password?: string): Promise<SudoEnableResult> => {
      const res = await api<SudoEnableResult>('/api/auth/sudo/enable', {
        method: 'POST',
        json: { password: password ?? null },
      })
      if (res.active) {
        await refresh()
      }
      return res
    },
    [refresh]
  )

  const disableSudo = useCallback(async () => {
    await api('/api/auth/sudo/disable', { method: 'POST' })
    await refresh()
  }, [refresh])

  return (
    <AuthContext.Provider value={{ status, loading, refresh, logout, enableSudo, disableSudo }}>
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth() {
  return useContext(AuthContext)
}

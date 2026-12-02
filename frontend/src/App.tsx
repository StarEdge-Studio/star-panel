import { useCallback, useState } from 'react'
import { AuthProvider, useAuth } from './contexts/AuthContext'
import { ThemeProvider } from './contexts/ThemeContext'
import { ToastProvider } from './contexts/ToastContext'
import { I18nProvider, useI18n } from './contexts/I18nContext'
import { Layout, type NavPage } from './components/Layout'
import { LoginPage } from './pages/LoginPage'
import { DashboardPage } from './pages/DashboardPage'
import { FilesPage } from './pages/FilesPage'
import { TerminalPage } from './pages/TerminalPage'
import { WebsitesPage } from './pages/WebsitesPage'
import { ContainersPage } from './pages/ContainersPage'
import { SystemdPage } from './pages/SystemdPage'
import { PackagesPage } from './pages/PackagesPage'
import { ProcessesPage } from './pages/ProcessesPage'
import { CronPage } from './pages/CronPage'
import { NetworkPage } from './pages/NetworkPage'
import { LogsPage } from './pages/LogsPage'
import { SettingsPage } from './pages/SettingsPage'
import { ToolsPage } from './pages/ToolsPage'
import { BrandLogo } from './components/BrandLogo'
import type { TerminalLaunchTarget } from './components/TerminalInstance'

function AppContent() {
  const { status, loading } = useAuth()
  const { t } = useI18n()
  const [page, setPage] = useState<NavPage>('dashboard')
  const [termLaunch, setTermLaunch] = useState<Omit<TerminalLaunchTarget, 'id'> | null>(null)

  const openTerminalInDir = useCallback((cwd: string) => {
    const folder = cwd.split(/[\\/]/).filter(Boolean).pop() || cwd
    setTermLaunch({ title: `Shell: ${folder}`, cwd })
    setPage('terminal')
  }, [])

  const openContainerExec = useCallback((runtime: string, container: string, name: string) => {
    setTermLaunch({ title: `${runtime}:${name}`, runtime, container, shell: 'auto' })
    setPage('terminal')
  }, [])

  if (loading) {
    return (
      <div className="h-screen w-screen flex flex-col items-center justify-center gap-3" style={{ backgroundColor: 'var(--md-bg)' }}>
        <BrandLogo size={42} />
        <div className="text-sm font-medium" style={{ color: 'var(--md-on-surface-muted)' }}>
          {t('common.loading')}
        </div>
      </div>
    )
  }

  if (!status?.authenticated) {
    return <LoginPage />
  }

  return (
    <Layout page={page} onNavigate={setPage}>
      {page === 'dashboard' && <DashboardPage onNavigate={setPage} />}
      {page === 'files' && <FilesPage onOpenTerminalInDir={openTerminalInDir} />}
      {page === 'terminal' && (
        <TerminalPage
          externalLaunch={termLaunch}
          onExternalLaunchConsumed={() => setTermLaunch(null)}
        />
      )}
      {page === 'tools' && <ToolsPage />}
      {page === 'websites' && <WebsitesPage />}
      {page === 'containers' && <ContainersPage onExecContainer={openContainerExec} />}
      {page === 'systemd' && <SystemdPage />}
      {page === 'packages' && <PackagesPage />}
      {page === 'processes' && <ProcessesPage />}
      {page === 'cron' && <CronPage />}
      {page === 'network' && <NetworkPage />}
      {page === 'logs' && <LogsPage />}
      {page === 'settings' && <SettingsPage />}
    </Layout>
  )
}

export default function App() {
  return (
    <I18nProvider>
      <ThemeProvider>
        <ToastProvider>
          <AuthProvider>
            <AppContent />
          </AuthProvider>
        </ToastProvider>
      </ThemeProvider>
    </I18nProvider>
  )
}

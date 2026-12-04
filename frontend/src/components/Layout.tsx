import React, { useEffect, useRef, useState } from 'react'
import {
  LayoutDashboard,
  FolderOpen,
  Terminal,
  Globe,
  Container,
  Cog,
  Activity,
  Clock,
  Network,
  Package,
  ScrollText,
  Settings,
  Search,
  Sun,
  Moon,
  LogOut,
  Menu,
  X,
  Shield,
  ShieldCheck,
  Languages,
  KeyRound,
  Wrench,
} from 'lucide-react'
import { BrandLogo } from './BrandLogo'
import { useAuth } from '../contexts/AuthContext'
import { useTheme } from '../contexts/ThemeContext'
import { useI18n } from '../contexts/I18nContext'
import { useToast } from '../contexts/ToastContext'
import { CommandPalette, type CommandItem } from './CommandPalette'
import { StatusBadge } from './StatusBadge'
import { Modal } from './Modal'

export type NavPage =
  | 'dashboard'
  | 'files'
  | 'terminal'
  | 'tools'
  | 'websites'
  | 'containers'
  | 'systemd'
  | 'packages'
  | 'processes'
  | 'cron'
  | 'network'
  | 'logs'
  | 'settings'

interface NavGroupDef {
  labelKey: string
  items: { id: NavPage; labelKey: string; subKey: string; icon: React.ReactNode }[]
}

const NAV_GROUPS: NavGroupDef[] = [
  {
    labelKey: 'nav.group.overview',
    items: [
      { id: 'dashboard', labelKey: 'nav.dashboard', subKey: 'nav.dashboard.sub', icon: <LayoutDashboard className="w-[18px] h-[18px]" /> },
    ],
  },
  {
    labelKey: 'nav.group.infra',
    items: [
      { id: 'websites', labelKey: 'nav.websites', subKey: 'nav.websites.sub', icon: <Globe className="w-[18px] h-[18px]" /> },
      { id: 'containers', labelKey: 'nav.containers', subKey: 'nav.containers.sub', icon: <Container className="w-[18px] h-[18px]" /> },
      { id: 'systemd', labelKey: 'nav.systemd', subKey: 'nav.systemd.sub', icon: <Cog className="w-[18px] h-[18px]" /> },
      { id: 'packages', labelKey: 'nav.packages', subKey: 'nav.packages.sub', icon: <Package className="w-[18px] h-[18px]" /> },
    ],
  },
  {
    labelKey: 'nav.group.workspace',
    items: [
      { id: 'files', labelKey: 'nav.files', subKey: 'nav.files.sub', icon: <FolderOpen className="w-[18px] h-[18px]" /> },
      { id: 'terminal', labelKey: 'nav.terminal', subKey: 'nav.terminal.sub', icon: <Terminal className="w-[18px] h-[18px]" /> },
      { id: 'tools', labelKey: 'nav.tools', subKey: 'nav.tools.sub', icon: <Wrench className="w-[18px] h-[18px]" /> },
    ],
  },
  {
    labelKey: 'nav.group.ops',
    items: [
      { id: 'processes', labelKey: 'nav.processes', subKey: 'nav.processes.sub', icon: <Activity className="w-[18px] h-[18px]" /> },
      { id: 'cron', labelKey: 'nav.cron', subKey: 'nav.cron.sub', icon: <Clock className="w-[18px] h-[18px]" /> },
      { id: 'network', labelKey: 'nav.network', subKey: 'nav.network.sub', icon: <Network className="w-[18px] h-[18px]" /> },
      { id: 'logs', labelKey: 'nav.logs', subKey: 'nav.logs.sub', icon: <ScrollText className="w-[18px] h-[18px]" /> },
    ],
  },
  {
    labelKey: 'nav.group.system',
    items: [
      { id: 'settings', labelKey: 'nav.settings', subKey: 'nav.settings.sub', icon: <Settings className="w-[18px] h-[18px]" /> },
    ],
  },
]

export function Layout({
  page,
  onNavigate,
  children,
}: {
  page: NavPage
  onNavigate: (p: NavPage) => void
  children: React.ReactNode
}) {
  const { status, logout, enableSudo, disableSudo } = useAuth()
  const { resolved, toggle } = useTheme()
  const { locale, toggleLocale, t } = useI18n()
  const toast = useToast()

  const [sidebarCollapsed, setSidebarCollapsed] = useState(false)
  const [mobileOpen, setMobileOpen] = useState(false)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [userMenuOpen, setUserMenuOpen] = useState(false)

  // Sudo UI state
  const [sudoModalOpen, setSudoModalOpen] = useState(false)
  const [sudoPassword, setSudoPassword] = useState('')
  const [sudoBusy, setSudoBusy] = useState(false)
  const [sudoError, setSudoError] = useState('')
  const autoSudoAttemptedRef = useRef(false)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPaletteOpen((v) => !v)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  // Auto-enter sudo mode on panel entry when enabled in Settings
  useEffect(() => {
    if (autoSudoAttemptedRef.current) return
    if (!status?.authenticated || !status.auto_sudo_on_enter) return
    if (!status.sudo?.available || status.sudo.active) return

    autoSudoAttemptedRef.current = true
    enableSudo()
      .then((res) => {
        if (res.active) {
          toast.success(t('sudo.elevatedNopasswd'))
        } else if (res.needs_password) {
          setSudoPassword('')
          setSudoError('')
          setSudoModalOpen(true)
        }
      })
      .catch(() => {
        // Ignore auto-sudo errors silently so user is never blocked
      })
  }, [status, enableSudo, toast, t])

  const handleSudoButtonClick = async () => {
    autoSudoAttemptedRef.current = true
    const sudo = status?.sudo
    if (!sudo?.available) return
    if (sudo.is_root) {
      toast.info(t('sudo.rootTip'))
      return
    }
    if (sudo.active) {
      setSudoBusy(true)
      try {
        await disableSudo()
        toast.info(t('sudo.disabledToast'))
      } catch (err: any) {
        toast.error(err.message)
      } finally {
        setSudoBusy(false)
      }
      return
    }

    // Attempt passwordless sudo first
    setSudoBusy(true)
    try {
      const res = await enableSudo()
      if (res.active) {
        toast.success(t('sudo.elevatedNopasswd'))
      } else if (res.needs_password) {
        setSudoPassword('')
        setSudoError('')
        setSudoModalOpen(true)
      }
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSudoBusy(false)
    }
  }

  useEffect(() => {
    const onRequestSudo = () => {
      if (!status?.sudo?.active) {
        handleSudoButtonClick()
      }
    }
    window.addEventListener('star-panel:request-sudo', onRequestSudo)
    return () => window.removeEventListener('star-panel:request-sudo', onRequestSudo)
  }, [status])

  const handleSudoPasswordSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!sudoPassword) return
    setSudoBusy(true)
    setSudoError('')
    try {
      const res = await enableSudo(sudoPassword)
      if (res.active) {
        setSudoModalOpen(false)
        setSudoPassword('')
        toast.success(t('sudo.elevatedPassword'))
      }
    } catch (err: any) {
      setSudoError(err.message || 'sudo authentication failed')
    } finally {
      setSudoBusy(false)
    }
  }

  const commandItems: CommandItem[] = [
    ...NAV_GROUPS.flatMap((g) =>
      g.items.map((item) => ({
        id: `nav-${item.id}`,
        label: t(item.labelKey),
        description: t(item.subKey),
        category: t(g.labelKey),
        icon: item.icon,
        onSelect: () => onNavigate(item.id),
      }))
    ),
    {
      id: 'act-theme',
      label: t('layout.toggleThemeTitle'),
      description: t('layout.toggleThemeDesc'),
      category: t('layout.categoryAppearance'),
      icon: resolved === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />,
      onSelect: toggle,
    },
    {
      id: 'act-lang',
      label: t('common.language'),
      description: locale === 'zh-CN' ? 'Switch interface to English' : '切换界面为简体中文',
      category: t('layout.categoryAppearance'),
      icon: <Languages className="w-4 h-4" />,
      onSelect: toggleLocale,
    },
  ]

  const user = status?.user
  const sudo = status?.sudo
  const initials = (user?.display_name || user?.username || 'A').slice(0, 2).toUpperCase()
  const rawVersion = (status?.version || '').trim()
  const versionLabel = rawVersion ? (/^\d/.test(rawVersion) ? `v${rawVersion}` : rawVersion) : ''

  const renderNavContent = (onItemClick?: () => void, isMobileDrawer = false) => (
    <div className="flex flex-col h-full py-2 px-3 select-none overflow-hidden">
      <div className="flex-1 min-h-0 overflow-y-auto">
        {NAV_GROUPS.map((group) => (
          <div key={group.labelKey} className="mb-2">
            {(isMobileDrawer || !sidebarCollapsed) && (
              <div
                className="px-3.5 pb-1 text-[10.5px] font-semibold uppercase tracking-wider"
                style={{ color: 'var(--md-on-surface-muted)' }}
              >
                {t(group.labelKey)}
              </div>
            )}
            <div className="flex flex-col gap-0.5">
              {group.items.map((item) => (
                <button
                  key={item.id}
                  onClick={() => {
                    onNavigate(item.id)
                    onItemClick?.()
                  }}
                  title={!isMobileDrawer && sidebarCollapsed ? t(item.labelKey) : undefined}
                  className={`md-nav-item ${page === item.id ? 'active' : ''} ${!isMobileDrawer && sidebarCollapsed ? 'justify-center px-0' : ''}`}
                >
                  <span className="shrink-0">{item.icon}</span>
                  {(isMobileDrawer || !sidebarCollapsed) && <span className="truncate">{t(item.labelKey)}</span>}
                </button>
              ))}
            </div>
          </div>
        ))}
      </div>

      {/* Bottom-left version footer (and quick mobile utility controls in mobile drawer) */}
      {(versionLabel || isMobileDrawer) && (
        <div
          className={`mt-2 pt-2.5 pb-1 shrink-0 flex items-center ${!isMobileDrawer && sidebarCollapsed ? 'justify-center px-1' : 'justify-between gap-2 px-3'}`}
          style={{ borderTop: '1px solid var(--md-outline-variant)' }}
          title={versionLabel ? `${status?.panel_title || 'Star Panel'} ${versionLabel}` : undefined}
        >
          {versionLabel ? (
            <div className="flex items-center gap-1.5 min-w-0">
              {!isMobileDrawer && !sidebarCollapsed && (
                <span className="text-[11px] font-medium truncate" style={{ color: 'var(--md-on-surface-muted)' }}>
                  {status?.panel_title || 'Star Panel'}
                </span>
              )}
              <span
                className="text-[11px] font-mono px-2 py-0.5 rounded-full truncate max-w-full"
                style={{
                  backgroundColor: 'var(--md-surface-container)',
                  color: 'var(--md-on-surface-muted)',
                }}
              >
                {versionLabel}
              </span>
            </div>
          ) : (
            <span />
          )}

          {isMobileDrawer && (
            <div className="flex items-center gap-1 shrink-0">
              <button
                onClick={toggleLocale}
                className="md-btn-icon px-2 text-xs font-semibold"
                title={t('common.language')}
              >
                {locale === 'zh-CN' ? 'EN' : '中'}
              </button>
              <button
                onClick={toggle}
                className="md-btn-icon"
                title={resolved === 'dark' ? t('common.switchLight') : t('common.switchDark')}
              >
                {resolved === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )

  return (
    <div className="h-[100dvh] lg:h-screen w-screen flex flex-col overflow-hidden" style={{ backgroundColor: 'var(--md-bg)' }}>
      {/* Google Workspace / Cloud Top App Bar */}
      <header
        className="h-14 sm:h-16 shrink-0 flex items-center justify-between gap-2 sm:gap-3 px-2.5 sm:px-4 z-30"
        style={{ backgroundColor: 'var(--md-bg)' }}
      >
        <div className="flex items-center gap-1.5 sm:gap-2 min-w-0">
          <button
            onClick={() => {
              if (window.innerWidth < 1024) setMobileOpen((v) => !v)
              else setSidebarCollapsed((v) => !v)
            }}
            className="md-btn-icon shrink-0"
            aria-label={t('common.toggleNav')}
          >
            <Menu className="w-5 h-5" />
          </button>

          <button
            onClick={() => onNavigate('dashboard')}
            className="flex items-center gap-2 sm:gap-2.5 min-w-0 bg-transparent border-0 cursor-pointer px-1 sm:px-1.5 py-1 rounded-xl hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
          >
            <BrandLogo size={30} className="shrink-0" />
            <div className="text-left leading-tight min-w-0">
              <div className="font-display font-semibold text-[15px] sm:text-[16px] tracking-tight truncate" style={{ color: 'var(--md-on-surface)' }}>
                {status?.panel_title || 'Star Panel'}
              </div>
            </div>
          </button>
        </div>

        {/* Google Drive / Cloud Signature Pill Search Omnibox */}
        <button
          onClick={() => setPaletteOpen(true)}
          className="hidden md:flex items-center gap-3 flex-1 max-w-xl h-11 px-4 rounded-full border-0 cursor-pointer text-left transition-colors"
          style={{
            backgroundColor: 'var(--md-surface-container)',
            color: 'var(--md-on-surface-muted)',
          }}
        >
          <Search className="w-4 h-4 shrink-0" />
          <span className="flex-1 text-sm truncate">{t('layout.searchPlaceholder')}</span>
          <kbd
            className="text-[11px] font-mono px-2 py-0.5 rounded-md"
            style={{ backgroundColor: 'var(--md-surface)', color: 'var(--md-on-surface-muted)' }}
          >
            Ctrl K
          </kbd>
        </button>

        {/* Right Utility Actions */}
        <div className="flex items-center gap-1 sm:gap-1.5 shrink-0">
          {/* Sudo Elevation Button */}
          {sudo?.available && (
            <button
              onClick={handleSudoButtonClick}
              disabled={sudoBusy}
              title={sudo.is_root ? t('sudo.rootTip') : sudo.active ? t('sudo.activeTip') : t('sudo.inactiveTip')}
              className="md-btn md-btn-sm py-1.5 px-2.5 sm:px-3 text-xs font-mono"
              style={
                sudo.active
                  ? {
                      backgroundColor: 'var(--md-warning-bg)',
                      color: 'var(--md-warning)',
                      borderColor: 'color-mix(in srgb, var(--md-warning) 35%, transparent)',
                    }
                  : {
                      backgroundColor: 'var(--md-surface)',
                      color: 'var(--md-on-surface-variant)',
                      borderColor: 'var(--md-outline-variant)',
                    }
              }
            >
              {sudo.active ? <ShieldCheck className="w-3.5 h-3.5" /> : <Shield className="w-3.5 h-3.5" />}
              <span>{sudo.is_root ? 'root' : t('sudo.btn')}</span>
              {sudo.active && (
                <span className="w-1.5 h-1.5 rounded-full" style={{ backgroundColor: 'currentColor' }} />
              )}
            </button>
          )}

          <button
            onClick={() => setPaletteOpen(true)}
            className="md-btn-icon md:hidden"
            title={t('common.search')}
          >
            <Search className="w-5 h-5" />
          </button>

          <button
            onClick={() => onNavigate('terminal')}
            className="md-btn-icon hidden sm:inline-flex"
            title={t('nav.terminal')}
          >
            <Terminal className="w-5 h-5" />
          </button>

          <button
            onClick={toggleLocale}
            className="md-btn-icon hidden sm:inline-flex px-2.5 text-xs font-semibold"
            title={t('common.language')}
          >
            {locale === 'zh-CN' ? 'EN' : '中'}
          </button>

          <button
            onClick={toggle}
            className="md-btn-icon hidden sm:inline-flex"
            title={resolved === 'dark' ? t('common.switchLight') : t('common.switchDark')}
          >
            {resolved === 'dark' ? <Sun className="w-5 h-5" /> : <Moon className="w-5 h-5" />}
          </button>

          {/* User Avatar Dropdown */}
          <div className="relative ml-0.5">
            <button
              onClick={() => setUserMenuOpen((v) => !v)}
              className="flex items-center gap-2 pl-1 pr-2.5 py-1 rounded-full cursor-pointer border transition-colors"
              style={{
                backgroundColor: 'var(--md-surface)',
                borderColor: 'var(--md-outline-variant)',
                color: 'var(--md-on-surface)',
              }}
            >
              {user?.avatar_url ? (
                <img src={user.avatar_url} alt="" className="w-7 h-7 rounded-full object-cover" />
              ) : (
                <span
                  className="w-7 h-7 rounded-full flex items-center justify-center text-xs font-semibold"
                  style={{ backgroundColor: 'var(--md-primary)', color: 'var(--md-on-primary)' }}
                >
                  {initials}
                </span>
              )}
              <span className="hidden sm:inline text-xs font-medium max-w-28 truncate">
                {user?.display_name || user?.username}
              </span>
            </button>

            {userMenuOpen && (
              <>
                <div className="fixed inset-0 z-40" onClick={() => setUserMenuOpen(false)} />
                <div
                  className="animate-fade-in absolute right-0 mt-2 w-64 rounded-2xl p-2 z-50"
                  style={{
                    backgroundColor: 'var(--md-surface)',
                    border: '1px solid var(--md-outline-variant)',
                    boxShadow: 'var(--md-shadow-lg)',
                  }}
                >
                  <div className="px-3 py-2.5 mb-1 rounded-xl" style={{ backgroundColor: 'var(--md-surface-container-low)' }}>
                    <div className="text-sm font-semibold truncate">{user?.display_name || user?.username}</div>
                    <div className="text-xs truncate" style={{ color: 'var(--md-on-surface-muted)' }}>
                      {user?.email || `@${user?.username}`}
                    </div>
                    <div className="mt-1.5 flex items-center gap-1.5 flex-wrap">
                      <StatusBadge tone={user?.auth_method === 'oidc' ? 'primary' : 'neutral'}>
                        {user?.auth_method === 'oidc' ? t('layout.oidcSso') : t('layout.localAdmin')}
                      </StatusBadge>
                      {sudo?.active && (
                        <StatusBadge tone="warning">
                          {sudo.is_root ? 'root' : `sudo (${sudo.mode})`}
                        </StatusBadge>
                      )}
                    </div>
                  </div>
                  <button
                    onClick={() => {
                      setUserMenuOpen(false)
                      onNavigate('settings')
                    }}
                    className="md-nav-item text-sm"
                  >
                    <Settings className="w-4 h-4" />
                    {t('nav.settings')}
                  </button>
                  <button
                    onClick={() => {
                      setUserMenuOpen(false)
                      logout()
                    }}
                    className="md-nav-item text-sm"
                    style={{ color: 'var(--md-error)' }}
                  >
                    <LogOut className="w-4 h-4" />
                    {t('layout.signOut')}
                  </button>
                </div>
              </>
            )}
          </div>
        </div>
      </header>

      {/* Main Content Shell */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {/* Desktop Navigation Rail / Drawer */}
        <aside
          className="hidden lg:block shrink-0 transition-all duration-200 overflow-hidden"
          style={{ width: sidebarCollapsed ? 72 : 244 }}
        >
          {renderNavContent()}
        </aside>

        {/* Mobile Drawer */}
        {mobileOpen && (
          <div
            className="fixed inset-0 z-50 lg:hidden flex"
            style={{ backgroundColor: 'rgba(15, 23, 42, 0.45)' }}
            onClick={() => setMobileOpen(false)}
          >
            <div
              className="w-64 h-full flex flex-col"
              style={{ backgroundColor: 'var(--md-surface)' }}
              onClick={(e) => e.stopPropagation()}
            >
              <div className="h-16 flex items-center justify-between px-4" style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
                <div className="flex items-center gap-2">
                  <BrandLogo size={24} />
                  <span className="font-display font-semibold">{status?.panel_title || 'Star Panel'}</span>
                </div>
                <button onClick={() => setMobileOpen(false)} className="md-btn-icon">
                  <X className="w-5 h-5" />
                </button>
              </div>
              <div className="flex-1 min-h-0 overflow-hidden">{renderNavContent(() => setMobileOpen(false), true)}</div>
            </div>
          </div>
        )}

        {/* Rounded Google Workspace Inner Content Sheet */}
        <main
          className="flex-1 min-w-0 overflow-y-auto overflow-x-hidden lg:mr-3 lg:mb-3 lg:rounded-3xl"
          style={{
            backgroundColor: 'var(--md-surface)',
            border: '1px solid var(--md-outline-variant)',
          }}
        >
          <div className="max-w-[1440px] mx-auto px-3.5 py-4 sm:p-6 lg:p-7 min-h-full lg:h-full flex flex-col">
            <div className="flex-1 min-h-0">{children}</div>
            {versionLabel && (
              <div
                className="lg:hidden mt-4 pt-2 pb-1 text-[11px] font-mono select-none"
                style={{ color: 'var(--md-on-surface-muted)' }}
              >
                {status?.panel_title || 'Star Panel'} {versionLabel}
              </div>
            )}
          </div>
        </main>
      </div>

      {/* Sudo Password Elevation Dialog */}
      <Modal
        open={sudoModalOpen}
        onClose={() => setSudoModalOpen(false)}
        title={t('sudo.modalTitle')}
        subtitle={t('sudo.modalSub', { user: sudo?.user || 'current user' })}
        maxWidth="max-w-md"
      >
        <form onSubmit={handleSudoPasswordSubmit} className="space-y-4">
          {sudoError && (
            <div className="p-3 rounded-xl text-xs" style={{ backgroundColor: 'var(--md-error-bg)', color: 'var(--md-error)' }}>
              {sudoError}
            </div>
          )}
          <div>
            <label className="block text-xs font-medium mb-1.5">{t('sudo.passwordLabel')}</label>
            <input
              type="password"
              required
              autoFocus
              value={sudoPassword}
              onChange={(e) => setSudoPassword(e.target.value)}
              className="md-input"
              placeholder={t('sudo.passwordPlaceholder')}
            />
          </div>
          <p className="text-[11px] m-0 leading-relaxed" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('sudo.ramNote')}
          </p>
          <div className="flex justify-end gap-2 pt-1">
            <button type="button" onClick={() => setSudoModalOpen(false)} className="md-btn md-btn-outlined">
              {t('common.cancel')}
            </button>
            <button type="submit" disabled={sudoBusy} className="md-btn md-btn-filled">
              <KeyRound className="w-4 h-4" />
              {sudoBusy ? t('sudo.verifying') : t('sudo.confirm')}
            </button>
          </div>
        </form>
      </Modal>

      <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} items={commandItems} />
    </div>
  )
}

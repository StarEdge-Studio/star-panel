import React, { useEffect, useRef, useState } from 'react'
import {
  Folder,
  FileText,
  FileCode2,
  Image as ImageIcon,
  FileArchive,
  File,
  Upload,
  FolderPlus,
  FilePlus,
  RefreshCw,
  Search,
  ChevronRight,
  ArrowUp,
  Download,
  Trash2,
  Pencil,
  Terminal,
  Bookmark,
  Shield,
  Archive,
  Save,
  Eye,
  EyeOff,
  Star,
} from 'lucide-react'
import { api } from '../lib/api'
import { formatBytes, formatTimestamp } from '../lib/format'
import { useToast } from '../contexts/ToastContext'
import { useI18n } from '../contexts/I18nContext'
import { Modal } from '../components/Modal'
import { CodeEditor } from '../components/CodeEditor'

interface FileEntry {
  name: string
  path: string
  is_dir: boolean
  is_symlink: boolean
  size: number
  modified: number
  mode: string
  octal: string
  mime: string
  ext: string
  is_editable: boolean
  is_image: boolean
}

export function FilesPage({ onOpenTerminalInDir }: { onOpenTerminalInDir: (cwd: string) => void }) {
  const toast = useToast()
  const { t } = useI18n()
  const [currentPath, setCurrentPath] = useState<string>('')
  const [pathInput, setPathInput] = useState<string>('')
  const [parentPath, setParentPath] = useState<string | null>(null)
  const [breadcrumbs, setBreadcrumbs] = useState<{ name: string; path: string }[]>([])
  const [entries, setEntries] = useState<FileEntry[]>([])
  const [bookmarks, setBookmarks] = useState<any[]>([])
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [filter, setFilter] = useState('')
  const [showHidden, setShowHidden] = useState(true)
  const [loading, setLoading] = useState(false)
  const [dragging, setDragging] = useState(false)

  const [editorFile, setEditorFile] = useState<{ path: string; name: string; content: string } | null>(null)
  const [savingFile, setSavingFile] = useState(false)
  const [imagePreview, setImagePreview] = useState<FileEntry | null>(null)
  const [createModal, setCreateModal] = useState<{ open: boolean; isDir: boolean; name: string }>({ open: false, isDir: false, name: '' })
  const [renameTarget, setRenameTarget] = useState<{ path: string; name: string } | null>(null)
  const [chmodTarget, setChmodTarget] = useState<{ path: string; mode: string; recursive: boolean } | null>(null)
  const [searchResults, setSearchResults] = useState<FileEntry[] | null>(null)
  const [searching, setSearching] = useState(false)

  const fileInputRef = useRef<HTMLInputElement>(null)

  const loadDir = async (targetPath?: string) => {
    setLoading(true)
    setSearchResults(null)
    try {
      const qs = new URLSearchParams()
      if (targetPath) qs.set('path', targetPath)
      qs.set('show_hidden', String(showHidden))
      const data = await api(`/api/files/list?${qs.toString()}`)
      setCurrentPath(data.path)
      setPathInput(data.path)
      setParentPath(data.parent)
      setBreadcrumbs(data.breadcrumbs || [])
      setEntries(data.entries || [])
      setSelected(new Set())
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setLoading(false)
    }
  }

  const loadBookmarks = async () => {
    try {
      const data = await api('/api/files/bookmarks')
      setBookmarks(data.bookmarks || [])
    } catch {
      // ignore
    }
  }

  useEffect(() => {
    loadDir(currentPath || undefined)
  }, [showHidden])

  useEffect(() => {
    loadBookmarks()
  }, [])

  const openEntry = async (entry: FileEntry) => {
    if (entry.is_dir) {
      loadDir(entry.path)
      return
    }
    if (entry.is_image) {
      setImagePreview(entry)
      return
    }
    if (entry.is_editable || entry.size < 256 * 1024) {
      try {
        const data = await api(`/api/files/read?path=${encodeURIComponent(entry.path)}`)
        setEditorFile({ path: data.path, name: data.name, content: data.content })
      } catch (err: any) {
        toast.error(err.message)
      }
      return
    }
    window.open(`/api/files/download?path=${encodeURIComponent(entry.path)}`, '_blank')
  }

  const saveEditorFile = async () => {
    if (!editorFile) return
    setSavingFile(true)
    try {
      await api('/api/files/write', {
        method: 'POST',
        json: { path: editorFile.path, content: editorFile.content },
      })
      toast.success(`${t('common.save')}: ${editorFile.name}`)
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSavingFile(false)
    }
  }

  const handleUploadFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0 || !currentPath || currentPath === '__drives__') return
    const fd = new FormData()
    fd.append('dest_dir', currentPath)
    Array.from(fileList).forEach((f) => fd.append('files', f))
    try {
      const res = await fetch('/api/files/upload', { method: 'POST', body: fd, credentials: 'include' })
      if (!res.ok) throw new Error(await res.text())
      toast.success(`${t('files.upload')} (${fileList.length})`)
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!createModal.name.trim()) return
    try {
      await api('/api/files/create', {
        method: 'POST',
        json: { parent: currentPath, name: createModal.name.trim(), is_dir: createModal.isDir },
      })
      toast.success(`${t('common.create')}: ${createModal.name.trim()}`)
      setCreateModal({ open: false, isDir: false, name: '' })
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleRename = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!renameTarget) return
    try {
      await api('/api/files/rename', {
        method: 'POST',
        json: { path: renameTarget.path, new_name: renameTarget.name },
      })
      toast.success(t('files.rename'))
      setRenameTarget(null)
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleDelete = async (paths: string[]) => {
    if (paths.length === 0) return
    if (!window.confirm(t('files.confirmDelete', { count: paths.length }))) return
    try {
      await api('/api/files/delete', { method: 'POST', json: { paths } })
      toast.success(`${t('common.delete')} (${paths.length})`)
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleCompress = async () => {
    const paths = Array.from(selected)
    if (paths.length === 0) return
    const name = window.prompt(t('files.archivePrompt'), 'archive.zip')
    if (!name) return
    const fmt = name.endsWith('.tar.gz') || name.endsWith('.tgz') ? 'tar.gz' : 'zip'
    try {
      await api('/api/files/compress', { method: 'POST', json: { paths, archive_name: name, format: fmt } })
      toast.success(`${t('files.archive')}: ${name}`)
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleExtract = async (entry: FileEntry) => {
    try {
      await api('/api/files/extract', { method: 'POST', json: { path: entry.path } })
      toast.success(`${t('files.extractHere')}: ${entry.name}`)
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleChmod = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!chmodTarget) return
    try {
      await api('/api/files/chmod', { method: 'POST', json: chmodTarget })
      toast.success(`chmod ${chmodTarget.mode}`)
      setChmodTarget(null)
      loadDir(currentPath)
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const handleDeepSearch = async () => {
    if (!filter.trim() || !currentPath || currentPath === '__drives__') return
    setSearching(true)
    try {
      const data = await api(`/api/files/search?path=${encodeURIComponent(currentPath)}&q=${encodeURIComponent(filter.trim())}`)
      setSearchResults(data.results || [])
    } catch (err: any) {
      toast.error(err.message)
    } finally {
      setSearching(false)
    }
  }

  const pinCurrentDir = async () => {
    if (!currentPath || currentPath === '__drives__') return
    const name = currentPath.split(/[\\/]/).filter(Boolean).pop() || currentPath
    try {
      await api('/api/files/bookmarks', { method: 'POST', json: { name, path: currentPath } })
      toast.success(`${t('files.pinCurrent')}: ${name}`)
      loadBookmarks()
    } catch (err: any) {
      toast.error(err.message)
    }
  }

  const visibleEntries = searchResults ?? entries.filter((e) => !filter.trim() || e.name.toLowerCase().includes(filter.trim().toLowerCase()))

  const renderIcon = (e: FileEntry) => {
    if (e.is_dir) return <Folder className="w-5 h-5 shrink-0" style={{ color: '#1a73e8', fill: 'color-mix(in srgb, #1a73e8 22%, transparent)' }} />
    if (e.is_image) return <ImageIcon className="w-5 h-5 shrink-0" style={{ color: '#1e8e3e' }} />
    if (['.zip', '.gz', '.tar', '.tgz', '.xz', '.bz2'].includes(e.ext)) return <FileArchive className="w-5 h-5 shrink-0" style={{ color: '#e37400' }} />
    if (['.py', '.ts', '.tsx', '.js', '.json', '.yaml', '.yml', '.sh', '.caddy', '.service'].includes(e.ext)) return <FileCode2 className="w-5 h-5 shrink-0" style={{ color: '#9334e6' }} />
    if (e.is_editable) return <FileText className="w-5 h-5 shrink-0" style={{ color: 'var(--md-on-surface-variant)' }} />
    return <File className="w-5 h-5 shrink-0" style={{ color: 'var(--md-on-surface-muted)' }} />
  }

  return (
    <div
      className="flex flex-col h-full gap-4 animate-fade-in"
      onDragOver={(e) => {
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={(e) => {
        e.preventDefault()
        setDragging(false)
        handleUploadFiles(e.dataTransfer.files)
      }}
    >
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold m-0">{t('files.title')}</h1>
          <p className="text-xs mt-0.5 mb-0" style={{ color: 'var(--md-on-surface-muted)' }}>
            {t('files.subtitle')}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <input ref={fileInputRef} type="file" multiple className="hidden" onChange={(e) => handleUploadFiles(e.target.files)} />
          <button onClick={() => fileInputRef.current?.click()} disabled={currentPath === '__drives__'} className="md-btn md-btn-filled md-btn-sm">
            <Upload className="w-4 h-4" />
            {t('files.upload')}
          </button>
          <button onClick={() => setCreateModal({ open: true, isDir: true, name: '' })} disabled={currentPath === '__drives__'} className="md-btn md-btn-tonal md-btn-sm">
            <FolderPlus className="w-4 h-4" />
            {t('files.newFolder')}
          </button>
          <button onClick={() => setCreateModal({ open: true, isDir: false, name: '' })} disabled={currentPath === '__drives__'} className="md-btn md-btn-outlined md-btn-sm">
            <FilePlus className="w-4 h-4" />
            {t('files.newFile')}
          </button>
          <button
            onClick={() => currentPath && currentPath !== '__drives__' && onOpenTerminalInDir(currentPath)}
            disabled={!currentPath || currentPath === '__drives__'}
            className="md-btn md-btn-outlined md-btn-sm"
          >
            <Terminal className="w-4 h-4" />
            {t('files.terminalHere')}
          </button>
        </div>
      </div>

      {/* Main Split */}
      <div className="flex-1 min-h-0 flex gap-4">
        <div className="hidden md:flex flex-col w-52 shrink-0 md-card p-3 gap-1 overflow-y-auto">
          <div className="flex items-center justify-between px-2 py-1 mb-1">
            <span className="text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--md-on-surface-muted)' }}>
              {t('files.pinnedPaths')}
            </span>
            <button onClick={pinCurrentDir} className="md-btn-icon p-1" title={t('files.pinCurrent')}>
              <Star className="w-3.5 h-3.5" />
            </button>
          </div>
          {bookmarks.map((bm) => (
            <button
              key={bm.id}
              onClick={() => loadDir(bm.path)}
              className={`md-nav-item text-xs py-2 px-3 ${currentPath === bm.path ? 'active' : ''}`}
              title={bm.path}
            >
              <Bookmark className="w-3.5 h-3.5 shrink-0 opacity-75" />
              <span className="truncate">{bm.name}</span>
            </button>
          ))}
        </div>

        <div
          className="flex-1 min-w-0 md-card flex flex-col overflow-hidden relative"
          style={{
            borderColor: dragging ? 'var(--md-primary)' : undefined,
            borderWidth: dragging ? '2px' : '1px',
          }}
        >
          {/* Mobile Quick Bookmarks Strip (hidden on md+ PC) */}
          {bookmarks.length > 0 && (
            <div
              className="flex md:hidden items-center gap-1.5 px-3 py-2 overflow-x-auto"
              style={{ borderBottom: '1px solid var(--md-outline-variant)' }}
            >
              {bookmarks.map((bm) => (
                <button
                  key={bm.id}
                  onClick={() => loadDir(bm.path)}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-medium whitespace-nowrap border-0 cursor-pointer shrink-0"
                  style={{
                    backgroundColor: currentPath === bm.path ? 'var(--md-nav-active-bg)' : 'var(--md-surface-container)',
                    color: currentPath === bm.path ? 'var(--md-nav-active-fg)' : 'var(--md-on-surface-variant)',
                  }}
                >
                  <Bookmark className="w-3 h-3 shrink-0" />
                  <span>{bm.name}</span>
                </button>
              ))}
              <button onClick={pinCurrentDir} className="md-btn-icon p-1 shrink-0" title={t('files.pinCurrent')}>
                <Star className="w-3.5 h-3.5" />
              </button>
            </div>
          )}

          {/* Path & Filter Bar */}
          <div
            className="flex flex-wrap items-center gap-2 px-3 sm:px-4 py-2.5 sm:py-3"
            style={{ borderBottom: '1px solid var(--md-outline-variant)', backgroundColor: 'var(--md-surface-container-low)' }}
          >
            <button onClick={() => parentPath && loadDir(parentPath)} disabled={!parentPath} className="md-btn-icon shrink-0" title={t('files.parentDir')}>
              <ArrowUp className="w-4 h-4" />
            </button>

            <form
              onSubmit={(e) => {
                e.preventDefault()
                loadDir(pathInput)
              }}
              className="flex-1 min-w-0 sm:min-w-[200px]"
            >
              <input value={pathInput} onChange={(e) => setPathInput(e.target.value)} className="md-input py-1.5 text-xs font-mono" placeholder="/path/to/directory" />
            </form>

            <div className="flex items-center gap-1.5 w-full sm:w-auto">
              <div className="relative flex-1 sm:flex-none">
                <Search className="w-3.5 h-3.5 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" style={{ color: 'var(--md-on-surface-muted)' }} />
                <input
                  value={filter}
                  onChange={(e) => {
                    setFilter(e.target.value)
                    if (!e.target.value) setSearchResults(null)
                  }}
                  onKeyDown={(e) => e.key === 'Enter' && handleDeepSearch()}
                  placeholder={t('files.filterPlaceholder')}
                  className="md-input py-1.5 pl-9 pr-3 text-xs w-full sm:w-52"
                />
              </div>
              <button onClick={() => setShowHidden((v) => !v)} className="md-btn-icon shrink-0" title={showHidden ? t('files.hideDotfiles') : t('files.showDotfiles')}>
                {showHidden ? <Eye className="w-4 h-4" /> : <EyeOff className="w-4 h-4" />}
              </button>
              <button onClick={() => loadDir(currentPath)} className="md-btn-icon shrink-0" title={t('common.refresh')}>
                <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
              </button>
            </div>
          </div>

          {/* Breadcrumb Bar */}
          <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-2 text-xs" style={{ borderBottom: '1px solid var(--md-outline-variant)' }}>
            <div className="flex items-center gap-1 overflow-x-auto">
              {breadcrumbs.map((bc, idx) => (
                <React.Fragment key={bc.path}>
                  {idx > 0 && <ChevronRight className="w-3.5 h-3.5 shrink-0 opacity-45" />}
                  <button
                    onClick={() => loadDir(bc.path)}
                    className="px-2 py-0.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/10 border-0 bg-transparent cursor-pointer font-medium whitespace-nowrap"
                    style={{ color: idx === breadcrumbs.length - 1 ? 'var(--md-primary)' : 'var(--md-on-surface-variant)' }}
                  >
                    {bc.name}
                  </button>
                </React.Fragment>
              ))}
              {searchResults && (
                <span className="ml-2 px-2 py-0.5 rounded-full" style={{ backgroundColor: 'var(--md-primary-container)', color: 'var(--md-on-primary-container)' }}>
                  {t('files.searchResults', { count: searchResults.length })}
                </span>
              )}
            </div>

            {selected.size > 0 && (
              <div className="flex items-center gap-2">
                <span className="font-medium">{t('files.selectedCount', { count: selected.size })}</span>
                <button onClick={handleCompress} className="md-btn md-btn-outlined md-btn-sm py-1 text-xs">
                  <Archive className="w-3.5 h-3.5" />
                  {t('files.archive')}
                </button>
                <button onClick={() => handleDelete(Array.from(selected))} className="md-btn md-btn-danger md-btn-sm py-1 text-xs">
                  <Trash2 className="w-3.5 h-3.5" />
                  {t('common.delete')}
                </button>
              </div>
            )}
          </div>

          {/* Entries Table */}
          <div className="flex-1 overflow-auto">
            <table className="w-full text-left border-collapse text-sm">
              <thead>
                <tr className="text-xs sticky top-0 z-10" style={{ backgroundColor: 'var(--md-surface)', borderBottom: '1px solid var(--md-outline-variant)', color: 'var(--md-on-surface-muted)' }}>
                  <th className="py-2.5 pl-4 pr-2 w-8">
                    <input
                      type="checkbox"
                      checked={visibleEntries.length > 0 && selected.size === visibleEntries.length}
                      onChange={(e) => {
                        if (e.target.checked) setSelected(new Set(visibleEntries.map((x) => x.path)))
                        else setSelected(new Set())
                      }}
                    />
                  </th>
                  <th className="py-2.5 px-2 font-medium">{t('files.colName')}</th>
                  <th className="py-2.5 px-2 font-medium hidden sm:table-cell">{t('files.colSize')}</th>
                  <th className="py-2.5 px-2 font-medium hidden md:table-cell">{t('files.colPerm')}</th>
                  <th className="py-2.5 px-2 font-medium hidden lg:table-cell">{t('files.colModified')}</th>
                  <th className="py-2.5 pl-2 pr-4 text-right font-medium">{t('common.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {visibleEntries.length === 0 ? (
                  <tr>
                    <td colSpan={6} className="py-16 text-center text-sm" style={{ color: 'var(--md-on-surface-muted)' }}>
                      {searching ? t('files.searching') : t('files.emptyDir')}
                    </td>
                  </tr>
                ) : (
                  visibleEntries.map((entry) => {
                    const isChecked = selected.has(entry.path)
                    const isArchive = ['.zip', '.tar', '.gz', '.tgz', '.xz', '.bz2'].includes(entry.ext)
                    return (
                      <tr
                        key={entry.path}
                        className="group transition-colors hover:bg-black/[0.03] dark:hover:bg-white/[0.04]"
                        style={{
                          borderBottom: '1px solid var(--md-outline-variant)',
                          backgroundColor: isChecked ? 'color-mix(in srgb, var(--md-primary-container) 35%, transparent)' : undefined,
                        }}
                      >
                        <td className="py-2.5 pl-4 pr-2">
                          <input
                            type="checkbox"
                            checked={isChecked}
                            onChange={(e) => {
                              const next = new Set(selected)
                              if (e.target.checked) next.add(entry.path)
                              else next.delete(entry.path)
                              setSelected(next)
                            }}
                          />
                        </td>
                        <td className="py-2.5 px-2">
                          <button
                            onClick={() => openEntry(entry)}
                            className="flex items-center gap-2.5 bg-transparent border-0 p-0 cursor-pointer text-left max-w-md"
                            style={{ color: 'var(--md-on-surface)' }}
                          >
                            {renderIcon(entry)}
                            <span className="truncate font-medium hover:underline">{entry.name}</span>
                          </button>
                        </td>
                        <td className="py-2.5 px-2 text-xs tabular-nums hidden sm:table-cell" style={{ color: 'var(--md-on-surface-muted)' }}>
                          {entry.is_dir ? '—' : formatBytes(entry.size)}
                        </td>
                        <td className="py-2.5 px-2 text-xs font-mono hidden md:table-cell" style={{ color: 'var(--md-on-surface-muted)' }}>
                          {entry.octal}
                        </td>
                        <td className="py-2.5 px-2 text-xs tabular-nums hidden lg:table-cell" style={{ color: 'var(--md-on-surface-muted)' }}>
                          {entry.modified ? formatTimestamp(entry.modified) : '—'}
                        </td>
                        <td className="py-2.5 pl-2 pr-4 text-right">
                          <div className="inline-flex items-center gap-0.5 opacity-80 group-hover:opacity-100">
                            {!entry.is_dir && (
                              <a href={`/api/files/download?path=${encodeURIComponent(entry.path)}`} className="md-btn-icon p-1.5" title={t('files.download')}>
                                <Download className="w-4 h-4" />
                              </a>
                            )}
                            {isArchive && (
                              <button onClick={() => handleExtract(entry)} className="md-btn-icon p-1.5" title={t('files.extractHere')}>
                                <Archive className="w-4 h-4" />
                              </button>
                            )}
                            <button onClick={() => setRenameTarget({ path: entry.path, name: entry.name })} className="md-btn-icon p-1.5" title={t('files.rename')}>
                              <Pencil className="w-4 h-4" />
                            </button>
                            <button onClick={() => setChmodTarget({ path: entry.path, mode: entry.octal, recursive: false })} className="md-btn-icon p-1.5" title={t('files.chmodTitle')}>
                              <Shield className="w-4 h-4" />
                            </button>
                            <button onClick={() => handleDelete([entry.path])} className="md-btn-icon p-1.5" style={{ color: 'var(--md-error)' }} title={t('common.delete')}>
                              <Trash2 className="w-4 h-4" />
                            </button>
                          </div>
                        </td>
                      </tr>
                    )
                  })
                )}
              </tbody>
            </table>
          </div>

          {dragging && (
            <div
              className="absolute inset-0 z-20 flex flex-col items-center justify-center gap-2 pointer-events-none"
              style={{ backgroundColor: 'color-mix(in srgb, var(--md-primary-container) 85%, transparent)' }}
            >
              <Upload className="w-10 h-10" style={{ color: 'var(--md-primary)' }} />
              <div className="font-semibold text-base" style={{ color: 'var(--md-on-primary-container)' }}>
                {t('files.dropHere', { path: currentPath })}
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Inline Code Editor Modal */}
      <Modal
        open={Boolean(editorFile)}
        onClose={() => setEditorFile(null)}
        title={editorFile?.name || t('common.edit')}
        subtitle={editorFile?.path}
        maxWidth="max-w-4xl"
        footer={
          <>
            <button onClick={() => setEditorFile(null)} className="md-btn md-btn-outlined">{t('common.close')}</button>
            <button onClick={saveEditorFile} disabled={savingFile} className="md-btn md-btn-filled">
              <Save className="w-4 h-4" />
              {savingFile ? t('common.saving') : t('files.saveChanges')}
            </button>
          </>
        }
      >
        {editorFile && (
          <CodeEditor value={editorFile.content} onChange={(val) => setEditorFile({ ...editorFile, content: val })} onSave={saveEditorFile} minHeight="55vh" label={editorFile.path} />
        )}
      </Modal>

      {/* Image Preview Modal */}
      <Modal open={Boolean(imagePreview)} onClose={() => setImagePreview(null)} title={imagePreview?.name || ''} subtitle={imagePreview?.path} maxWidth="max-w-3xl">
        {imagePreview && (
          <div className="flex justify-center">
            <img src={`/api/files/download?path=${encodeURIComponent(imagePreview.path)}&inline=true`} alt={imagePreview.name} className="max-h-[65vh] rounded-xl object-contain" />
          </div>
        )}
      </Modal>

      {/* Create Modal */}
      <Modal
        open={createModal.open}
        onClose={() => setCreateModal({ ...createModal, open: false })}
        title={createModal.isDir ? t('files.newFolder') : t('files.newFile')}
        subtitle={t('files.location', { path: currentPath })}
        maxWidth="max-w-md"
      >
        <form onSubmit={handleCreate} className="space-y-4">
          <input autoFocus value={createModal.name} onChange={(e) => setCreateModal({ ...createModal, name: e.target.value })} placeholder={createModal.isDir ? 'folder-name' : 'config.yaml'} className="md-input" />
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setCreateModal({ ...createModal, open: false })} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
            <button type="submit" className="md-btn md-btn-filled">{t('common.create')}</button>
          </div>
        </form>
      </Modal>

      {/* Rename Modal */}
      <Modal open={Boolean(renameTarget)} onClose={() => setRenameTarget(null)} title={t('files.rename')} maxWidth="max-w-md">
        {renameTarget && (
          <form onSubmit={handleRename} className="space-y-4">
            <input autoFocus value={renameTarget.name} onChange={(e) => setRenameTarget({ ...renameTarget, name: e.target.value })} className="md-input" />
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setRenameTarget(null)} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
              <button type="submit" className="md-btn md-btn-filled">{t('files.rename')}</button>
            </div>
          </form>
        )}
      </Modal>

      {/* Chmod Modal */}
      <Modal open={Boolean(chmodTarget)} onClose={() => setChmodTarget(null)} title={t('files.chmodTitle')} subtitle={chmodTarget?.path} maxWidth="max-w-md">
        {chmodTarget && (
          <form onSubmit={handleChmod} className="space-y-4">
            <div>
              <label className="block text-xs font-medium mb-1.5">{t('files.octalMode')}</label>
              <input autoFocus value={chmodTarget.mode} onChange={(e) => setChmodTarget({ ...chmodTarget, mode: e.target.value })} className="md-input font-mono" />
            </div>
            <label className="flex items-center gap-2 text-sm cursor-pointer">
              <input type="checkbox" checked={chmodTarget.recursive} onChange={(e) => setChmodTarget({ ...chmodTarget, recursive: e.target.checked })} />
              {t('files.recursive')}
            </label>
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setChmodTarget(null)} className="md-btn md-btn-outlined">{t('common.cancel')}</button>
              <button type="submit" className="md-btn md-btn-filled">{t('files.apply')}</button>
            </div>
          </form>
        )}
      </Modal>
    </div>
  )
}

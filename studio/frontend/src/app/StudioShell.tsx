import { useEffect, useRef, useState, type ComponentType, type ReactNode } from 'react'
import { Badge, Button, Tooltip } from '../shared/ui/components'
import {
  IconCapabilities,
  IconChat,
  IconEvents,
  IconOverview,
  IconProviders,
  IconSettings,
  IconSidebarCollapse,
  IconSidebarExpand,
  IconTasks,
} from '../shared/ui/icons'
import { useI18n } from '../shared/i18n/I18nProvider'
import { languages, type Language, type MessageKey } from '../shared/i18n/messages'
import { ReservedSection, isReservedSection } from './ReservedSection'

export type SectionId = 'overview' | 'tasks' | 'events' | 'chat' | 'providers' | 'capabilities'

const sections: { id: SectionId; label: MessageKey; icon: ComponentType }[] = [
  { id: 'chat', label: 'nav.chat', icon: IconChat },
  { id: 'overview', label: 'nav.overview', icon: IconOverview },
  { id: 'tasks', label: 'nav.tasks', icon: IconTasks },
  { id: 'events', label: 'nav.events', icon: IconEvents },
  { id: 'providers', label: 'nav.providers', icon: IconProviders },
  { id: 'capabilities', label: 'nav.capabilities', icon: IconCapabilities },
]

type StudioShellProps = {
  activeSection: SectionId
  onNavigate: (section: SectionId) => void
  onOpenSettings: () => void
  notice?: string
  hasWorkspace: boolean
  workspaceLabel: string
  children?: ReactNode
}

export function StudioShell({ activeSection, onNavigate, onOpenSettings, notice, hasWorkspace, workspaceLabel, children }: StudioShellProps) {
  const { t, language, setLanguage } = useI18n()
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false)
  const active = sections.find((section) => section.id === activeSection) ?? sections[0]
  const headingRef = useRef<HTMLHeadingElement>(null)
  const previousSection = useRef(activeSection)

  // Move focus to the page heading on navigation, but not on the initial mount.
  useEffect(() => {
    if (previousSection.current === activeSection) return
    previousSection.current = activeSection
    headingRef.current?.focus()
  }, [activeSection])

  return (
    <div className={`studio-shell${sidebarCollapsed ? ' studio-shell--collapsed' : ' studio-shell--expanded'}`}>
      <a className="skip-link" href="#main-content">{t('shell.skipContent')}</a>
      <aside className="sidebar">
        <div className="sidebar-heading">
          <a className="brand" href="#main-content" aria-label={t('shell.brandHome')}>
            <span className="brand-name">Pandorx Studio</span>
          </a>
          <Button type="button" variant="ghost" size="sm" className="sidebar-toggle"
            aria-label={t(sidebarCollapsed ? 'shell.expandSidebar' : 'shell.collapseSidebar')}
            aria-expanded={!sidebarCollapsed} aria-controls="studio-primary-nav"
            onClick={() => setSidebarCollapsed((collapsed) => !collapsed)}>
            {sidebarCollapsed ? <IconSidebarExpand /> : <IconSidebarCollapse />}
          </Button>
        </div>
        <nav id="studio-primary-nav" aria-label={t('shell.nav')}>
          <ul className="nav-list">
            {sections.map((section) => {
              const Icon = section.icon
              return <li key={section.id}><Tooltip content={t(section.label)} side="right" disabled={!sidebarCollapsed}>
                <Button type="button" variant="ghost" className="nav-item" aria-label={t(section.label)}
                  aria-current={activeSection === section.id ? 'page' : undefined} onClick={() => onNavigate(section.id)}>
                  <Icon /><span className="nav-label">{t(section.label)}</span>
                </Button>
              </Tooltip></li>
            })}
          </ul>
        </nav>
        <div className="sidebar-footer">
          <Tooltip content={t('shell.settings')} side="right" disabled={!sidebarCollapsed}>
            <Button type="button" variant="ghost" className="settings-trigger" aria-label={t('shell.settings')}
              aria-haspopup="dialog" onClick={onOpenSettings}>
              <IconSettings /><span className="settings-label">{t('shell.settings')}</span>
            </Button>
          </Tooltip>
        </div>
      </aside>

      <div className="main-column">
        <header className="topbar">
          <p className="breadcrumb">
            <span className="breadcrumb-workspace" title={hasWorkspace ? workspaceLabel : 'Pandorx Studio'}>{hasWorkspace ? workspaceLabel : 'Pandorx Studio'}</span>
            <span className="breadcrumb-separator" aria-hidden="true">/</span>
            <span aria-current="page">{t(active.label)}</span>
          </p>
          <div className="topbar-actions">
            <select className="language-picker" value={language} aria-label={t('settings.language')}
              onChange={(event) => setLanguage(event.target.value as Language)}>
              {languages.map((item) => <option key={item} value={item}>{item.toUpperCase()}</option>)}
            </select>
            {!hasWorkspace && <Badge className="demo-flag" tone="neutral" dot>{t('shell.demo')}</Badge>}
          </div>
        </header>
        <main id="main-content" className={`main-content main-content--${activeSection}`} tabIndex={-1}>
          {notice && <p className="workspace-notice" role="status">{notice}</p>}
          <h1 ref={headingRef} className="visually-hidden" tabIndex={-1}>{t(active.label)}</h1>
          {children ?? (isReservedSection(activeSection) ? <ReservedSection section={activeSection} /> : null)}
        </main>
        <footer className="statusbar">{t('shell.statusbar')}</footer>
      </div>
    </div>
  )
}

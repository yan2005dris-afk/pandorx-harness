import { useEffect, useRef, type ComponentType, type ReactNode } from 'react'
import { Button } from '../shared/ui/components'
import {
  IconCapabilities,
  IconChat,
  IconEvents,
  IconOverview,
  IconProviders,
  IconSettings,
  IconTasks,
} from '../shared/ui/icons'
import { useI18n } from '../shared/i18n/I18nProvider'
import { languages, type Language, type MessageKey } from '../shared/i18n/messages'
import { ReservedSection, isReservedSection } from './ReservedSection'

export type SectionId = 'overview' | 'tasks' | 'events' | 'chat' | 'providers' | 'capabilities'

const sections: { id: SectionId; label: MessageKey; description: MessageKey; icon: ComponentType }[] = [
  { id: 'overview', label: 'nav.overview', description: 'section.overview.description', icon: IconOverview },
  { id: 'tasks', label: 'nav.tasks', description: 'section.tasks.description', icon: IconTasks },
  { id: 'events', label: 'nav.events', description: 'section.events.description', icon: IconEvents },
  { id: 'chat', label: 'nav.chat', description: 'section.chat.description', icon: IconChat },
  { id: 'providers', label: 'nav.providers', description: 'section.providers.description', icon: IconProviders },
  { id: 'capabilities', label: 'nav.capabilities', description: 'section.capabilities.description', icon: IconCapabilities },
]

type StudioShellProps = {
  activeSection: SectionId
  onNavigate: (section: SectionId) => void
  onOpenSettings: () => void
  notice?: string
  children?: ReactNode
}

export function StudioShell({ activeSection, onNavigate, onOpenSettings, notice, children }: StudioShellProps) {
  const { t, language, setLanguage } = useI18n()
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
    <div className="studio-shell">
      <a className="skip-link" href="#main-content">{t('shell.skipContent')}</a>
      <aside className="sidebar">
        <a className="brand" href="#main-content" aria-label={t('shell.brandHome')}>
          <span className="brand-mark" aria-hidden="true">S</span>
        </a>
        <nav aria-label={t('shell.nav')}>
          <ul className="nav-list">
            {sections.map((section) => {
              const Icon = section.icon
              return (
                <li key={section.id}>
                  <Button
                    type="button"
                    variant="secondary"
                    className="nav-item"
                    aria-label={t(section.label)}
                    title={t(section.label)}
                    aria-current={activeSection === section.id ? 'page' : undefined}
                    onClick={() => onNavigate(section.id)}
                  >
                    <Icon />
                  </Button>
                </li>
              )
            })}
          </ul>
        </nav>
        <div className="sidebar-footer">
          <Button
            type="button"
            variant="secondary"
            className="settings-trigger"
            aria-label={t('shell.settings')}
            title={t('shell.settings')}
            aria-haspopup="dialog"
            onClick={onOpenSettings}
          >
            <IconSettings />
          </Button>
        </div>
      </aside>

      <div className="main-column">
        <header className="topbar">
          <p className="breadcrumb"><span>Studio</span><span aria-hidden="true">/</span><span aria-current="page">{t(active.label)}</span></p>
          <div className="topbar-actions">
            <select
              className="language-picker"
              value={language}
              aria-label={t('settings.language')}
              onChange={(event) => setLanguage(event.target.value as Language)}
            >
              {languages.map((item) => <option key={item} value={item}>{item.toUpperCase()}</option>)}
            </select>
            <span className="demo-flag"><span aria-hidden="true">●</span> {t('shell.demo')}</span>
          </div>
        </header>
        <main id="main-content" className={`main-content main-content--${activeSection}`} tabIndex={-1}>
          {notice && <p className="workspace-notice" role="status">{notice}</p>}
          <header className="page-heading">
            <div>
              <p className="eyebrow">Studio workspace</p>
              <h1 ref={headingRef} tabIndex={-1}>{t(active.label)}</h1>
              <p className="summary">{t(active.description)}</p>
            </div>
            <span className="workspace-mark" aria-hidden="true">S</span>
          </header>
          {children ?? (isReservedSection(activeSection) ? <ReservedSection section={activeSection} /> : null)}
        </main>
        <footer className="statusbar">{t('shell.statusbar')}</footer>
      </div>
    </div>
  )
}

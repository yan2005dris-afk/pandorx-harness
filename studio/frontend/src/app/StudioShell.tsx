import { useEffect, useRef, type ComponentType, type ReactNode } from 'react'
import { Button } from '../shared/ui/components'
import {
  IconCapabilities,
  IconEvents,
  IconOverview,
  IconProviders,
  IconSettings,
  IconTasks,
} from '../shared/ui/icons'
import { ReservedSection, isReservedSection } from './ReservedSection'

export type SectionId = 'overview' | 'tasks' | 'events' | 'providers' | 'capabilities'

const sections: { id: SectionId; label: string; description: string; icon: ComponentType }[] = [
  { id: 'overview', label: 'Resumen', description: 'Un punto de partida claro para tu espacio de Studio.', icon: IconOverview },
  { id: 'tasks', label: 'Tareas', description: 'Organiza y consulta tareas ficticias del espacio de Studio.', icon: IconTasks },
  { id: 'events', label: 'Eventos', description: 'Observa eventos durables y conexiones de suscripción ficticias.', icon: IconEvents },
  { id: 'providers', label: 'Proveedores', description: 'Un espacio reservado para futuras conexiones de proveedores.', icon: IconProviders },
  { id: 'capabilities', label: 'Capacidades', description: 'Un espacio reservado para descubrir capacidades.', icon: IconCapabilities },
]

type StudioShellProps = {
  activeSection: SectionId
  onNavigate: (section: SectionId) => void
  onOpenSettings: () => void
  children?: ReactNode
}

export function StudioShell({ activeSection, onNavigate, onOpenSettings, children }: StudioShellProps) {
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
      <a className="skip-link" href="#main-content">Saltar al contenido</a>
      <aside className="sidebar">
        <a className="brand" href="#main-content" aria-label="Studio, inicio">
          <span className="brand-mark" aria-hidden="true">S</span>
        </a>
        <p className="sidebar-label">Navegación</p>
        <nav aria-label="Navegación principal">
          <ul className="nav-list">
            {sections.map((section) => {
              const Icon = section.icon
              return (
                <li key={section.id}>
                  <Button
                    type="button"
                    variant="secondary"
                    className="nav-item"
                    aria-current={activeSection === section.id ? 'page' : undefined}
                    onClick={() => onNavigate(section.id)}
                  >
                    <Icon />{section.label}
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
            aria-haspopup="dialog"
            onClick={onOpenSettings}
          >
            <IconSettings />Ajustes
          </Button>
          <div className="sidebar-note"><strong>Vista de demostración</strong>Datos de demostración salvo conexión real por IPC.</div>
        </div>
      </aside>

      <div className="main-column">
        <header className="topbar">
          <p className="breadcrumb"><span>Studio</span><span aria-hidden="true">/</span><span aria-current="page">{active.label}</span></p>
          <span className="demo-flag"><span aria-hidden="true">●</span> Demo · datos ficticios</span>
        </header>
        <main id="main-content" className="main-content" tabIndex={-1}>
          <header className="page-heading">
            <div>
              <p className="eyebrow">Studio workspace</p>
              <h1 ref={headingRef} tabIndex={-1}>{active.label}</h1>
              <p className="summary">{active.description}</p>
            </div>
            <span className="workspace-mark" aria-hidden="true">S</span>
          </header>
          {children ?? (isReservedSection(activeSection) ? <ReservedSection section={activeSection} /> : null)}
        </main>
        <footer className="statusbar">Studio · prototipo navegable · datos de demostración salvo conexión real por IPC</footer>
      </div>
    </div>
  )
}

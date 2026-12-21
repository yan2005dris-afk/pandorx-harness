import { useEffect, useRef, type ReactNode } from 'react'
import { Button } from '../shared/ui/components'
import { ReservedSection, isReservedSection } from './ReservedSection'

export type SectionId = 'overview' | 'tasks' | 'events' | 'providers' | 'capabilities' | 'settings'

const sections: { id: SectionId; label: string; description: string }[] = [
  { id: 'overview', label: 'Resumen', description: 'Un punto de partida claro para tu espacio de Studio.' },
  { id: 'tasks', label: 'Tareas', description: 'Organiza y consulta tareas ficticias del espacio de Studio.' },
  { id: 'events', label: 'Eventos', description: 'Observa eventos durables y conexiones de suscripción ficticias.' },
  { id: 'providers', label: 'Proveedores', description: 'Un espacio reservado para futuras conexiones de proveedores.' },
  { id: 'capabilities', label: 'Capacidades', description: 'Un espacio reservado para descubrir capacidades.' },
  { id: 'settings', label: 'Ajustes', description: 'Personaliza el modo y los colores de tu espacio de Studio.' },
]

type StudioShellProps = {
  activeSection: SectionId
  onNavigate: (section: SectionId) => void
  children?: ReactNode
}

export function StudioShell({ activeSection, onNavigate, children }: StudioShellProps) {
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
          <span>Studio<small>Espacio de trabajo</small></span>
        </a>
        <p className="sidebar-label">Navegación</p>
        <nav aria-label="Navegación principal">
          <ul className="nav-list">
            {sections.map((section) => (
              <li key={section.id}>
                <Button
                  type="button"
                  variant="secondary"
                  className="nav-item"
                  aria-current={activeSection === section.id ? 'page' : undefined}
                  onClick={() => onNavigate(section.id)}
                >
                  <span className="nav-marker" aria-hidden="true" />{section.label}
                </Button>
              </li>
            ))}
          </ul>
        </nav>
        <div className="sidebar-note"><strong>Vista de demostración</strong>Datos de demostración salvo conexión real por IPC.</div>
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

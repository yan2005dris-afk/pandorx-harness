import { Surface } from '../shared/ui/components'
import type { SectionId } from './StudioShell'

export type ReservedSectionId = 'providers' | 'capabilities' | 'settings'

export function isReservedSection(section: SectionId): section is ReservedSectionId {
  return section === 'providers' || section === 'capabilities' || section === 'settings'
}

const reservedContent: Record<ReservedSectionId, { title: string; body: string }> = {
  providers: {
    title: 'Proveedores',
    body: 'Aquí se alojarán las conexiones con proveedores de modelos y servicios. Falta el contrato de proveedores en el harness, así que todavía no hay datos reales que mostrar ni acciones que ejecutar.',
  },
  capabilities: {
    title: 'Capacidades',
    body: 'Aquí se explorarán las capacidades que expone el harness. Falta el contrato de capacidades en el harness, así que todavía no hay nada que descubrir ni invocar desde esta vista.',
  },
  settings: {
    title: 'Ajustes',
    body: 'Aquí vivirán las preferencias de Studio. El esquema de tema Aurora v1 ya existe en studio/frontend/src/theme, pero todavía no hay loader, persistencia ni ajustes conectados.',
  },
}

type ReservedSectionProps = {
  section: ReservedSectionId
}

export function ReservedSection({ section }: ReservedSectionProps) {
  const content = reservedContent[section]

  return (
    <Surface className="placeholder reserved-section">
      <p className="eyebrow">Sección reservada</p>
      <h2>{content.title}</h2>
      <p>{content.body}</p>
      <span className="demo-tag">SIN CONTRATO AÚN</span>
    </Surface>
  )
}

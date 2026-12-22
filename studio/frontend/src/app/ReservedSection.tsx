import { useI18n } from '../shared/i18n/I18nProvider'
import type { MessageKey } from '../shared/i18n/messages'
import { Surface } from '../shared/ui/components'
import type { SectionId } from './StudioShell'

export type ReservedSectionId = 'providers' | 'capabilities'

export function isReservedSection(section: SectionId): section is ReservedSectionId {
  return section === 'providers' || section === 'capabilities'
}

const reservedContent: Record<ReservedSectionId, { title: MessageKey; body: MessageKey }> = {
  providers: {
    title: 'reserved.providers.title',
    body: 'reserved.providers.body',
  },
  capabilities: {
    title: 'reserved.capabilities.title',
    body: 'reserved.capabilities.body',
  },
}

type ReservedSectionProps = {
  section: ReservedSectionId
}

export function ReservedSection({ section }: ReservedSectionProps) {
  const { t } = useI18n()
  const content = reservedContent[section]

  return (
    <Surface className="placeholder reserved-section">
      <p className="eyebrow">{t('reserved.eyebrow')}</p>
      <h2>{t(content.title)}</h2>
      <p>{t(content.body)}</p>
      <span className="demo-tag">{t('reserved.tag')}</span>
    </Surface>
  )
}

import { useEffect, useState } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Surface } from '../../shared/ui/components'
import type { CatalogView } from '../../studio/binding'
import type { ProviderActions } from '../../studio/wails-studio'
import './providers.css'

type Phase = 'loading' | 'ready' | 'error'

// ProvidersPanel shows the read-only projection of the harness: the model
// catalog grouped by provider and the effective model of each role. It never
// sees a credential; the projection only carries ids, labels, prices and
// availability.
export function ProvidersPanel({ actions }: { actions: ProviderActions | null }) {
  const { t } = useI18n()
  const [catalog, setCatalog] = useState<CatalogView | null>(null)
  const [phase, setPhase] = useState<Phase>('loading')
  const [error, setError] = useState('')

  useEffect(() => {
    if (!actions) return
    let alive = true
    setPhase('loading')
    actions.providers()
      .then((next) => {
        if (!alive) return
        setCatalog(next)
        setPhase('ready')
      })
      .catch((cause: unknown) => {
        if (!alive) return
        setError(cause instanceof Error ? cause.message : String(cause))
        setPhase('error')
      })
    return () => { alive = false }
  }, [actions])

  if (!actions || phase !== 'ready') {
    const failed = actions !== null && phase === 'error'
    return (
      <Surface className="providers-block">
        <p className={`providers-state${failed ? ' providers-state--error' : ''}`} role={failed ? 'alert' : 'status'}>
          {!actions ? t('providers.noBinding') : failed ? `${t('providers.error')} ${error}` : t('providers.loading')}
        </p>
      </Surface>
    )
  }

  const providers = catalog?.providers ?? []
  const roles = catalog?.roles ?? []

  return (
    <div className="providers-panel">
      <Surface className="providers-block">
        <header className="providers-heading"><h2>{t('providers.providersHeading')}</h2></header>
        {providers.length === 0 ? (
          <p className="providers-state" role="status">{t('providers.empty')}</p>
        ) : (
          <div className="providers-grid">
            {providers.map((provider) => (
              <details key={provider.id} className="provider-card">
                <summary className="provider-summary">
                  <span className="provider-name">{provider.label}</span>
                  <code>{provider.id}</code>
                  <span className="provider-meta">{t('providers.modelCount').replace('{count}', String(provider.models?.length ?? 0))}</span>
                  <span className={`providers-badge ${provider.hasAdapter ? 'providers-badge--ok' : 'providers-badge--off'}`}>
                    {provider.hasAdapter ? t('providers.adapterAvailable') : t('providers.adapterMissing')}
                  </span>
                </summary>
                <table className="providers-models" aria-label={t('providers.models')}>
                  <thead>
                    <tr>
                      <th scope="col">{t('providers.model')}</th>
                      <th scope="col">{t('providers.recommendedRoles')}</th>
                      <th scope="col">{t('providers.inputCost')}</th>
                      <th scope="col">{t('providers.outputCost')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(provider.models ?? []).map((model) => (
                      <tr key={model.id}>
                        <th scope="row"><span>{model.displayName}</span><code>{model.id}</code></th>
                        <td>{(model.recommendedRoles ?? []).length > 0 ? (model.recommendedRoles ?? []).join(', ') : '—'}</td>
                        <td className="providers-cost">{model.inputPerMTok.toFixed(2)}</td>
                        <td className="providers-cost">{model.outputPerMTok.toFixed(2)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </details>
            ))}
          </div>
        )}
      </Surface>

      <Surface className="providers-block">
        <header className="providers-heading"><h2>{t('providers.rolesHeading')}</h2></header>
        {roles.length === 0 ? (
          <p className="providers-state" role="status">{t('providers.noRoles')}</p>
        ) : (
          <div className="providers-grid">
            {roles.map((role) => (
              <article key={role.id} className="provider-role">
                <header>
                  <div>
                    <h3>{role.label}</h3>
                    <code>{role.id}</code>
                  </div>
                  <span className={`providers-badge ${role.available ? 'providers-badge--ok' : 'providers-badge--off'}`}>
                    {role.available ? t('providers.roleAvailable') : t('providers.roleUnavailable')}
                  </span>
                </header>
                <dl>
                  <div><dt>{t('providers.assignedModel')}</dt><dd><code>{role.model}</code></dd></div>
                  <div><dt>{t('providers.provider')}</dt><dd>{role.provider || t('providers.noProvider')}</dd></div>
                </dl>
              </article>
            ))}
          </div>
        )}
      </Surface>
    </div>
  )
}

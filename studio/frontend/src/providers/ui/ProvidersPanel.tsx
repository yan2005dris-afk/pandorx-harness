import { useEffect, useState } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Surface } from '../../shared/ui/components'
import type { CatalogView } from '../../studio/binding'
import type { ProviderActions } from '../../studio/wails-studio'
import './providers.css'

type Phase = 'loading' | 'ready' | 'error'
type Tab = 'models' | 'roles'

// ProvidersPanel shows the read-only projection of the harness: the model
// catalog grouped by provider and the effective model of each role. It never
// sees a credential; the projection only carries ids, labels, prices and
// availability.
export function ProvidersPanel({ actions }: { actions: ProviderActions | null }) {
  const { t } = useI18n()
  const [catalog, setCatalog] = useState<CatalogView | null>(null)
  const [phase, setPhase] = useState<Phase>('loading')
  const [error, setError] = useState('')
  const [tab, setTab] = useState<Tab>('models')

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
      <div className="providers-tabs" role="tablist" aria-label={t('providers.tabs')}>
        <button
          id="providers-models-tab"
          type="button"
          role="tab"
          aria-selected={tab === 'models'}
          aria-controls="providers-models-panel"
          onClick={() => setTab('models')}
        >
          {t('providers.tabModels')}
        </button>
        <button
          id="providers-roles-tab"
          type="button"
          role="tab"
          aria-selected={tab === 'roles'}
          aria-controls="providers-roles-panel"
          onClick={() => setTab('roles')}
        >
          {t('providers.tabRoles')}
        </button>
      </div>

      {tab === 'models' ? (
        <Surface className="providers-block" id="providers-models-panel" role="tabpanel" aria-labelledby="providers-models-tab">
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
      ) : (
        <Surface className="providers-block" id="providers-roles-panel" role="tabpanel" aria-labelledby="providers-roles-tab">
          <header className="providers-heading"><h2>{t('providers.rolesHeading')}</h2></header>
          {roles.length === 0 ? (
            <p className="providers-state" role="status">{t('providers.noRoles')}</p>
          ) : (
            <table className="providers-models providers-roles">
              <thead>
                <tr>
                  <th scope="col">{t('providers.role')}</th>
                  <th scope="col">{t('providers.assignedModel')}</th>
                  <th scope="col">{t('providers.provider')}</th>
                  <th scope="col">{t('providers.availability')}</th>
                </tr>
              </thead>
              <tbody>
                {roles.map((role) => (
                  <tr key={role.id}>
                    <th scope="row"><span>{role.label}</span><code>{role.id}</code></th>
                    <td><code>{role.model}</code></td>
                    <td>{role.provider || t('providers.noProvider')}</td>
                    <td>
                      <span className={`providers-badge ${role.available ? 'providers-badge--ok' : 'providers-badge--off'}`}>
                        {role.available ? t('providers.roleAvailable') : t('providers.roleUnavailable')}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </Surface>
      )}
    </div>
  )
}

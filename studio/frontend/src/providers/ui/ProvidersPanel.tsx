import { useEffect, useState } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Surface } from '../../shared/ui/components'
import type { CatalogView } from '../../studio/binding'
import type { ProviderActions } from '../../studio/wails-studio'
import './providers.css'

type Phase = 'loading' | 'ready' | 'error'
type Tab = 'models' | 'roles'
type SaveState = { phase: 'saving' | 'saved' | 'error'; message?: string }

// ProvidersPanel shows the projection of the harness: the model catalog by
// provider and the effective model of each role, which can be reassigned. It
// never sees a credential; the projection only carries ids, labels, prices and
// availability.
export function ProvidersPanel({ actions }: { actions: ProviderActions | null }) {
  const { t } = useI18n()
  const [catalog, setCatalog] = useState<CatalogView | null>(null)
  const [phase, setPhase] = useState<Phase>('loading')
  const [error, setError] = useState('')
  const [tab, setTab] = useState<Tab>('models')
  const [selectedProviderId, setSelectedProviderId] = useState('')
  const [saves, setSaves] = useState<Record<string, SaveState>>({})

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
  // The first provider is selected by default; an id that disappears with a
  // new catalog falls back to the first one.
  const selectedProvider = providers.find((provider) => provider.id === selectedProviderId) ?? providers[0]

  async function assignRole(role: string, model: string) {
    if (!actions) return
    setSaves((current) => ({ ...current, [role]: { phase: 'saving' } }))
    try {
      const next = await actions.assignRole(role, model)
      setCatalog(next)
      setSaves((current) => ({ ...current, [role]: { phase: 'saved' } }))
    } catch (cause: unknown) {
      const message = cause instanceof Error ? cause.message : String(cause)
      setSaves((current) => ({ ...current, [role]: { phase: 'error', message } }))
    }
  }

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
            <div className="providers-master-detail">
              <ul className="providers-list" aria-label={t('providers.providersHeading')}>
                {providers.map((provider) => (
                  <li key={provider.id}>
                    <button
                      type="button"
                      aria-pressed={provider.id === selectedProvider?.id}
                      onClick={() => setSelectedProviderId(provider.id)}
                    >
                      <span className="provider-name">{provider.label}</span>
                      <span className="provider-meta">
                        {t('providers.modelCount').replace('{count}', String(provider.models?.length ?? 0))}
                      </span>
                      <code>{provider.id}</code>
                      <span className={`providers-badge ${provider.hasAdapter ? 'providers-badge--ok' : 'providers-badge--off'}`}>
                        {provider.hasAdapter ? t('providers.adapterAvailable') : t('providers.adapterMissing')}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
              <div className="providers-detail">
                {selectedProvider ? (
                  <>
                    <header className="providers-detail-heading">
                      <h3>{selectedProvider.label}</h3>
                      <code>{selectedProvider.id}</code>
                    </header>
                    <div className="providers-table-scroll">
                      <table className="providers-models" aria-label={`${t('providers.models')}: ${selectedProvider.label}`}>
                        <thead>
                          <tr>
                            <th scope="col">{t('providers.model')}</th>
                            <th scope="col">{t('providers.modelId')}</th>
                            <th scope="col">{t('providers.recommendedRoles')}</th>
                            <th scope="col">{t('providers.inputCost')}</th>
                            <th scope="col">{t('providers.outputCost')}</th>
                          </tr>
                        </thead>
                        <tbody>
                          {(selectedProvider.models ?? []).map((model) => (
                            <tr key={model.id}>
                              <th scope="row">{model.displayName}</th>
                              <td><code>{model.id}</code></td>
                              <td>{(model.recommendedRoles ?? []).length > 0 ? (model.recommendedRoles ?? []).join(', ') : '—'}</td>
                              <td className="providers-cost">{model.inputPerMTok.toFixed(2)}</td>
                              <td className="providers-cost">{model.outputPerMTok.toFixed(2)}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </>
                ) : (
                  <p className="providers-state" role="status">{t('providers.selectProvider')}</p>
                )}
              </div>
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
                  <th scope="col">{t('providers.assignModel')}</th>
                </tr>
              </thead>
              <tbody>
                {roles.map((role) => {
                  const save = saves[role.id]
                  const saving = save?.phase === 'saving'
                  const known = providers.some((provider) => (provider.models ?? []).some((model) => model.id === role.model))
                  return (
                    <tr key={role.id}>
                      <th scope="row"><span>{role.label}</span><code>{role.id}</code></th>
                      <td><code>{role.model}</code></td>
                      <td>{role.provider || t('providers.noProvider')}</td>
                      <td>
                        <span className={`providers-badge ${role.available ? 'providers-badge--ok' : 'providers-badge--off'}`}>
                          {role.available ? t('providers.roleAvailable') : t('providers.roleUnavailable')}
                        </span>
                      </td>
                      <td className="providers-assign">
                        <select
                          aria-label={`${t('providers.assignModel')}: ${role.label}`}
                          value={role.model}
                          disabled={saving}
                          onChange={(event) => { void assignRole(role.id, event.target.value) }}
                        >
                          {!known && role.model ? <option value={role.model}>{role.model}</option> : null}
                          {providers.map((provider) => (
                            <optgroup key={provider.id} label={provider.label}>
                              {(provider.models ?? []).map((model) => (
                                <option key={model.id} value={model.id}>{model.displayName} · {model.id}</option>
                              ))}
                            </optgroup>
                          ))}
                        </select>
                        {save ? (
                          <span
                            className={`providers-save providers-save--${save.phase}`}
                            role={save.phase === 'error' ? 'alert' : 'status'}
                          >
                            {save.phase === 'saving'
                              ? t('providers.saving')
                              : save.phase === 'saved'
                                ? t('providers.saved')
                                : `${t('providers.saveError')} ${save.message ?? ''}`}
                          </span>
                        ) : null}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          )}
        </Surface>
      )}
    </div>
  )
}

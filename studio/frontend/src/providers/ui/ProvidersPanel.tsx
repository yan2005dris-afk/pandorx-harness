import { useEffect, useState } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Badge, Card, EmptyState, SelectField, Surface, Tabs } from '../../shared/ui/components'
import type { MessageKey } from '../../shared/i18n/messages'
import type { CatalogView } from '../../studio/binding'
import type { ProviderActions } from '../../studio/wails-studio'
import './providers.css'

type Phase = 'loading' | 'ready' | 'error'
type Tab = 'models' | 'roles'

// roleDescriptionKeys explains what each role does, next to its assignment.
const roleDescriptionKeys: Record<string, MessageKey> = {
  orchestrator: 'providers.role.orchestrator',
  implementer: 'providers.role.implementer',
  reviewer: 'providers.role.reviewer',
}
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
      <EmptyState
        role={failed ? 'alert' : 'status'}
        title={!actions ? t('providers.noBinding') : failed ? `${t('providers.error')} ${error}` : t('providers.loading')}
      />
    )
  }

  const providers = catalog?.providers ?? []
  const roles = catalog?.roles ?? []
  // The first provider is selected by default; an id that disappears with a
  // new catalog falls back to the first one.
  const selectedProvider = providers.find((provider) => provider.id === selectedProviderId) ?? providers[0]
  const allModels = providers.flatMap((provider) => provider.models ?? [])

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
    <Tabs
      ariaLabel={t('providers.tabs')}
      className="providers-panel"
      value={tab}
      onValueChange={(value) => setTab(value as Tab)}
      tabs={[
        {
          value: 'models',
          label: t('providers.tabModels'),
          content: (
            <Surface className="providers-block">
              <header className="providers-heading"><h2>{t('providers.providersHeading')}</h2></header>
              {providers.length === 0 ? (
                <EmptyState className="providers-empty" role="status" title={t('providers.empty')} />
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
                          <Badge className="provider-status" tone={provider.hasAdapter ? 'success' : 'neutral'} dot>
                            {provider.hasAdapter ? t('providers.adapterAvailable') : t('providers.adapterMissing')}
                          </Badge>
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
          ),
        },
        {
          value: 'roles',
          label: t('providers.tabRoles'),
          content: (
            <Surface className="providers-block">
              <header className="providers-heading"><h2>{t('providers.rolesHeading')}</h2></header>
              {roles.length === 0 ? (
                <EmptyState className="providers-empty" role="status" title={t('providers.noRoles')} />
              ) : (
                <div className="roles-grid">
                  {roles.map((role) => {
                    const save = saves[role.id]
                    const saving = save?.phase === 'saving'
                    const assigned = allModels.find((model) => model.id === role.model)
                    const recommended = assigned?.recommendedRoles?.includes(role.id) ?? false
                    const description = roleDescriptionKeys[role.id]
                    return (
                      <Card key={role.id} className="role-card">
                        <header className="role-card-head">
                          <div>
                            <h3>{role.label}</h3>
                            <code>{role.id}</code>
                          </div>
                          <Badge tone={role.available ? 'success' : 'neutral'} dot>
                            {role.available ? t('providers.roleAvailable') : t('providers.roleUnavailable')}
                          </Badge>
                        </header>
                        {description ? <p className="role-description">{t(description)}</p> : null}
                        <dl className="role-model">
                          <div><dt>{t('providers.assignedModel')}</dt><dd><code>{role.model}</code></dd></div>
                          <div><dt>{t('providers.provider')}</dt><dd>{role.provider || t('providers.noProvider')}</dd></div>
                          {assigned ? (
                            <div>
                              <dt>{t('providers.costLabel')}</dt>
                              <dd className="providers-cost">{assigned.inputPerMTok.toFixed(2)} / {assigned.outputPerMTok.toFixed(2)}</dd>
                            </div>
                          ) : null}
                        </dl>
                        {!recommended ? <p className="role-warning">{t('providers.notRecommended')}</p> : null}
                        <div className="role-assign">
                          <SelectField
                            id={`role-model-${role.id}`}
                            label={t('providers.assignModel')}
                            value={role.model}
                            disabled={saving}
                            onChange={(event) => { void assignRole(role.id, event.target.value) }}
                          >
                            {!assigned && role.model ? <option value={role.model}>{role.model}</option> : null}
                            {providers.map((provider) => (
                              <optgroup key={provider.id} label={provider.label}>
                                {(provider.models ?? []).map((model) => (
                                  <option key={model.id} value={model.id}>{model.displayName} · {model.id}</option>
                                ))}
                              </optgroup>
                            ))}
                          </SelectField>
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
                        </div>
                      </Card>
                    )
                  })}
                </div>
              )}
            </Surface>
          ),
        },
      ]}
    />
  )
}

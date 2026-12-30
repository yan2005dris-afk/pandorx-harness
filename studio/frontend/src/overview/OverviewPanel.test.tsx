import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { I18nProvider } from '../shared/i18n/I18nProvider'
import { OverviewPanel } from './OverviewPanel'
import { createMockOverviewReader } from './mock/overview-reader-mock'

function renderOverview(hasWorkspace: boolean) {
  return renderToStaticMarkup(createElement(I18nProvider, null,
    createElement(OverviewPanel, {
      reader: createMockOverviewReader('summary'),
      scenario: 'summary',
      onScenarioChange: () => undefined,
      hasWorkspace,
    }),
  ))
}

describe('OverviewPanel demo scenarios', () => {
  it('keeps the scenario controls available without a real workspace', () => {
    expect(renderOverview(false)).toContain('scenario-picker')
  })

  it('hides the scenario controls while a real workspace is open', () => {
    expect(renderOverview(true)).not.toContain('scenario-picker')
  })
})
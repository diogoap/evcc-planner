import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import type { PriceOutlook, WeatherOutlook } from '../api/types'
import PriceOutlookSummary from './PriceOutlookSummary.vue'
import WeatherOutlookSummary from './WeatherOutlookSummary.vue'

const outlook: PriceOutlook = {
  sourceUrl: 'https://tibber.com/nl/stroomprijsprognose',
  fetchedAt: '2026-11-09T18:00:00+01:00',
  validFrom: '2026-11-09',
  validTo: '2026-11-15',
  extraction: 'OpenRouter model',
  confidence: 2,
  weekly: {
    summary: 'A windy week.',
    trend: 'falling',
    price: { eurPerKWh: 0.25, provenance: 'stated', detail: 'Weekly average', quote: 'Weekgemiddelde' },
  },
  days: [
    {
      date: '2026-11-10',
      price: { eurPerKWh: 0.2137, provenance: 'converted', detail: 'From €70/MWh', quote: 'Dinsdag' },
      level: 'cheapest',
      note: '',
    },
    { date: '2026-11-11', price: null, level: 'cheap', note: '' },
    { date: '2026-11-12', price: null, level: 'unknown', note: '' },
  ],
  warnings: ['dropped a price without a quote'],
}

const weather: WeatherOutlook = {
  source: 'KNMI outlook',
  issuedAt: '2026-11-09T17:00:00+01:00',
  fetchedAt: '2026-11-09T18:00:00+01:00',
  summary: 'Windy Tuesday.',
  longRange: 'Colder after the weekend.',
  days: [
    {
      date: '2026-11-10',
      sunshinePct: 30,
      precipChancePct: 50,
      precipMinMm: 1,
      precipMaxMm: 4,
      tempMinLowC: 4,
      tempMinHighC: 6,
      tempMaxLowC: 10,
      tempMaxHighC: 10,
      windDir: 'W',
      windBft: 5,
    },
    {
      date: '2026-11-11',
      sunshinePct: null,
      precipChancePct: 10,
      precipMinMm: 0,
      precipMaxMm: 0,
      tempMinLowC: null,
      tempMinHighC: null,
      tempMaxLowC: 8,
      tempMaxHighC: 8,
      windDir: '',
      windBft: null,
    },
  ],
}

describe('PriceOutlookSummary', () => {
  it('shows the prices at a glance and folds where they come from', () => {
    const w = mount(PriceOutlookSummary, { props: { outlook } })
    expect(w.text()).toContain('Weekly price outlook · Mon 09 – Sun 15')
    expect(w.text()).toContain('Fetched Mon 9 Nov, 18:00 · OpenRouter model')
    // Spaces between the parts, for screen readers.
    expect(w.findAll('[aria-label=Prices] li').map((li) => li.text().replace(/\s+/g, ' '))).toEqual([
      'Week €0.250 average',
      'Tue 10 €0.214 cheapest',
      'Wed 11 cheap',
    ])
    const details = w.get('[data-testid=price-outlook-details]')
    expect((details.element as HTMLDetailsElement).open).toBe(false)
    expect(details.text()).toContain('Compared with last week: falling')
    expect(details.text()).toContain('Confidence: medium')
    expect(details.text()).toContain('Tue 10: €0.214/kWh incl. VAT (converted) — From €70/MWh')
    expect(details.text()).toContain('(“Dinsdag”)')
    expect(details.text()).toContain('Thu 12: no price · no level')
    expect(details.text()).toContain('1 value dropped during validation')
    expect(details.get('a').attributes('href')).toBe('https://tibber.com/nl/stroomprijsprognose')
  })

  it('says when a report has no prices, and links only to web pages', () => {
    const w = mount(PriceOutlookSummary, {
      props: {
        outlook: {
          ...outlook,
          sourceUrl: 'stub://tibber-outlook',
          weekly: { ...outlook.weekly, price: null },
          days: [],
          warnings: [],
        },
      },
    })
    expect(w.text()).toContain('This report has no prices.')
    expect(w.text()).not.toContain('Per kWh, incl. VAT.')
    expect(w.find('a').exists()).toBe(false)
  })
})

describe('WeatherOutlookSummary', () => {
  it('shows the summary and folds the days', () => {
    const w = mount(WeatherOutlookSummary, { props: { weather } })
    expect(w.text()).toContain('Weather outlook · 2 days from Tue 10')
    expect(w.text()).toContain('Issued Mon 9 Nov, 17:00 · fetched Mon 9 Nov, 18:00')
    expect(w.text()).toContain('Windy Tuesday.')
    const details = w.get('[data-testid=weather-outlook-details]')
    expect((details.element as HTMLDetailsElement).open).toBe(false)
    expect(w.findAll('tbody tr').map((tr) => tr.findAll('td').map((td) => td.text()))).toEqual([
      // KNMI's low and high estimates as a range; one number when they agree.
      ['Tue 10', '30%', '50% · 1–4 mm', '4–6 / 10', 'W 5'],
      ['Wed 11', '—', '10%', '— / 8', '—'],
    ])
    expect(details.text()).toContain('Later: Colder after the weekend.')
  })
})

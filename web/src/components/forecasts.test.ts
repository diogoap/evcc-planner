import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import type { Rate, WeatherOutlook } from '../api/types'
import PriceForecastSummary from './PriceForecastSummary.vue'
import WeatherOutlookSummary from './WeatherOutlookSummary.vue'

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

describe('PriceForecastSummary', () => {
  // EVCC's estimates from Tue 10 Nov 23:00 to Thu 12 Nov 01:00 (Amsterdam), hourly.
  const slots: Rate[] = Array.from({ length: 26 }, (_, i) => {
    const s = Date.parse('2026-11-10T22:00:00Z') + i * 3_600_000
    const value = i === 4 ? 0.12 : 0.2 + (i % 5) / 100
    return {
      start: new Date(s).toISOString(),
      end: new Date(s + 3_600_000).toISOString(),
      value,
      estimate: true,
    }
  })

  it('shows each day’s lowest estimate and folds the rest', () => {
    const w = mount(PriceForecastSummary, { props: { slots } })
    expect(w.text()).toContain('Estimated prices · Tue 10 – Thu 12')
    expect(w.text()).toContain('estimates, not published prices')
    const days = w
      .findAll('[aria-label="Lowest estimated price per day"] li')
      .map((li) => li.text().replace(/\s+/g, ' '))
    // Tuesday and Thursday are partly covered; Wednesday's lowest is at 03:00.
    expect(days).toEqual(['Tue 10* ~€0.20 at 23:00', 'Wed 11 ~€0.12 at 03:00', 'Thu 12* ~€0.20 at 00:00'])
    expect(w.text()).toContain('* Part of the day only.')
    const details = w.get('[data-testid=price-forecast-details]')
    expect((details.element as HTMLDetailsElement).open).toBe(false)
    const wed = details
      .findAll('tbody tr')[1]!
      .findAll('td')
      .map((td) => td.text())
    expect(wed[0]).toBe('Wed 11')
    expect(wed[1]).toBe('€0.12 03:00')
  })

  it('shows nothing without estimates', () => {
    expect(mount(PriceForecastSummary, { props: { slots: [] } }).html()).not.toContain('price-forecast')
  })
})

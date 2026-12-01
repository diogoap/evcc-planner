import { describe, expect, it } from 'vitest'
import type { ClimateRun, ClimateSummary } from '../api/types'
import { climateLine, outcomeText, outcomeTone, outsideText, temp } from './climate'

const run = (over: Partial<ClimateRun>): ClimateRun => ({
  id: 1,
  key: 'heat:recurring:1:2026-11-10',
  mode: 'heat',
  tripKey: 'recurring:1:2026-11-10',
  title: 'School drop-off',
  departAt: '2026-11-10T06:48:00Z',
  decidedAt: '2026-11-10T06:33:00Z',
  outcome: 'on',
  outsideC: 2,
  belowC: 3,
  ...over,
})

const cooled = (over: Partial<ClimateRun>): ClimateRun =>
  run({
    key: 'cool:recurring:1:2026-11-10',
    mode: 'cool',
    outsideC: 29,
    belowC: undefined,
    aboveC: 25,
    ...over,
  })

const summary = (over: Partial<ClimateSummary>): ClimateSummary => ({
  climateEntity: 'climate.car',
  outsideEntity: 'sensor.outside',
  heatEnabled: true,
  belowC: 3,
  heatLeadMin: 15,
  heatTargetC: 20,
  heatAskPlugged: false,
  heatAskUnplugged: true,
  coolEnabled: false,
  aboveC: 25,
  coolLeadMin: 15,
  coolTargetC: 21,
  coolAskPlugged: false,
  coolAskUnplugged: true,
  last: [],
  ...over,
})

const next = {
  tripKeys: ['recurring:1:2026-11-10'],
  firstTitle: 'School drop-off',
  departAt: '2026-11-10T06:48:00Z',
}

describe('car climate texts', () => {
  it('formats temperatures to one decimal when not whole', () => {
    expect(temp(2)).toBe('2 °C')
    expect(temp(2.64)).toBe('2.6 °C')
    expect(temp(-0.04)).toBe('0 °C')
    expect(outsideText({ outsideC: 5 })).toBe('5 °C outside')
    expect(outsideText({})).toBe('outside temperature unknown')
  })

  it('says what each decision was, for heating and cooling', () => {
    const at = { onAt: '2026-11-10T06:33:00Z' }
    expect(outcomeText(run(at))).toBe('Heating on since 07:33 (2 °C outside)')
    expect(outcomeText(run({ ...at, outcome: 'confirmed', onAt: '2026-11-10T06:36:00Z' }))).toBe(
      'Heating on since 07:36, after Heat now (2 °C outside)',
    )
    expect(outcomeText(run({ outcome: 'asked' }))).toBe('Asked to heat at 07:33 (2 °C outside)')
    // Where the reading now is shown next to it, without the reading it decided on.
    expect(outcomeText(run(at), false)).toBe('Heating on since 07:33')
    expect(outcomeText(cooled({ outcome: 'asked' }), false)).toBe('Asked to cool at 07:33')
    expect(outcomeText(run({ outcome: 'no_answer' }))).toBe('Heating not on: no answer within 30 minutes')
    expect(outcomeText(run({ outcome: 'not_needed', outsideC: 8 }))).toBe(
      'Not needed: 8 °C outside (heats below 3 °C)',
    )
    expect(outcomeText(run({ outcome: 'skipped', reason: "the car isn't home" }))).toBe(
      "Heating not on: the car isn't home",
    )
    expect(outcomeText(run({ outcome: 'failed', reason: 'unreachable', retry: true }))).toBe(
      'Heating failed: unreachable; trying again',
    )
    expect(outcomeText(cooled(at))).toBe('Cooling on since 07:33 (29 °C outside)')
    expect(outcomeText(cooled({ outcome: 'confirmed', onAt: '2026-11-10T06:36:00Z' }))).toBe(
      'Cooling on since 07:36, after Cool now (29 °C outside)',
    )
    expect(outcomeText(cooled({ outcome: 'asked' }))).toBe('Asked to cool at 07:33 (29 °C outside)')
    expect(outcomeText(cooled({ outcome: 'not_needed', outsideC: 20 }))).toBe(
      'Not needed: 20 °C outside (cools above 25 °C)',
    )
    expect(outcomeText(cooled({ outcome: 'skipped', outsideC: undefined, reason: 'no sensor' }))).toBe(
      'Cooling not on: no sensor',
    )
    expect(outcomeTone(run({}))).toBe('ok')
    expect(outcomeTone(run({ outcome: 'failed' }))).toBe('bad')
    expect(outcomeTone(run({ outcome: 'no_answer' }))).toBe('warn')
    expect(outcomeTone(run({ outcome: 'not_needed' }))).toBe('muted')
  })

  it('shows the temperatures inside and outside the car, and when it will heat or cool only while the outside is past the threshold', () => {
    expect(climateLine(undefined, next, 10)).toBeNull()
    // Mild outside: only the temperatures inside and outside the car.
    expect(climateLine(summary({ outsideC: 8 }), next, 10)).toEqual({
      text: '10 °C in the car · 8 °C outside',
      tone: 'muted',
    })
    expect(climateLine(summary({}), next, 10)?.text).toBe('10 °C in the car')
    expect(climateLine(summary({ outsideC: 8 }), next)?.text).toBe('8 °C outside')
    expect(climateLine(summary({}), next)).toBeNull()
    // Below heating's threshold now: when it will heat.
    expect(climateLine(summary({ outsideC: 2 }), next, 10)).toEqual({
      text: 'Below 3 °C: heats to 20 °C at 07:33, before School drop-off · 10 °C in the car · 2 °C outside',
      tone: 'muted',
    })
    expect(climateLine(summary({ outsideC: 3 }), next)?.text).toBe('3 °C outside')
    // Above cooling's threshold now: when it will cool.
    const cool = summary({ heatEnabled: true, coolEnabled: true, coolLeadMin: 10 })
    expect(climateLine({ ...cool, outsideC: 29 }, next)?.text).toBe(
      'Above 25 °C: cools to 21 °C at 07:38, before School drop-off · 29 °C outside',
    )
    expect(climateLine({ ...cool, outsideC: 25 }, next, 24)?.text).toBe('24 °C in the car · 25 °C outside')
    // A mode that is off says nothing.
    expect(climateLine(summary({ outsideC: 29 }), next, 10)?.text).toBe('10 °C in the car · 29 °C outside')

    // Once decided, the reading now stands in for the one it decided on.
    const decided = summary({ outsideC: 1.5, last: [run({ onAt: '2026-11-10T06:33:00Z' })] })
    expect(climateLine(decided, next, 14.2)).toEqual({
      text: 'Heating on since 07:33 · 14.2 °C in the car · 1.5 °C outside',
      tone: 'ok',
    })
    // Without a reading now, the one it decided on shows.
    expect(climateLine({ ...decided, outsideC: undefined }, next, 14.2)?.text).toBe(
      'Heating on since 07:33 (2 °C outside) · 14.2 °C in the car',
    )
    // An earlier departure's decision gives way to the next departure.
    const later = {
      ...next,
      tripKeys: ['recurring:2:2026-11-10'],
      firstTitle: 'School pickup',
      departAt: '2026-11-10T13:33:00Z',
    }
    expect(climateLine(decided, later)?.text).toBe(
      'Below 3 °C: heats to 20 °C at 14:18, before School pickup · 1.5 °C outside',
    )
    // Turned off: only a recent decision that did something shows.
    expect(climateLine(summary({ heatEnabled: false }), next)).toBeNull()
    expect(climateLine(summary({ heatEnabled: false, outsideC: 2 }), next)?.text).toBe('2 °C outside')
    expect(climateLine({ ...decided, heatEnabled: false }, later)?.text).toBe(
      'Heating on since 07:33 · 1.5 °C outside',
    )
    const mildDay = summary({ heatEnabled: false, last: [run({ outcome: 'not_needed', outsideC: 8 })] })
    expect(climateLine(mildDay, later, 9)?.text).toBe('9 °C in the car')
  })

  it('combines heating and cooling for one departure', () => {
    const both = { heatEnabled: true, coolEnabled: true, heatLeadMin: 30, coolLeadMin: 10, outsideC: 28 }
    // Heating found it not needed; it is hot, so cooling will turn on.
    const notCold = run({ outcome: 'not_needed', outsideC: 28, decidedAt: '2026-11-10T06:18:00Z' })
    expect(climateLine(summary({ ...both, last: [notCold] }), next)?.text).toBe(
      'Above 25 °C: cools to 21 °C at 07:38, before School drop-off · 28 °C outside',
    )
    // Cooling turned on: that is what the row says.
    const on = cooled({ onAt: '2026-11-10T06:38:00Z', outsideC: 28 })
    expect(climateLine(summary({ ...both, last: [on, notCold] }), next)?.text).toBe(
      'Cooling on since 07:38 · 28 °C outside',
    )
    // Neither needed: only the temperatures.
    const notHot = cooled({ outcome: 'not_needed', outsideC: 12 })
    const mild = run({ outcome: 'not_needed', outsideC: 12 })
    expect(climateLine(summary({ ...both, outsideC: 12, last: [notHot, mild] }), next, 11)).toEqual({
      text: '11 °C in the car · 12 °C outside',
      tone: 'muted',
    })
    // A problem with one mode shows over the other's "not needed".
    const noSensor = cooled({
      outcome: 'skipped',
      outsideC: undefined,
      reason: 'no outside temperature sensor',
    })
    expect(climateLine(summary({ ...both, outsideC: undefined, last: [noSensor, mild] }), next)).toEqual({
      text: 'Cooling not on: no outside temperature sensor',
      tone: 'warn',
    })
  })
})

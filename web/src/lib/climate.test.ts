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

  it("shows the next departure's decision, else when it would heat or cool, with the car's inside temperature", () => {
    expect(climateLine(undefined, next, 10)).toBeNull()
    expect(climateLine(summary({}), next, 10)).toEqual({
      text: 'Below 3 °C: heats to 20 °C at 07:33, before School drop-off · 10 °C in the car',
      tone: 'muted',
    })
    // Without the climate's reading, no inside temperature.
    expect(climateLine(summary({}), next)?.text).toBe(
      'Below 3 °C: heats to 20 °C at 07:33, before School drop-off',
    )
    expect(climateLine(summary({ heatEnabled: false, coolEnabled: true, coolLeadMin: 10 }), next)?.text).toBe(
      'Above 25 °C: cools to 21 °C at 07:38, before School drop-off',
    )
    const decided = summary({ last: [run({ onAt: '2026-11-10T06:33:00Z' })] })
    expect(climateLine(decided, next, 14.2)).toEqual({
      text: 'Heating on since 07:33 (2 °C outside) · 14.2 °C in the car',
      tone: 'ok',
    })
    // An earlier departure's decision gives way to the next departure.
    const later = {
      ...next,
      tripKeys: ['recurring:2:2026-11-10'],
      firstTitle: 'School pickup',
      departAt: '2026-11-10T13:33:00Z',
    }
    expect(climateLine(decided, later)?.text).toBe(
      'Below 3 °C: heats to 20 °C at 14:18, before School pickup',
    )
    // Turned off: only a recent decision shows.
    expect(climateLine(summary({ heatEnabled: false }), next)).toBeNull()
    expect(climateLine({ ...decided, heatEnabled: false }, later)?.text).toBe(
      'Heating on since 07:33 (2 °C outside)',
    )
  })

  it('combines heating and cooling for one departure', () => {
    // At the same time, the time is said once.
    expect(climateLine(summary({ coolEnabled: true }), next)?.text).toBe(
      'Below 3 °C: heats to 20 °C · Above 25 °C: cools to 21 °C, at 07:33 before School drop-off',
    )
    const both = { heatEnabled: true, coolEnabled: true, heatLeadMin: 30, coolLeadMin: 10 }
    // Heating found it not needed; cooling decides later.
    const notCold = run({ outcome: 'not_needed', outsideC: 28, decidedAt: '2026-11-10T06:18:00Z' })
    expect(climateLine(summary({ ...both, last: [notCold] }), next)?.text).toBe(
      'Above 25 °C: cools to 21 °C at 07:38, before School drop-off',
    )
    // Cooling turned on: that is what the row says.
    const on = cooled({ onAt: '2026-11-10T06:38:00Z', outsideC: 28 })
    expect(climateLine(summary({ ...both, last: [on, notCold] }), next)?.text).toBe(
      'Cooling on since 07:38 (28 °C outside)',
    )
    // Neither needed: one line with both rules.
    const notHot = cooled({ outcome: 'not_needed', outsideC: 12 })
    const mild = run({ outcome: 'not_needed', outsideC: 12 })
    expect(climateLine(summary({ ...both, last: [notHot, mild] }), next, 11)).toEqual({
      text: 'Not needed: 12 °C outside (cools above 25 °C, heats below 3 °C) · 11 °C in the car',
      tone: 'muted',
    })
    // A problem with one mode shows over the other's "not needed".
    const noSensor = cooled({
      outcome: 'skipped',
      outsideC: undefined,
      reason: 'no outside temperature sensor',
    })
    expect(climateLine(summary({ ...both, last: [noSensor, mild] }), next)).toEqual({
      text: 'Cooling not on: no outside temperature sensor',
      tone: 'warn',
    })
  })
})

import type { Block, ClimateMode, ClimateOutcome, ClimateRun, ClimateSummary } from '../api/types'
import { clock } from './format'

/** 2 °C, 2.6 °C: one decimal when it isn't whole, so a reading never shows as the threshold it is below. */
export function temp(v: number) {
  const r = Math.round(v * 10) / 10
  return `${r === 0 ? 0 : r} °C`
}

/** The temperature a decision used: "2 °C outside". */
export function outsideText(r: Pick<ClimateRun, 'outsideC'>) {
  return r.outsideC == null ? 'outside temperature unknown' : `${temp(r.outsideC)} outside`
}

export type ClimateTone = 'ok' | 'warn' | 'bad' | 'muted'

/** Heating and cooling, in the order they are decided. */
export const climateModes: ClimateMode[] = ['heat', 'cool']

const words: Record<ClimateMode, { noun: string; verb: string; pressed: string }> = {
  heat: { noun: 'Heating', verb: 'heat', pressed: 'Heat now' },
  cool: { noun: 'Cooling', verb: 'cool', pressed: 'Cool now' },
}

/** The rule a decision compared with: "heats below 3 °C", "cools above 25 °C". */
function ruleText(r: ClimateRun): string {
  if (r.mode === 'cool') return r.aboveC != null ? `cools above ${temp(r.aboveC)}` : ''
  return r.belowC != null ? `heats below ${temp(r.belowC)}` : ''
}

/** What a departure's decision was, in a few words. */
export function outcomeText(r: ClimateRun): string {
  const w = words[r.mode ?? 'heat']
  switch (r.outcome) {
    case 'on':
      return `${w.noun} on since ${clock(r.onAt ?? r.decidedAt)} (${outsideText(r)})`
    case 'confirmed':
      return `${w.noun} on since ${clock(r.onAt ?? r.decidedAt)}, after ${w.pressed} (${outsideText(r)})`
    case 'asked':
      return `Asked to ${w.verb} at ${clock(r.decidedAt)} (${outsideText(r)})`
    case 'no_answer':
      return `${w.noun} not on: no answer within 30 minutes`
    case 'not_needed': {
      const rule = ruleText(r)
      return `Not needed: ${outsideText(r)}${rule ? ` (${rule})` : ''}`
    }
    case 'skipped':
      return `${w.noun} not on: ${r.reason ?? ''}`
    case 'failed':
      return `${w.noun} failed: ${r.reason ?? ''}${r.retry ? '; trying again' : ''}`
  }
}

export function outcomeTone(r: ClimateRun): ClimateTone {
  switch (r.outcome) {
    case 'on':
    case 'confirmed':
      return 'ok'
    case 'failed':
      return 'bad'
    case 'skipped':
    case 'no_answer':
      return 'warn'
  }
  return 'muted'
}

/** Which decision of a departure says the most: one that acted, then a problem, then "not needed". */
const rank: Record<ClimateOutcome, number> = {
  on: 0,
  confirmed: 0,
  asked: 1,
  failed: 2,
  skipped: 3,
  no_answer: 3,
  not_needed: 4,
}

function mostTelling(runs: ClimateRun[]): ClimateRun {
  return [...runs].sort((a, b) => rank[a.outcome] - rank[b.outcome])[0]
}

function enabled(h: ClimateSummary, mode: ClimateMode) {
  return mode === 'cool' ? h.coolEnabled : h.heatEnabled
}

/**
 * The Overview's Climate row: the next departure's decision once made (the most telling of heating's
 * and cooling's), else when each mode still to decide would heat or cool, else the latest decision;
 * with the temperature inside the car (the climate's current_temperature) when known. Null while
 * heating and cooling are off and nothing was decided recently.
 */
export function climateLine(
  h: ClimateSummary | undefined,
  next: Pick<Block, 'tripKeys' | 'firstTitle' | 'departAt'> | null,
  insideC?: number | null,
): { text: string; tone: ClimateTone } | null {
  if (!h) return null
  const inside = insideC != null ? ` · ${temp(insideC)} in the car` : ''
  const on = climateModes.filter((m) => enabled(h, m))
  const show = (r: ClimateRun) => ({ text: outcomeText(r) + inside, tone: outcomeTone(r) })
  if (next && on.length) {
    const decided = h.last.filter((r) => r.tripKey === next.tripKeys[0])
    const acted = decided.filter((r) => r.outcome !== 'not_needed')
    if (acted.length) return show(mostTelling(acted))
    const pending = on.filter((m) => !decided.some((r) => r.mode === m))
    if (pending.length) {
      const depart = new Date(next.departAt).getTime()
      const times = pending.map((m) => {
        const lead = m === 'cool' ? h.coolLeadMin : h.heatLeadMin
        return clock(new Date(depart - lead * 60000).toISOString())
      })
      // Both at the same time: it is said once, at the end.
      const once = times.length > 1 && times.every((t) => t === times[0])
      const parts = pending.map((m, i) => {
        const rule =
          m === 'cool'
            ? `Above ${temp(h.aboveC)}: cools to ${temp(h.coolTargetC)}`
            : `Below ${temp(h.belowC)}: heats to ${temp(h.heatTargetC)}`
        return once ? rule : `${rule} at ${times[i]}`
      })
      const when = once ? `, at ${times[0]} before ` : ', before '
      return { text: `${parts.join(' · ')}${when}${next.firstTitle}${inside}`, tone: 'muted' }
    }
    // Every mode that is on found it not needed: one line with each rule.
    const rules = decided.map(ruleText).filter(Boolean).join(', ')
    return {
      text: `Not needed: ${outsideText(decided[0])}${rules ? ` (${rules})` : ''}${inside}`,
      tone: 'muted',
    }
  }
  if (!h.last.length) return null
  return show(mostTelling(h.last))
}

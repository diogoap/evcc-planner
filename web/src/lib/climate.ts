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

/**
 * What a departure's decision was, in a few words. withOutside false leaves out the reading it
 * decided on, for where the reading now is shown next to it.
 */
export function outcomeText(r: ClimateRun, withOutside = true): string {
  const w = words[r.mode ?? 'heat']
  const reading = withOutside ? ` (${outsideText(r)})` : ''
  switch (r.outcome) {
    case 'on':
      return `${w.noun} on since ${clock(r.onAt ?? r.decidedAt)}${reading}`
    case 'confirmed':
      return `${w.noun} on since ${clock(r.onAt ?? r.decidedAt)}, after ${w.pressed}${reading}`
    case 'asked':
      return `Asked to ${w.verb} at ${clock(r.decidedAt)}${reading}`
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

/** Whether a mode would turn on at the outside sensor's reading now: below heating's or above cooling's threshold. */
function wouldRun(h: ClimateSummary, mode: ClimateMode) {
  if (h.outsideC == null) return false
  return mode === 'cool' ? h.outsideC > h.aboveC : h.outsideC < h.belowC
}

/**
 * The Overview's Climate row: the temperature inside the car (the climate's current_temperature)
 * and the outside sensor's reading now, after what car climate does about the next departure, when
 * it does something. That is its decision once made (the most telling of heating's and cooling's;
 * without the reading it decided on while the reading now is shown), or, before it decides, when it
 * will heat or cool, shown only while the reading now is past that mode's threshold.
 * "Not needed" shows nothing. Null when there is nothing to show.
 */
export function climateLine(
  h: ClimateSummary | undefined,
  next: Pick<Block, 'tripKeys' | 'firstTitle' | 'departAt'> | null,
  insideC?: number | null,
): { text: string; tone: ClimateTone } | null {
  if (!h) return null
  const temps = [
    insideC != null ? `${temp(insideC)} in the car` : '',
    h.outsideC != null ? `${temp(h.outsideC)} outside` : '',
  ].filter(Boolean)
  const line = (text: string, tone: ClimateTone) => ({
    text: [text, ...temps].filter(Boolean).join(' · '),
    tone,
  })
  const acted = (runs: ClimateRun[]) => runs.filter((r) => r.outcome !== 'not_needed')
  const show = (runs: ClimateRun[]) => {
    const r = mostTelling(runs)
    return line(outcomeText(r, h.outsideC == null), outcomeTone(r))
  }
  const on = climateModes.filter((m) => enabled(h, m))
  if (next && on.length) {
    const decided = h.last.filter((r) => r.tripKey === next.tripKeys[0])
    if (acted(decided).length) return show(acted(decided))
    const due = on.find((m) => !decided.some((r) => r.mode === m) && wouldRun(h, m))
    if (due) {
      const lead = due === 'cool' ? h.coolLeadMin : h.heatLeadMin
      const at = clock(new Date(new Date(next.departAt).getTime() - lead * 60000).toISOString())
      const rule =
        due === 'cool'
          ? `Above ${temp(h.aboveC)}: cools to ${temp(h.coolTargetC)}`
          : `Below ${temp(h.belowC)}: heats to ${temp(h.heatTargetC)}`
      return line(`${rule} at ${at}, before ${next.firstTitle}`, 'muted')
    }
  } else if (acted(h.last).length) {
    return show(acted(h.last))
  }
  return temps.length ? line('', 'muted') : null
}

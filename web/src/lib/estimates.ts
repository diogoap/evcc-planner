import type { Rate } from '../api/types'
import { localDate } from './format'

// EVCC's estimated prices per day, for Settings → Connections.

export interface EstimateDay {
  date: string
  /** Hours the estimates cover on this day. */
  hours: number
  average: number
  lowest: Rate
  highest: Rate
  /** The cheapest run of whole slots lasting blockHours, if the day has one. */
  block: { start: string; end: string; average: number } | null
}

const ms = (s: string) => Date.parse(s)
const hoursOf = (r: Rate) => (ms(r.end) - ms(r.start)) / 3_600_000

/** Each local day's figures, in date order. */
export function estimateDays(slots: Rate[], blockHours = 2): EstimateDay[] {
  const byDay = new Map<string, Rate[]>()
  for (const r of slots) {
    const date = localDate(r.start)
    byDay.set(date, [...(byDay.get(date) ?? []), r])
  }
  return [...byDay.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([date, rates]) => {
      let [sum, hours, lowest, highest] = [0, 0, rates[0]!, rates[0]!]
      for (const r of rates) {
        sum += r.value * hoursOf(r)
        hours += hoursOf(r)
        if (r.value < lowest.value) lowest = r
        if (r.value > highest.value) highest = r
      }
      return { date, hours, average: sum / hours, lowest, highest, block: cheapestBlock(rates, blockHours) }
    })
}

/** The cheapest gap-free run of slots lasting exactly hours (time-weighted). */
export function cheapestBlock(rates: Rate[], hours: number) {
  let best: EstimateDay['block'] = null
  for (let i = 0; i < rates.length; i++) {
    let [sum, h] = [0, 0]
    for (let j = i; j < rates.length; j++) {
      if (j > i && ms(rates[j]!.start) !== ms(rates[j - 1]!.end)) break
      sum += rates[j]!.value * hoursOf(rates[j]!)
      h += hoursOf(rates[j]!)
      if (h >= hours - 1e-9) {
        const average = sum / h
        if (!best || average < best.average) best = { start: rates[i]!.start, end: rates[j]!.end, average }
        break
      }
    }
  }
  return best
}

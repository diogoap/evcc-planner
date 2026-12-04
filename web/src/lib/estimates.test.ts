import { describe, expect, it } from 'vitest'
import type { Rate } from '../api/types'
import { cheapestBlock, estimateDays } from './estimates'

// Hourly estimates from Wed 11 Nov 22:00 to Thu 12 Nov 03:00 (Amsterdam).
const hourly = (startUtc: string, values: number[]): Rate[] =>
  values.map((value, i) => {
    const s = Date.parse(startUtc) + i * 3_600_000
    return {
      start: new Date(s).toISOString(),
      end: new Date(s + 3_600_000).toISOString(),
      value,
      estimate: true,
    }
  })

describe('estimateDays', () => {
  it('splits by local day with each day’s lowest, highest, average, and cheapest two hours', () => {
    const days = estimateDays(hourly('2026-11-11T21:00:00Z', [0.3, 0.2, 0.25, 0.22, 0.18]))
    expect(days.map((d) => d.date)).toEqual(['2026-11-11', '2026-11-12'])
    const [wed, thu] = days
    expect(wed!.hours).toBe(2)
    expect(wed!.average).toBeCloseTo(0.25)
    expect(wed!.lowest.value).toBe(0.2)
    expect(wed!.highest.value).toBe(0.3)
    // Thursday's hours: 0.25, 0.22, 0.18; the cheapest two are the last two.
    expect(thu!.block).toEqual({
      start: '2026-11-12T00:00:00.000Z',
      end: '2026-11-12T02:00:00.000Z',
      average: 0.2,
    })
  })
})

describe('cheapestBlock', () => {
  it('needs a gap-free run long enough', () => {
    const rates = [...hourly('2026-11-12T00:00:00Z', [0.1]), ...hourly('2026-11-12T02:00:00Z', [0.3, 0.3])]
    // 00:00–01:00 is cheap, but alone; only 02:00–04:00 runs two hours.
    expect(cheapestBlock(rates, 2)).toMatchObject({ start: '2026-11-12T02:00:00.000Z', average: 0.3 })
    expect(cheapestBlock(rates.slice(0, 1), 2)).toBeNull()
  })
})

import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ClimateSettings, ClimateView, HASensor, NotificationCopy } from '../api/types'

const api = vi.hoisted(() => ({
  climateSettings: vi.fn(),
  saveClimateSettings: vi.fn(),
  climate: vi.fn(),
  homeAssistantSensors: vi.fn(),
  notificationCopy: vi.fn(),
  demoClimate: vi.fn(),
}))
vi.mock('../api/client', () => ({ api }))
const store = vi.hoisted(() => ({ notify: vi.fn(), refresh: vi.fn(), state: { meta: { demo: false } } }))
vi.mock('../store', () => store)

const { default: ClimateSettingsForm } = await import('./ClimateSettingsForm.vue')

const settings: ClimateSettings = {
  climateEntity: 'climate.car_climate',
  outsideEntity: 'sensor.outside_temperature',
  heatEnabled: false,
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
}

const view = (over: Partial<ClimateView> = {}): ClimateView => ({
  settings,
  outside: { c: 1.5, at: '2026-11-10T06:30:00Z' },
  climate: {
    state: 'off',
    targetC: 18,
    minC: 16,
    maxC: 26,
    modes: ['heat_cool', 'off'],
    heatMode: 'heat_cool',
    heatC: 20,
    coolMode: 'heat_cool',
    coolC: 21,
  },
  notes: [],
  recent: [],
  ...over,
})

const sensors: HASensor[] = [
  { entityId: 'climate.car_climate', name: 'Car climate', state: 'off', unit: '', kind: 'climate' },
  { entityId: 'sensor.outside_temperature', name: 'Outside', state: '1.5', unit: '°C', kind: 'temperature' },
  { entityId: 'sensor.car_battery', name: 'Battery', state: '70', unit: '%', kind: 'battery' },
]

const copy = (setting: string, title: string): NotificationCopy => ({
  setting,
  kind: 'heat_ask',
  titlePrefix: '[EVCC Planner] ❄️',
  title,
  aiSuffix: '',
  messages: ['…'],
  buttons: ['view'],
})

describe('ClimateSettingsForm', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    store.state.meta.demo = false
    api.climateSettings.mockResolvedValue({ ...settings })
    api.climate.mockResolvedValue(view())
    api.homeAssistantSensors.mockResolvedValue(sensors)
    api.notificationCopy.mockResolvedValue([
      copy('heating', 'Heat the car?'),
      copy('coolingOn', 'Car cooling on'),
      copy('questions', 'Is this a car trip?'),
    ])
    api.saveClimateSettings.mockImplementation((s: ClimateSettings) => Promise.resolve(s))
  })

  it('loads the shared entities, both modes, and what it reads now', async () => {
    const w = mount(ClimateSettingsForm)
    await flushPromises()
    expect(w.get('#climate-title').text()).toBe('Car climate')
    expect((w.get('[data-testid=climate-climateEntity]').element as HTMLInputElement).value).toBe(
      'climate.car_climate',
    )
    expect(w.findAll('#ha-sensors-climate option').map((o) => o.attributes('value'))).toEqual([
      'climate.car_climate',
    ])
    expect(w.findAll('#ha-sensors-temperature option').map((o) => o.attributes('value'))).toEqual([
      'sensor.outside_temperature',
    ])
    // Heating's and cooling's own settings.
    expect(w.get('[data-testid=climate-heat] legend').text()).toBe('Heating')
    expect(w.get('[data-testid=climate-cool] legend').text()).toBe('Cooling')
    expect((w.get('[data-testid=heat-threshold]').element as HTMLInputElement).value).toBe('3')
    expect((w.get('[data-testid=cool-threshold]').element as HTMLInputElement).value).toBe('25')
    expect(w.get('[data-testid=heat-threshold]').attributes('max')).toBe('15')
    expect(w.get('[data-testid=cool-threshold]').attributes('min')).toBe('18')
    expect(w.get('[data-testid=climate-cool]').text()).toContain('Cool above')
    expect(w.get('[data-testid=climate-cool]').text()).toContain('Cool now')
    // Each mode's messages: only its own.
    expect(
      w.get('[data-testid=climate-heat]').find('[aria-label="What car heating\'s messages say"]').exists(),
    ).toBe(true)
    expect(
      w.get('[data-testid=climate-cool]').find('[aria-label="What car cooling\'s messages say"]').exists(),
    ).toBe(true)
    expect(w.get('[data-testid=climate-outside]').text()).toBe('1.5 °C, read 07:30')
    expect(w.get('[data-testid=climate-state]').text()).toBe('Off · set to 18 °C · 16 °C–26 °C')
    expect(w.get('[data-testid=climate-turns-on]').text()).toBe(
      'to heat: heat_cool at 20 °C · to cool: heat_cool at 21 °C',
    )
    expect(w.find('[data-testid=climate-demo]').exists()).toBe(false)
  })

  it('saves both modes, reports unsaved changes, and shows recent decisions', async () => {
    api.climate.mockResolvedValue(
      view({
        recent: [
          {
            id: 2,
            key: 'cool:manual:1',
            mode: 'cool',
            tripKey: 'manual:1',
            title: 'Office',
            departAt: '2026-11-10T06:48:00Z',
            decidedAt: '2026-11-10T06:33:00Z',
            outcome: 'skipped',
            reason: 'no outside temperature sensor (cooling needs one)',
            aboveC: 25,
          },
        ],
        notes: ['Without a car location sensor (Settings → Notifications), the car counts as home.'],
      }),
    )
    const w = mount(ClimateSettingsForm)
    await flushPromises()
    expect(w.get('[data-testid=climate-recent]').text()).toContain(
      'Cooling not on: no outside temperature sensor (cooling needs one)',
    )
    expect(w.text()).toContain('the car counts as home')
    await w.get('[data-testid=heat-enabled]').trigger('click')
    await w.get('[data-testid=heat-threshold]').setValue('1.5')
    await w.get('[data-testid=cool-enabled]').trigger('click')
    await w.get('[data-testid=cool-threshold]').setValue('27')
    await w.get('[data-testid=cool-leadMin]').setValue('10')
    await w.get('[data-testid=cool-askUnplugged]').setValue(false)
    expect(w.emitted('dirty')?.at(-1)).toEqual([true])
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(api.saveClimateSettings).toHaveBeenCalledWith({
      ...settings,
      heatEnabled: true,
      belowC: 1.5,
      coolEnabled: true,
      aboveC: 27,
      coolLeadMin: 10,
      coolAskUnplugged: false,
    })
    expect(store.notify).toHaveBeenCalledWith('Car climate settings saved')
    expect(w.emitted('dirty')?.at(-1)).toEqual([false])
  })

  it('in the demo, sets the outside temperature', async () => {
    store.state.meta.demo = true
    api.demoClimate.mockResolvedValue(view({ outside: { c: 30 } }))
    const w = mount(ClimateSettingsForm)
    await flushPromises()
    expect(w.get('[data-testid=climate-demo]').text()).toContain('Set 30 °C to try cooling')
    await w.get('[data-testid=climate-demo-outside]').setValue('30')
    await w.get('[data-testid=climate-demo-set]').trigger('click')
    await flushPromises()
    expect(api.demoClimate).toHaveBeenCalledWith({ outsideC: 30 })
    expect(w.get('[data-testid=climate-outside]').text()).toBe('30 °C')
    // Without a reading: no stand-in, and why.
    api.demoClimate.mockResolvedValue(
      view({ outside: { c: null, note: 'sensor.outside_temperature is unavailable' } }),
    )
    await w.get('button.btn:nth-of-type(2)').trigger('click')
    await flushPromises()
    expect(api.demoClimate).toHaveBeenLastCalledWith({ unavailable: true })
    expect(w.get('[data-testid=climate-outside]').text()).toBe(
      'Unknown · sensor.outside_temperature is unavailable',
    )
  })
})

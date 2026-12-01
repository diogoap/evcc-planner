<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api } from '../api/client'
import type { ClimateSettings, ClimateView, HASensor, NotificationCopy } from '../api/types'
import { outcomeText, outcomeTone, temp } from '../lib/climate'
import { clock, dateTime } from '../lib/format'
import { useUnsaved } from '../lib/unsaved'
import { notify, refresh, state } from '../store'
import ClimateModeFields from './ClimateModeFields.vue'
import SaveBar from './SaveBar.vue'

const settings = ref<ClimateSettings | null>(null)
const emit = defineEmits<{ dirty: [dirty: boolean] }>()
const unsaved = useUnsaved(settings)
watch(unsaved.dirty, (d) => emit('dirty', d))
const view = ref<ClimateView | null>(null)
const sensors = ref<HASensor[]>([])
const copy = ref<NotificationCopy[]>([])
const saving = ref(false)
const error = ref('')
// Demo mode: the outside temperature to set.
const demoOutside = ref(1)

const climates = computed(() => sensors.value.filter((s) => s.kind === 'climate'))
const temperatures = computed(() => sensors.value.filter((s) => s.kind === 'temperature'))
const heatCopy = computed(() =>
  copy.value.filter((x) => x.setting === 'heating' || x.setting === 'heatingOn'),
)
const coolCopy = computed(() =>
  copy.value.filter((x) => x.setting === 'cooling' || x.setting === 'coolingOn'),
)

const outsideNow = computed(() => {
  const o = view.value?.outside
  if (!o || o.c == null) return 'Unknown'
  return `${temp(o.c)}${o.at ? `, read ${clock(o.at)}` : ''}`
})

const climateNow = computed(() => {
  const c = view.value?.climate
  if (!c || (!c.state && !c.error)) return ''
  if (c.error && !c.state) return c.error
  const parts = [c.state === 'off' ? 'Off' : `On (${c.state})`]
  if (c.targetC != null) parts.push(`set to ${temp(c.targetC)}`)
  if (c.minC && c.maxC) parts.push(`${temp(c.minC)}–${temp(c.maxC)}`)
  return parts.join(' · ')
})

// What turning it on would send, to heat and to cool.
const turnsOn = computed(() => {
  const c = view.value?.climate
  if (!c) return ''
  const parts = []
  if (c.heatMode && c.heatC != null) parts.push(`to heat: ${c.heatMode} at ${temp(c.heatC)}`)
  if (c.coolMode && c.coolC != null) parts.push(`to cool: ${c.coolMode} at ${temp(c.coolC)}`)
  return parts.join(' · ')
})

async function loadView() {
  try {
    view.value = await api.climate()
  } catch (e) {
    error.value = (e as Error).message
  }
}

onMounted(async () => {
  try {
    settings.value = await api.climateSettings()
    unsaved.mark()
  } catch (e) {
    error.value = (e as Error).message
    return
  }
  const [, s, c] = await Promise.allSettled([loadView(), api.homeAssistantSensors(), api.notificationCopy()])
  if (s.status === 'fulfilled') sensors.value = s.value
  if (c.status === 'fulfilled') copy.value = c.value
})

async function save() {
  const s = settings.value
  if (!s) return
  saving.value = true
  error.value = ''
  try {
    settings.value = await api.saveClimateSettings(s)
    unsaved.mark()
    notify('Car climate settings saved')
    await loadView()
    refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

async function demo(input: { outsideC?: number; unavailable?: boolean; climateOff?: boolean }) {
  error.value = ''
  try {
    view.value = await api.demoClimate(input)
    refresh()
  } catch (e) {
    error.value = (e as Error).message
  }
}
</script>

<template>
  <section class="card" aria-labelledby="climate-title">
    <div id="climate-title" class="card-title">Car climate</div>
    <div v-if="error" class="banner tone-bad" role="alert">{{ error }}</div>
    <form v-if="settings" class="stack gap-4" @submit.prevent="save">
      <div class="stack gap-3">
        <p class="small m-0">
          Before each trip that leaves from home, turns on the car's climate in Home Assistant: to heat when
          it's cold outside, or to cool when it's hot, by itself or after you confirm on the phone.
        </p>
        <div class="form-grid">
          <label class="field">
            Car climate
            <input
              v-model.trim="settings.climateEntity"
              list="ha-sensors-climate"
              placeholder="climate.car_climate"
              aria-describedby="hint-climateEntity"
              data-testid="climate-climateEntity"
            />
            <span id="hint-climateEntity" class="field-hint">
              The car's Home Assistant climate entity, for heating and cooling.
            </span>
          </label>
          <label class="field">
            Outside temperature sensor
            <input
              v-model.trim="settings.outsideEntity"
              list="ha-sensors-temperature"
              placeholder="sensor.outside_temperature"
              aria-describedby="hint-outsideEntity"
              data-testid="climate-outsideEntity"
            />
            <span id="hint-outsideEntity" class="field-hint">
              Heating and cooling compare its reading with their settings. Without a reading from the last 2
              hours, a departure is skipped.
            </span>
          </label>
        </div>
      </div>

      <ClimateModeFields v-model="settings" mode="heat" :copy="heatCopy" />
      <ClimateModeFields v-model="settings" mode="cool" :copy="coolCopy" />

      <SaveBar
        :dirty="unsaved.dirty.value"
        :saving="saving"
        label="Save car climate settings"
        @discard="unsaved.discard"
      />
    </form>

    <div v-if="view" class="stack gap-2 mt-5" data-testid="climate-now">
      <div class="card-title mb-1">Now</div>
      <p v-for="n in view.notes" :key="n" class="banner tone-info small m-0" role="status">{{ n }}</p>
      <dl class="kv kv-left small">
        <dt>Outside</dt>
        <dd data-testid="climate-outside">
          {{ outsideNow }}
          <span v-if="view.outside.note" class="muted">· {{ view.outside.note }}</span>
        </dd>
        <template v-if="climateNow">
          <dt>Car climate</dt>
          <dd data-testid="climate-state" :class="{ 'text-bad': view.climate.error && !view.climate.state }">
            {{ climateNow }}
          </dd>
        </template>
        <template v-if="turnsOn">
          <dt>Turns on</dt>
          <dd data-testid="climate-turns-on">{{ turnsOn }}</dd>
        </template>
        <template v-if="view.climate.error && view.climate.state">
          <dt>Problem</dt>
          <dd class="text-bad">{{ view.climate.error }}</dd>
        </template>
      </dl>
    </div>

    <div v-if="view?.recent.length" class="mt-5">
      <div class="card-title mb-1">Recent decisions</div>
      <ul class="list-plain" data-testid="climate-recent">
        <li v-for="r in view.recent" :key="r.id" class="stack gap-1 list-row">
          <div class="row">
            <strong>{{ r.title }}</strong>
            <span class="spacer" />
            <span class="small muted">leaves {{ dateTime(r.departAt) }}</span>
          </div>
          <div
            class="small"
            :class="{ 'text-bad': outcomeTone(r) === 'bad', 'text-warn': outcomeTone(r) === 'warn' }"
          >
            {{ outcomeText(r) }}
          </div>
        </li>
      </ul>
    </div>

    <div v-if="state.meta?.demo && view" class="stack gap-2 mt-5" data-testid="climate-demo">
      <div class="card-title mb-1">Demo car</div>
      <div class="row">
        <label class="field">
          Outside
          <span class="unit">
            <input v-model.number="demoOutside" type="number" step="0.5" data-testid="climate-demo-outside" />
            °C
          </span>
        </label>
        <button
          class="btn"
          type="button"
          data-testid="climate-demo-set"
          @click="demo({ outsideC: demoOutside })"
        >
          Set outside temperature
        </button>
        <button class="btn" type="button" @click="demo({ unavailable: true })">Make it unavailable</button>
        <button class="btn" type="button" @click="demo({ climateOff: true })">Turn the climate off</button>
      </div>
      <span class="field-hint">
        Each checks car climate right away, as its job does every minute. Set 30 °C to try cooling.
      </span>
    </div>

    <datalist id="ha-sensors-climate">
      <option v-for="s in climates" :key="s.entityId" :value="s.entityId">
        {{ s.name || s.entityId }} ({{ s.state }})
      </option>
    </datalist>
    <datalist id="ha-sensors-temperature">
      <option v-for="s in temperatures" :key="s.entityId" :value="s.entityId">
        {{ s.name || s.entityId }} ({{ s.state }} {{ s.unit }})
      </option>
    </datalist>
  </section>
</template>

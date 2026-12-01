<script setup lang="ts">
import { computed } from 'vue'
import type { ClimateMode, ClimateSettings, NotificationCopy } from '../api/types'
import InfoTip from './InfoTip.vue'
import NotificationCopyList from './NotificationCopyList.vue'
import ToggleSwitch from './ToggleSwitch.vue'

// Heating's or cooling's own settings: the switch, the threshold, when, the
// target, and whether to ask first. The climate entity and the outside
// sensor are shared, in the form around it.
const settings = defineModel<ClimateSettings>({ required: true })
const props = defineProps<{
  mode: ClimateMode
  /** What this mode's phone messages say. */
  copy: NotificationCopy[]
}>()

/** One setting, under its heating or cooling name. */
function field<K extends keyof ClimateSettings>(heat: K, cool: K) {
  const key = () => (props.mode === 'cool' ? cool : heat)
  return computed({
    get: () => settings.value[key()],
    set: (v: ClimateSettings[K]) => {
      settings.value[key()] = v
    },
  })
}
const enabled = field('heatEnabled', 'coolEnabled')
const threshold = field('belowC', 'aboveC')
const leadMin = field('heatLeadMin', 'coolLeadMin')
const targetC = field('heatTargetC', 'coolTargetC')
const askPlugged = field('heatAskPlugged', 'coolAskPlugged')
const askUnplugged = field('heatAskUnplugged', 'coolAskUnplugged')

const text = computed(() =>
  props.mode === 'cool'
    ? {
        title: 'Cooling',
        name: 'Car cooling',
        lead: 'Cool the car before hot departures',
        what: "When it's hot outside, turns on the car's climate in its cooling mode (cool, else heat/cool, else auto) before each trip that leaves from home.",
        threshold: 'Cool above',
        min: 18,
        max: 40,
        verb: 'cools',
        button: 'Cool now',
        on: 'Car cooling on',
      }
    : {
        title: 'Heating',
        name: 'Car heating',
        lead: 'Heat the car before cold departures',
        what: "When it's cold outside, turns on the car's climate in its heating mode (heat, else heat/cool, else auto) before each trip that leaves from home, so it's warm and defrosted.",
        threshold: 'Heat below',
        min: -20,
        max: 15,
        verb: 'heats',
        button: 'Heat now',
        on: 'Car heating on',
      },
)
const id = (name: string) => `${props.mode}-${name}`
</script>

<template>
  <fieldset class="stack gap-3 fieldset-plain" :data-testid="`climate-${mode}`">
    <legend class="card-title mb-1">{{ text.title }}</legend>
    <div class="row items-start nowrap">
      <ToggleSwitch
        v-model="enabled"
        :label="text.name"
        :aria-describedby="id('hint')"
        :data-testid="id('enabled')"
      />
      <div class="small">
        <strong>{{ text.lead }}</strong>
        <InfoTip v-if="copy.length" :label="`What car ${text.title.toLowerCase()}'s messages say`">
          <NotificationCopyList :copies="copy" :snooze-min="30" />
        </InfoTip>
        <div :id="id('hint')" class="field-hint">
          {{ text.what }} Once per departure; the car's own timer turns it off.
        </div>
      </div>
    </div>

    <div class="form-grid">
      <label class="field">
        {{ text.threshold }}
        <span class="unit">
          <input
            v-model.number="threshold"
            type="number"
            step="0.5"
            :min="text.min"
            :max="text.max"
            required
            :aria-describedby="id('hint-threshold')"
            :data-testid="id('threshold')"
          />
          °C
        </span>
        <span :id="id('hint-threshold')" class="field-hint">The outside temperature it compares with.</span>
      </label>
      <label class="field">
        Before departure
        <span class="unit">
          <input
            v-model.number="leadMin"
            type="number"
            step="1"
            min="5"
            max="60"
            required
            :aria-describedby="id('hint-leadMin')"
            :data-testid="id('leadMin')"
          />
          min
        </span>
        <span :id="id('hint-leadMin')" class="field-hint"
          >When it turns on (or asks), before the car leaves.</span
        >
      </label>
      <label class="field">
        Target temperature
        <span class="unit">
          <input
            v-model.number="targetC"
            type="number"
            step="0.5"
            min="10"
            max="30"
            required
            :aria-describedby="id('hint-targetC')"
            :data-testid="id('targetC')"
          />
          °C
        </span>
        <span :id="id('hint-targetC')" class="field-hint">Kept within what the car's climate accepts.</span>
      </label>
    </div>

    <fieldset class="stack fieldset-plain gap-2">
      <legend class="small mb-1"><strong>Ask on the phone first</strong></legend>
      <label class="row small nowrap items-start">
        <input v-model="askPlugged" type="checkbox" :data-testid="id('askPlugged')" />
        While the car is plugged in
      </label>
      <label class="row small nowrap items-start">
        <input v-model="askUnplugged" type="checkbox" :data-testid="id('askUnplugged')" />
        While the car is unplugged (it then {{ text.verb }} from the battery)
      </label>
      <span class="field-hint">
        A question with a {{ text.button }} button, also in quiet hours, cleared after 30 minutes without an
        answer. Otherwise it turns on by itself. Needs phone notifications (Settings → Notifications), where
        <strong>{{ text.on }}</strong> also tells you each time it turns on.
      </span>
    </fieldset>
  </fieldset>
</template>

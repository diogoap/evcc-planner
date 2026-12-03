<script setup lang="ts">
import { computed } from 'vue'
import type { Tone } from '../lib/status'

// The SoC as a slim bar, for phones: the gauge's colours in a straight line.
// The charge in green, the part the next departure still needs in its status
// colour, and a tick at that departure's target.
const props = defineProps<{
  /** The SoC (0–100), or null while unknown. */
  percent: number | null
  /** The next departure's target. */
  target?: number | null
  /** The ready check's tone, for the part still to charge. */
  tone?: Tone
  /** An old reading: the charge is drawn faded. */
  stale?: boolean
  charging?: boolean
  label: string
}>()

const clamp = (v: number) => Math.min(Math.max(v, 0), 100)
const soc = computed(() => (props.percent == null ? null : clamp(props.percent)))
const need = computed(() => {
  if (soc.value == null || props.target == null || props.target <= soc.value) return null
  return { width: `${clamp(props.target)}%` }
})
const tick = computed(() => (props.target == null ? null : `${clamp(props.target)}%`))
</script>

<template>
  <div
    class="soc-bar"
    :class="{ stale, charging, unknown: soc == null }"
    role="img"
    :aria-label="label"
    data-testid="soc-bar"
  >
    <span class="bar-track">
      <span v-if="need" class="bar-need" :class="`need-${tone ?? 'muted'}`" :style="need" />
      <span v-if="soc" class="bar-fill" :style="{ width: `${soc}%` }" />
    </span>
    <span v-if="tick" class="bar-tick" :style="{ left: tick }" />
  </div>
</template>

<style scoped>
.soc-bar {
  position: relative;
  height: 10px;
}

.bar-track {
  position: absolute;
  inset: 0;
  overflow: hidden;
  border-radius: var(--radius-pill);
  background: var(--gauge-track);
}

.bar-fill,
.bar-need {
  position: absolute;
  inset-block: 0;
  left: 0;
}

.bar-fill {
  border-radius: var(--radius-pill);
  background: linear-gradient(90deg, var(--accent-ui), var(--accent));
}

.stale .bar-fill {
  opacity: 0.45;
}

.charging .bar-fill {
  animation: bar-pulse 2.4s ease-in-out infinite;
}

@keyframes bar-pulse {
  50% {
    opacity: 0.6;
  }
}

/* The part still to charge, in the ready check's colour: from the start to
   the target, under the charge, so the two meet without a gap. */
.bar-need {
  border-radius: var(--radius-pill);
  opacity: 0.55;
  background: var(--muted);
}

.need-bad {
  background: var(--bad);
}

.need-warn {
  background: var(--warn);
}

.need-info {
  background: var(--info);
}

.need-ok {
  background: var(--accent-ui);
}

/* The target: a short upright line over the bar, with a halo in the card's
   colour so it stands out on any part. */
.bar-tick {
  position: absolute;
  top: -4px;
  bottom: -4px;
  width: 3px;
  margin-left: -1.5px;
  border-radius: 2px;
  background: var(--text);
  box-shadow: 0 0 0 2px var(--surface);
}
</style>

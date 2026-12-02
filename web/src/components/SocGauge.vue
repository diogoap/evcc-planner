<script setup lang="ts">
import { computed, useId } from 'vue'
import type { Tone } from '../lib/status'

// The SoC as a 270° gauge, like the app's icon: the charge in green, the part
// the next departure still needs in its status colour, and a tick at that
// departure's target. The centre holds what the card puts in (SoC and range).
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

const id = useId()
const size = 120
const c = size / 2
const r = 50
const sweep = 270
const start = 135 // degrees from 3 o'clock, clockwise: the bottom left
const length = (2 * Math.PI * r * sweep) / 360

const clamp = (v: number) => Math.min(Math.max(v, 0), 100)
const at = (pct: number, radius = r) => {
  const a = ((start + (sweep * clamp(pct)) / 100) * Math.PI) / 180
  return { x: c + radius * Math.cos(a), y: c + radius * Math.sin(a) }
}
const from = at(0)
const to = at(100)
// The whole track; the charge and the part still to charge are dashes on it.
const track = `M ${from.x} ${from.y} A ${r} ${r} 0 1 1 ${to.x} ${to.y}`

const soc = computed(() => (props.percent == null ? null : clamp(props.percent)))
const fill = computed(() => (soc.value ? `${(length * soc.value) / 100} ${length}` : null))
const need = computed(() => {
  if (soc.value == null || props.target == null || props.target <= soc.value) return null
  const gap = (length * (clamp(props.target) - soc.value)) / 100
  return { dash: `${gap} ${length}`, offset: -(length * soc.value) / 100 }
})
const tick = computed(() => {
  if (props.target == null) return null
  const a = at(props.target, r - 9)
  const b = at(props.target, r + 9)
  return `M ${a.x} ${a.y} L ${b.x} ${b.y}`
})
</script>

<template>
  <div class="gauge" :class="{ stale, charging, unknown: soc == null }">
    <svg :viewBox="`0 0 ${size} ${size}`" role="img" :aria-label="label">
      <defs>
        <linearGradient :id="`${id}-fill`" x1="0" y1="1" x2="1" y2="0">
          <stop offset="0" class="stop-from" />
          <stop offset="1" class="stop-to" />
        </linearGradient>
      </defs>
      <path class="gauge-track" :d="track" />
      <path
        v-if="need"
        class="gauge-need"
        :class="`need-${tone ?? 'muted'}`"
        :d="track"
        :stroke-dasharray="need.dash"
        :stroke-dashoffset="need.offset"
      />
      <path v-if="fill" class="gauge-fill" :d="track" :stroke="`url(#${id}-fill)`" :stroke-dasharray="fill" />
      <template v-if="tick">
        <path class="gauge-tick-halo" :d="tick" />
        <path class="gauge-tick" :d="tick" />
      </template>
    </svg>
    <div class="gauge-centre"><slot /></div>
  </div>
</template>

<style scoped>
.gauge {
  position: relative;
  width: var(--gauge-size, 152px);
  aspect-ratio: 1;
  flex: none;
}

svg {
  display: block;
  width: 100%;
  height: 100%;
  overflow: visible;
}

path {
  fill: none;
  stroke-linecap: round;
}

.gauge-track {
  stroke: var(--gauge-track);
  stroke-width: 10;
}

.gauge-fill {
  stroke-width: 10;
}

.stop-from {
  stop-color: var(--accent-ui);
}

.stop-to {
  stop-color: var(--accent);
}

.stale .gauge-fill {
  opacity: 0.45;
}

.charging .gauge-fill {
  animation: gauge-pulse 2.4s ease-in-out infinite;
}

@keyframes gauge-pulse {
  50% {
    opacity: 0.6;
  }
}

/* The part still to charge: dashed, in the ready check's colour. */
.gauge-need {
  stroke-width: 10;
  opacity: 0.55;
  stroke: var(--muted);
}

.need-bad {
  stroke: var(--bad);
}

.need-warn {
  stroke: var(--warn);
}

.need-info {
  stroke: var(--info);
}

.need-ok {
  stroke: var(--accent-ui);
}

.gauge-tick-halo {
  stroke: var(--surface);
  stroke-width: 6;
}

.gauge-tick {
  stroke: var(--text);
  stroke-width: 2.5;
}

.gauge-centre {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
}
</style>

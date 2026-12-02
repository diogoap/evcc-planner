<script setup lang="ts">
import { computed } from 'vue'
import type { Day, DayAdvice, Target } from '../api/types'
import { adviceLabel, confidenceNames, priceBadge } from '../lib/advice'
import { dayShort, km, kwh } from '../lib/format'
import { dayLabel, dayTile, reviewText } from '../lib/status'
import AppIcon from './AppIcon.vue'

// The days at a glance: the charge each day's departures need and its
// advice. Phones show a word and an icon per day; wide screens add distance,
// energy, the first departure, and the price. Screen readers get all of it,
// in words, on every screen. Lowest prices the planner charges at (charge
// extra, or charge ahead) are highlighted, with why in `good`.
//
// A tap selects the day for the advice card; pressing and holding opens the
// day, as does the context menu (right click, the menu key, or Shift+F10).
const props = defineProps<{
  days: Day[]
  advice: DayAdvice[]
  selected?: string
  good?: Map<string, string>
  /** The trip plan's target, for days it charges later trips ahead. */
  aheadTarget?: Target | null
}>()
const emit = defineEmits<{ select: [date: string]; open: [date: string] }>()

// How long a press opens the day, and how far it may move (a scroll
// cancels it).
const holdMs = 500
const slopPx = 10
let timer: ReturnType<typeof setTimeout> | undefined
let held = false
let from = { x: 0, y: 0 }

function press(e: PointerEvent, date: string) {
  held = false
  if (e.button !== 0) return
  from = { x: e.clientX, y: e.clientY }
  clearTimeout(timer)
  timer = setTimeout(() => {
    timer = undefined
    held = true
    emit('open', date)
  }, holdMs)
}
function move(e: PointerEvent) {
  if (timer && Math.hypot(e.clientX - from.x, e.clientY - from.y) > slopPx) release()
}
function release() {
  clearTimeout(timer)
  timer = undefined
}
// The click after a hold (where the browser sends one) has opened the day
// already.
function tap(date: string) {
  release()
  if (held) {
    held = false
    return
  }
  emit('select', date)
}
// Android also sends the context menu on a long press: open only once.
function menu(date: string) {
  release()
  if (held) return
  held = true
  emit('open', date)
}

const byDate = computed(() => new Map(props.advice.map((a) => [a.date, a])))

const tiles = computed(() =>
  props.days.map((d) => {
    const a = byDate.value.get(d.date)
    const label = dayLabel(d)
    const adv = a ? adviceLabel(a, d, props.aheadTarget) : null
    const [weekday, date] = dayShort(d.date).split(' ')
    return {
      day: d,
      weekday,
      date,
      tile: dayTile(d),
      label: label.text,
      detail: label.detail,
      advice: adv,
      confidence: a?.confidence ? `, confidence ${confidenceNames[a.confidence].toLowerCase()}` : '',
      price: a ? priceBadge(a) : null,
      good: props.good?.get(d.date),
    }
  }),
)
</script>

<template>
  <div class="week" role="group" :aria-label="`Next ${days.length} days`" :style="{ '--days': days.length }">
    <button
      v-for="t in tiles"
      :key="t.day.date"
      type="button"
      class="week-day"
      :aria-pressed="selected === t.day.date"
      aria-describedby="week-hint"
      title="Tap for its advice; press and hold to open the day"
      :data-testid="`day-${t.day.date}`"
      @pointerdown="press($event, t.day.date)"
      @pointermove="move"
      @pointerup="release"
      @pointercancel="release"
      @pointerleave="release"
      @click="tap(t.day.date)"
      @contextmenu.prevent="menu(t.day.date)"
    >
      <span class="week-date"
        ><span class="week-weekday">{{ t.weekday }}</span> <span class="num">{{ t.date }}</span></span
      >
      <span class="week-charge strong" :class="`text-${t.tile.tone}`"
        ><AppIcon v-if="t.tile.icon" :name="t.tile.icon" /><span aria-hidden="true">{{ t.tile.text }}</span
        ><span class="sr-only">{{ t.label }}</span></span
      >
      <span v-if="t.detail" class="week-wide week-detail small muted num"
        ><AppIcon name="battery" />{{ t.detail }}</span
      >
      <span class="week-wide week-figures small muted num"
        ><span><AppIcon name="route" />{{ km(t.day.distanceKm) }}</span
        ><span class="sr-only">, </span><span><AppIcon name="bolt" />{{ kwh(t.day.energyKWh) }}</span></span
      >
      <span class="week-tags">
        <span
          v-if="t.advice"
          class="week-advice pill"
          :class="`tone-${t.advice.tone}`"
          :title="t.advice.text"
          data-testid="badge-advice"
          ><AppIcon :name="t.advice.icon" /><span class="week-wide">{{ t.advice.short }}</span></span
        >
        <span v-if="t.confidence" class="sr-only">{{ t.confidence }}</span>
        <span
          v-if="t.price"
          class="week-wide badge"
          :class="t.good ? 'tone-ok' : `basis-${t.price.basis}`"
          :title="t.good ? `${t.price.title}. ${t.good}` : t.price.title"
          data-testid="badge-price"
          ><AppIcon
            :name="t.good ? 'bolt' : t.price.lowest ? 'arrow-down' : 'tag'"
            :label="t.price.lowest ? 'Lowest' : undefined"
          />{{ t.price.text }}</span
        ><span v-if="t.price && t.good" class="sr-only">. {{ t.good }}</span>
        <span
          v-if="t.day.reviewCount"
          class="week-review pill tone-warn"
          :title="reviewText(t.day.reviewCount)"
          ><span aria-hidden="true">!</span
          ><span class="week-wide">{{ reviewText(t.day.reviewCount) }}</span></span
        >
      </span>
    </button>
    <span id="week-hint" class="sr-only"
      >Shows the day's advice. Press and hold, or use the context menu key, to open the day.</span
    >
  </div>
</template>

<style scoped>
.week {
  display: grid;
  grid-template-columns: repeat(var(--days, 7), minmax(0, 1fr));
  gap: 6px;
}

.week-day {
  appearance: none;
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-1);
  min-width: 0;
  padding: var(--space-3) 2px var(--space-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface);
  color: var(--text);
  font: inherit;
  cursor: pointer;
  box-shadow: var(--shadow);
  transition:
    border-color 0.15s,
    background-color 0.15s,
    box-shadow 0.15s,
    transform 0.15s;
  /* Pressing and holding opens the day: no text selection or callout. */
  user-select: none;
  -webkit-user-select: none;
  -webkit-touch-callout: none;
}

.week-day:hover {
  border-color: color-mix(in srgb, var(--control) 45%, var(--border));
}

/* The selected day: an outline in the text colour over the light grey of
   the list view's selected row. Not green, which stands for cheap prices
   and charging. */
.week-day[aria-pressed='true'],
.week-day[aria-pressed='true']:hover {
  border-color: var(--text);
  background: var(--surface-2);
  box-shadow:
    inset 0 0 0 1px var(--text),
    var(--shadow);
}

.week-day:focus-visible {
  outline: 2px solid var(--focus);
  outline-offset: 2px;
}

.week-date {
  display: flex;
  flex-direction: column;
  align-items: center;
  line-height: 1.15;
}

.week-weekday {
  font-size: 0.7rem;
  font-weight: var(--weight-semibold);
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--muted);
}

.week-date .num {
  font-size: var(--text-lg);
  font-weight: var(--weight-semibold);
  letter-spacing: -0.01em;
}

.week-charge {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  font-size: var(--text-md);
  white-space: nowrap;
  letter-spacing: -0.01em;
}

/* The advice, price, and review badges line up at the bottom of each day. */
.week-tags {
  margin-top: auto;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-1);
}

.week-advice {
  padding: 2px 6px;
}

.week-figures {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--space-2);
}

.week-figures .icon,
.week-detail .icon {
  margin-right: 2px;
  opacity: 0.8;
}

.week-review {
  position: absolute;
  top: -6px;
  right: -4px;
  padding: 0 6px;
}

@media (max-width: 719px) {
  .week-wide {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
  }
}

/* Wide screens: room for the figures, left-aligned like a small card. */
@media (min-width: 720px) {
  .week {
    gap: var(--space-2);
  }

  .week-day {
    align-items: flex-start;
    text-align: left;
    gap: 6px;
    padding: var(--space-3) var(--space-3) var(--space-3);
  }

  .week-day:hover {
    transform: translateY(-1px);
  }

  .week-date {
    flex-direction: row;
    align-items: baseline;
    gap: 6px;
  }

  .week-charge {
    font-size: var(--text-xl);
    font-weight: var(--weight-bold);
    margin-top: 2px;
  }

  .week-tags {
    align-items: flex-start;
    padding-top: var(--space-1);
  }

  .week-advice {
    gap: var(--space-1);
  }

  .week-review {
    position: static;
  }
}
</style>

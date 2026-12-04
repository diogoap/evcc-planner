<script setup lang="ts">
import { computed } from 'vue'
import type { Rate } from '../api/types'
import { estimateDays } from '../lib/estimates'
import { clock, dayShort } from '../lib/format'

// EVCC's estimated prices under the Price forecast row: each day's lowest and
// average at a glance, and in Details the highest and the cheapest two hours.
const props = defineProps<{ slots: Rate[] }>()

const days = computed(() => estimateDays(props.slots))
const eur = (v: number) => `€${v.toFixed(2)}`
// A day the estimates only partly cover (the first and the last).
const partial = (hours: number) => hours < 23
</script>

<template>
  <div v-if="days.length" class="panel small stack gap-3" data-testid="price-forecast">
    <div>
      <div class="strong">
        Estimated prices · {{ dayShort(days[0]!.date) }} – {{ dayShort(days[days.length - 1]!.date) }}
      </div>
      <div class="muted">Per kWh, incl. VAT · estimates, not published prices</div>
    </div>
    <ul class="list-plain forecast-days" aria-label="Lowest estimated price per day">
      <!-- The spaces keep the words apart for screen readers; the grid ignores them. -->
      <li v-for="d in days" :key="d.date">
        <span class="muted">{{ dayShort(d.date) }}{{ partial(d.hours) ? '*' : '' }}</span
        >{{ ' ' }} <strong class="num">~{{ eur(d.lowest.value) }}</strong
        >{{ ' ' }}
        <span class="muted">at {{ clock(d.lowest.start) }}</span>
      </li>
    </ul>
    <p v-if="days.some((d) => partial(d.hours))" class="muted m-0">* Part of the day only.</p>
    <details data-testid="price-forecast-details">
      <summary>Details</summary>
      <div class="forecast-table mt-2" tabindex="0" role="region" aria-label="Estimated prices per day">
        <table class="table">
          <thead>
            <tr>
              <th scope="col">Day</th>
              <th scope="col">Lowest</th>
              <th scope="col">Average</th>
              <th scope="col">Highest</th>
              <th scope="col">Cheapest 2 h</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="d in days" :key="d.date">
              <td class="keep">{{ dayShort(d.date) }}</td>
              <td class="num keep">{{ eur(d.lowest.value) }} {{ clock(d.lowest.start) }}</td>
              <td class="num">{{ eur(d.average) }}</td>
              <td class="num keep">{{ eur(d.highest.value) }} {{ clock(d.highest.start) }}</td>
              <td class="num keep">
                <template v-if="d.block"
                  >{{ clock(d.block.start) }}–{{ clock(d.block.end) }} {{ eur(d.block.average) }}</template
                >
                <template v-else>—</template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="muted m-0 mt-2">
        From EVCC's planner forecast, checked against your published prices. They are estimates: the planner
        never treats them as published prices.
      </p>
    </details>
  </div>
</template>

<style scoped>
/* The days side by side, each with its lowest price and time. */
.forecast-days {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3) var(--space-5);
}

.forecast-days li {
  display: grid;
  gap: 2px;
}

.forecast-days strong {
  font-size: var(--text-base);
}

/* Narrow phones: the table scrolls inside the panel, not the page. Zero
   width with a full minimum keeps its width from widening the panel. */
.forecast-table {
  overflow-x: auto;
  width: 0;
  min-width: 100%;
}

.forecast-table td,
.forecast-table th {
  padding: 6px var(--space-3) 6px 0;
}

.forecast-table .keep {
  white-space: nowrap;
}
</style>

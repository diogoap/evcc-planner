<script setup lang="ts">
import type { WeatherOutlook, WeatherOutlookDay } from '../api/types'
import { dateTime, dayShort } from '../lib/format'

// KNMI's outlook in the KNMI section: its summary, and in Details each day's
// sun, rain, temperature, and wind.
defineProps<{ weather: WeatherOutlook }>()

// KNMI gives a low and a high estimate; one number when they agree.
function range(lo: number | null, hi: number | null) {
  if (lo == null && hi == null) return '—'
  if (lo == null || hi == null || Math.round(lo) === Math.round(hi)) return `${Math.round((lo ?? hi)!)}`
  return `${Math.round(lo)}–${Math.round(hi)}`
}

const pct = (v: number | null) => (v == null ? '—' : `${v}%`)

function rain(d: WeatherOutlookDay) {
  const mm = d.precipMaxMm ? ` · ${range(d.precipMinMm, d.precipMaxMm)} mm` : ''
  return pct(d.precipChancePct) + mm
}

function temp(d: WeatherOutlookDay) {
  return `${range(d.tempMinLowC, d.tempMinHighC)} / ${range(d.tempMaxLowC, d.tempMaxHighC)}`
}

function wind(d: WeatherOutlookDay) {
  return [d.windDir, d.windBft ?? ''].join(' ').trim() || '—'
}
</script>

<template>
  <div class="panel small stack gap-3" data-testid="weather-outlook">
    <div>
      <div class="strong">
        Weather outlook · {{ weather.days.length }} {{ weather.days.length === 1 ? 'day' : 'days' }}
        <template v-if="weather.days.length">from {{ dayShort(weather.days[0].date) }}</template>
      </div>
      <div class="muted">
        <template v-if="weather.issuedAt">Issued {{ dateTime(weather.issuedAt) }} · </template>fetched
        {{ dateTime(weather.fetchedAt) }}
      </div>
    </div>
    <p v-if="weather.summary" class="m-0">{{ weather.summary }}</p>
    <details v-if="weather.days.length || weather.longRange" data-testid="weather-outlook-details">
      <summary>Details</summary>
      <div class="stack gap-2 mt-2">
        <div v-if="weather.days.length" class="weather-table">
          <table class="table">
            <thead>
              <tr>
                <th scope="col">Day</th>
                <th scope="col">Sun</th>
                <th scope="col">Rain</th>
                <th scope="col">Min / max °C</th>
                <th scope="col">Wind (Bft)</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="d in weather.days" :key="d.date">
                <td class="keep">{{ dayShort(d.date) }}</td>
                <td class="num">{{ pct(d.sunshinePct) }}</td>
                <td class="num">{{ rain(d) }}</td>
                <td class="num keep">{{ temp(d) }}</td>
                <td class="keep">{{ wind(d) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="muted m-0">Sun: share of the possible sunshine. Rain: the chance of rain.</p>
        <p v-if="weather.longRange" class="m-0">Later: {{ weather.longRange }}</p>
      </div>
    </details>
  </div>
</template>

<style scoped>
/* Narrow phones: the table scrolls inside the panel, not the page. */
.weather-table {
  overflow-x: auto;
}

.weather-table td,
.weather-table th {
  padding: 6px var(--space-3) 6px 0;
}

/* A day, a temperature, or a wind on one line. */
.weather-table .keep {
  white-space: nowrap;
}
</style>

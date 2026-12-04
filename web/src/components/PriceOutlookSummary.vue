<script setup lang="ts">
import { computed } from 'vue'
import type { OutlookPrice, PriceOutlook } from '../api/types'
import { dateTime, dayShort } from '../lib/format'

// The weekly price outlook in the Tibber section: its prices at a glance,
// and in Details where each comes from in the article.
const props = defineProps<{ outlook: PriceOutlook }>()

const levelText: Record<string, string> = {
  cheapest: 'cheapest',
  cheap: 'cheap',
  average: 'average',
  expensive: 'expensive',
  most_expensive: 'most expensive',
}
const trendText: Record<string, string> = {
  rising: 'rising',
  falling: 'falling',
  stable: 'about the same',
  mixed: 'mixed',
}
const confidenceText = ['', 'low', 'medium', 'high']

const eur = (p: OutlookPrice) => `€${p.eurPerKWh.toFixed(3)}`
// The days the article says something about: a price, a level, or both.
const days = computed(() => props.outlook.days.filter((d) => d.price || levelText[d.level]))
const isWeb = computed(() => /^https?:\/\//.test(props.outlook.sourceUrl))
</script>

<template>
  <div class="panel small stack gap-3" data-testid="price-outlook">
    <div>
      <div class="strong">
        Weekly price outlook · {{ dayShort(outlook.validFrom) }} – {{ dayShort(outlook.validTo) }}
      </div>
      <div class="muted">Fetched {{ dateTime(outlook.fetchedAt) }} · {{ outlook.extraction }}</div>
    </div>
    <ul v-if="outlook.weekly.price || days.length" class="list-plain outlook-prices" aria-label="Prices">
      <!-- The spaces keep the words apart for screen readers; the grid ignores them. -->
      <li v-if="outlook.weekly.price">
        <span class="muted">Week</span>{{ ' ' }} <strong class="num">{{ eur(outlook.weekly.price) }}</strong
        >{{ ' ' }}
        <span class="muted">average</span>
      </li>
      <li v-for="d in days" :key="d.date">
        <span class="muted">{{ dayShort(d.date) }}</span
        >{{ ' ' }}
        <strong v-if="d.price" class="num">{{ eur(d.price) }}</strong>
        <strong v-else>{{ levelText[d.level] }}</strong>
        <template v-if="d.price && levelText[d.level]"
          >{{ ' ' }}<span class="muted">{{ levelText[d.level] }}</span></template
        >
      </li>
    </ul>
    <p v-else class="muted m-0">This report has no prices.</p>
    <p v-if="outlook.weekly.price || days.some((d) => d.price)" class="muted m-0">Per kWh, incl. VAT.</p>
    <details data-testid="price-outlook-details">
      <summary>Details</summary>
      <div class="stack gap-2 mt-2">
        <p v-if="outlook.weekly.summary" class="muted m-0">{{ outlook.weekly.summary }}</p>
        <p class="m-0">
          <template v-if="trendText[outlook.weekly.trend]"
            >Compared with last week: {{ trendText[outlook.weekly.trend] }} ·
          </template>
          Confidence: {{ confidenceText[outlook.confidence] ?? '—' }} (how much the article puts in numbers)
        </p>
        <ul class="list-indent">
          <li v-if="outlook.weekly.price">
            Week: {{ eur(outlook.weekly.price) }}/kWh incl. VAT — {{ outlook.weekly.price.detail }}
            <span class="muted">(“{{ outlook.weekly.price.quote }}”)</span>
          </li>
          <li v-for="d in outlook.days" :key="d.date">
            {{ dayShort(d.date) }}:
            <template v-if="d.price"
              >{{ eur(d.price) }}/kWh incl. VAT ({{ d.price.provenance }}) — {{ d.price.detail }}
              <span class="muted">(“{{ d.price.quote }}”)</span></template
            >
            <template v-else>no price · {{ levelText[d.level] ?? 'no level' }}</template>
          </li>
        </ul>
        <details v-if="outlook.warnings.length">
          <summary>
            {{ outlook.warnings.length }} {{ outlook.warnings.length === 1 ? 'value' : 'values' }} dropped
            during validation
          </summary>
          <ul class="list-indent my-1">
            <li v-for="w in outlook.warnings" :key="w" class="muted">{{ w }}</li>
          </ul>
        </details>
        <p v-if="isWeb" class="m-0">
          Source: <a :href="outlook.sourceUrl" target="_blank" rel="noopener">{{ outlook.sourceUrl }}</a>
        </p>
      </div>
    </details>
  </div>
</template>

<style scoped>
/* The prices side by side, each with its day above and its level below. */
.outlook-prices {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3) var(--space-5);
}

.outlook-prices li {
  display: grid;
  gap: 2px;
}

.outlook-prices strong {
  font-size: var(--text-base);
}

.panel a {
  overflow-wrap: anywhere;
}
</style>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { RouterLink } from 'vue-router'
import type { Plan, SendOption, SoCSource, Status } from '../api/types'
import { historyLink } from '../lib/activity'
import { climateLine, temp } from '../lib/climate'
import { ago, clock, dateTime, dayShort, duration, km, kw, kwh, localDate, pct, price } from '../lib/format'
import {
  aheadText,
  blockLabel,
  chargesAhead,
  climateLabel,
  controlLabel,
  locationLabel,
  readyHeadline,
} from '../lib/status'
import { runAIPlan } from '../store'
import AppIcon from './AppIcon.vue'
import InfoTip from './InfoTip.vue'
import SendPlanButton from './SendPlanButton.vue'
import SocGauge from './SocGauge.vue'

// The ready check: will the car be ready for its next departure? The SoC and
// range, the next departure and what it needs, what the planner does about
// it, and the energy now. Where each SoC reading comes from is under
// Settings → Connections (and in the SoC's tooltip).
const props = defineProps<{ plan: Plan; status: Status | null; canSend: boolean }>()
const emit = defineEmits<{ send: [option?: SendOption]; resume: []; cancel: [id: number] }>()

const sourceName: Record<SoCSource, string> = { evcc: 'EVCC', homeassistant: 'Home Assistant' }

const soc = computed(() => props.plan.soc)
const next = computed(() => props.plan.next)
// Car climate: the next departure's decision, or when it would heat or
// cool, with the temperature inside the car.
const climatePlan = computed(() =>
  climateLine(props.status?.climateSummary, props.plan.next, props.status?.climate?.currentC),
)
const fromHA = computed(() => soc.value.source === 'homeassistant')
// Each source's reading and its age, for the tooltip.
const sources = computed(() =>
  [
    soc.value.source && soc.value.observedAt
      ? `${sourceName[soc.value.source]}: ${pct(soc.value.percent)} · ${ago(soc.value.observedAt, props.plan.now)}`
      : '',
    ...soc.value.other.map(
      (o) => `${sourceName[o.source]}: ${pct(o.percent)} · ${ago(o.observedAt, props.plan.now)}`,
    ),
  ]
    .filter(Boolean)
    .join('\n'),
)

// Unplugged, plugged in, or charging.
const connection = computed(() => {
  const s = props.status
  if (s?.charging) return { text: `Charging ${kw(s.chargePowerW)}`, tone: 'ok', icon: 'bolt' as const }
  if (s?.connected) return { text: 'Plugged in', tone: 'info', icon: 'plug' as const }
  return { text: 'Unplugged', tone: 'muted', icon: 'plug' as const }
})
const location = computed(() => (props.status?.location ? locationLabel(props.status.location) : null))
const climate = computed(() => (props.status?.climate ? climateLabel(props.status.climate) : null))
// The climate badge's tooltip: mode, target, and inside temperature.
const climateTitle = computed(() => {
  const c = props.status?.climate
  if (!c) return ''
  const parts = [`Car climate from Home Assistant: ${c.mode}`]
  if (c.mode !== 'off' && c.targetC != null) parts.push(`set to ${temp(c.targetC)}`)
  if (c.currentC != null) parts.push(`${temp(c.currentC)} inside`)
  return `${parts.join(', ')}; since ${dateTime(c.since)}`
})

const headline = computed(() => readyHeadline(next.value, props.status, props.plan.now))
// The gauge in words: the SoC and the next departure's target.
const gaugeLabel = computed(() => {
  const now = soc.value.known ? `State of charge ${pct(soc.value.percent)}` : 'State of charge unknown'
  return next.value ? `${now}; the next departure needs ${next.value.targetSoc}%` : now
})
// "School drop-off, at School by 08:15 · then Office visit"
const tripLine = computed(() => {
  const b = next.value
  if (!b) return ''
  const later = b.titles.slice(1)
  return `${b.firstTitle}, at ${b.firstDestination} by ${clock(b.firstArriveAt)}${later.length ? ` · then ${later.join(', ')}` : ''}`
})
// What charging the departure still needs, or why it can't make it.
const chargeLine = computed(() => {
  const b = next.value
  if (!b) return null
  if (b.status === 'charge')
    return { text: `${kwh(b.chargeKWh)} to charge, about ${duration(b.chargeMinutes)}`, tone: 'muted' }
  const label = blockLabel(b)
  return label.tone === 'bad' ? { text: label.text, tone: 'bad' } : null
})

const control = computed(() => controlLabel(props.plan.control, !!props.status?.connected))
// Later trips the target charges ahead (the rules', or the AI's).
const ahead = computed(() =>
  chargesAhead(props.plan.control.mode) && !props.plan.control.paused
    ? (props.plan.control.target?.ahead ?? [])
    : [],
)
const aiTarget = computed(() => props.plan.control.target?.source === 'ai' && !props.plan.control.paused)
const aiReason = computed(() => (aiTarget.value ? props.plan.control.target?.reason : '') || '')
// A note about the AI plan in use (say, it was made for another trip).
const aiInfo = computed(() => (props.plan.ai?.inUse && props.plan.ai.note) || '')
// Kept behind the info button so the card stays short, also in AI mode.
const details = computed(
  () => ahead.value.length > 0 || !!aiReason.value || !!aiInfo.value || props.plan.advice.autoApply,
)
// When the AI plan was made, short enough for Run AI now to fit beside it:
// the time alone today, the weekday and time this past week, else the date.
function madeAt(at: string) {
  const day = (v: string) => Date.parse(`${localDate(v)}T12:00:00Z`) / 86_400_000
  const daysAgo = Math.round(day(props.plan.now) - day(at))
  if (daysAgo === 0) return clock(at)
  if (daysAgo > 0 && daysAgo < 7) return `${dayShort(localDate(at)).split(' ')[0]} ${clock(at)}`
  return dateTime(at)
}
const aiRunning = ref(false)
async function runAI() {
  aiRunning.value = true
  await runAIPlan()
  aiRunning.value = false
}
const adjustments = computed(() => props.plan.advice.adjustments.filter((a) => a.status === 'active'))
</script>

<template>
  <section class="card ready" aria-labelledby="ready-title" data-testid="ready-card">
    <div class="card-title">
      <span id="ready-title">{{ status?.vehicleTitle || 'Vehicle' }}</span>
      <span class="row gap-1">
        <span
          v-if="climate"
          class="pill normal-case"
          :class="`tone-${climate.tone}`"
          :title="climateTitle"
          data-testid="climate"
          ><AppIcon :name="climate.icon" />{{ climate.text }}</span
        >
        <span
          v-if="location"
          class="pill normal-case"
          :class="`tone-${location.tone}`"
          :title="`Car location from Home Assistant${status?.location ? ` since ${dateTime(status.location.since)}` : ''}`"
          data-testid="location"
          ><AppIcon :name="location.icon" />{{ location.text }}</span
        >
        <span class="pill normal-case" :class="`tone-${connection.tone}`" data-testid="connection"
          ><AppIcon :name="connection.icon" />{{ connection.text }}</span
        >
      </span>
    </div>

    <div class="ready-hero">
      <SocGauge
        class="ready-gauge"
        :percent="soc.known ? soc.percent : null"
        :target="next?.targetSoc"
        :tone="headline.tone"
        :stale="soc.stale"
        :charging="!!status?.charging"
        :label="gaugeLabel"
      >
        <div v-if="soc.known" class="gauge-readout" :title="sources">
          <span class="big" data-testid="soc">{{ pct(soc.percent) }}</span>
          <span v-if="soc.rangeKm != null" class="gauge-range muted" data-testid="soc-range"
            >{{ km(soc.rangeKm) }} range</span
          >
          <span v-else class="gauge-range muted" data-testid="soc-range">Range: not reported</span>
        </div>
        <span v-else class="big muted">—</span>
      </SocGauge>

      <div class="ready-next">
        <div class="ready-headline">
          <span class="ready-icon" :class="`tone-${headline.tone}`"><AppIcon :name="headline.icon" /></span>
          <p class="ready-title m-0" data-testid="ready-headline">{{ headline.text }}</p>
        </div>
        <template v-if="next">
          <p class="small muted m-0" data-testid="next-trips">{{ tripLine }}</p>
          <div class="row gap-2 mt-1">
            <span class="pill normal-case" data-testid="next-needs"
              ><AppIcon name="battery" />needs
              <span class="num" data-testid="next-target">{{ next.targetSoc }}%</span></span
            >
            <span
              v-if="chargeLine"
              class="small"
              :class="chargeLine.tone === 'bad' ? 'text-bad strong' : 'muted'"
              data-testid="next-charge"
              >{{ chargeLine.text }}</span
            >
          </div>
        </template>
        <p v-if="soc.known && soc.estimated && soc.projected != null" class="small muted m-0">
          ≈ {{ pct(soc.projected) }} after trips since
        </p>
        <p v-if="soc.known && soc.stale" class="small text-warn m-0" data-testid="soc-stale">
          <AppIcon name="info" />
          Last known, {{ soc.observedAt ? dateTime(soc.observedAt) : '' }}, from
          {{ fromHA ? 'Home Assistant' : 'EVCC' }}
        </p>
        <p v-if="!soc.known" class="small text-warn m-0">SoC unknown. Plug in the car so EVCC can read it.</p>
      </div>
    </div>

    <dl class="kv kv-left small ready-plan">
      <dt>Trip plans</dt>
      <dd>
        <span class="mode-line">
          <span data-testid="trip-plans">{{ control.mode }}</span>
          <!-- The details, at the end of the row: later trips the target
               includes, the AI's reason, a note about the AI plan in use, and
               whether advice plans are made automatically. -->
          <InfoTip v-if="details" large label="Trip plan details" data-testid="trip-plan-details">
            <ul v-if="ahead.length" class="list-indent m-0" data-testid="ahead">
              <li v-for="a in ahead" :key="a.tripKey">{{ aheadText(a, aiTarget) }}</li>
            </ul>
            <span v-if="aiReason" class="tip-part" data-testid="ai-reason">Why: {{ aiReason }}</span>
            <!-- A note beside an AI plan in use is information, not a warning. -->
            <span v-if="aiInfo" class="tip-part" data-testid="ai-plan-note">{{ aiInfo }}</span>
            <span v-if="plan.advice.autoApply" class="tip-part"
              ><span class="muted tip-label">Advice:</span
              ><span data-testid="auto-apply">Plans created automatically</span></span
            >
          </InfoTip>
        </span>
        <div v-if="control.detail" :class="`text-${control.tone}`" data-testid="control-detail">
          {{ control.detail }}
        </div>
        <button
          v-if="plan.control.paused"
          class="btn sm mt-2"
          type="button"
          data-testid="resume"
          @click="emit('resume')"
        >
          Resume
        </button>
      </dd>
      <template v-if="plan.ai">
        <dt>AI plan</dt>
        <!-- The target's reason is in Trip plans' details and each day's under its
             advice; the week's summary is under Settings → Advice → AI mode. -->
        <dd data-testid="ai-plan">
          <!-- Why no AI plan applies: a warning, so it stays in view. -->
          <span v-if="plan.ai.note && !plan.ai.inUse" class="block text-warn" data-testid="ai-plan-note">{{
            plan.ai.note
          }}</span>
          <span class="row gap-2">
            <span v-if="plan.ai.inUse && plan.ai.runAt" class="muted">Made {{ madeAt(plan.ai.runAt) }}</span>
            <button
              v-if="plan.ai.canRun"
              class="btn sm row-btn"
              type="button"
              :disabled="aiRunning || plan.ai.running"
              data-testid="ai-run-overview"
              @click="runAI"
            >
              {{ aiRunning || plan.ai.running ? 'Running…' : 'Run AI now' }}
            </button>
          </span>
        </dd>
      </template>
      <dt>EVCC plan</dt>
      <dd data-testid="evcc-plan">
        <template v-if="status?.plan">
          {{ Math.round(status.plan.soc) }}% by {{ dateTime(status.plan.time) }}
          <span class="muted">· {{ status.plan.setByPlanner ? 'Set by planner' : 'Set in EVCC' }}</span>
        </template>
        <template v-else>None</template>
      </dd>
      <template v-for="a in adjustments" :key="a.id">
        <dt>{{ a.kind === 'extra_plan' ? 'Extra plan' : 'Postponed' }}</dt>
        <dd data-testid="active-adjustment">
          <template v-if="a.kind === 'extra_plan' && a.plan"
            >{{ a.plan.soc }}% by {{ dateTime(a.plan.time) }}</template
          >
          <template v-else>Cheap charging paused</template>
          <span class="muted"> · restores {{ dateTime(a.expiresAt) }}</span>
          <button class="btn sm ghost row-btn" type="button" @click="emit('cancel', a.id)">End now</button>
        </dd>
      </template>
      <template v-if="climatePlan">
        <dt>Climate</dt>
        <dd
          data-testid="climate-plan"
          :class="{ 'text-bad': climatePlan.tone === 'bad', 'text-warn': climatePlan.tone === 'warn' }"
        >
          {{ climatePlan.text }}
        </dd>
      </template>
      <dt>Energy now</dt>
      <dd data-testid="energy-now">
        {{ price(status?.gridPrice) }} incl. VAT · solar {{ kw(status?.pvPowerW ?? 0) }}
        <div v-if="status && !status.reachable" class="text-bad">
          EVCC unreachable{{ status.error ? `: ${status.error}` : '' }}. Showing the last known values.
        </div>
      </dd>
    </dl>

    <div class="row ready-actions">
      <template v-if="next">
        <SendPlanButton
          :options="plan.sendOptions"
          :now="plan.now"
          :disabled="!canSend"
          @send="(o?: SendOption) => emit('send', o)"
        />
        <RouterLink class="btn" :to="{ path: '/trips', hash: `#day-${localDate(next.firstArriveAt)}` }"
          >View trips</RouterLink
        >
      </template>
      <RouterLink v-else class="btn" to="/trips">Add a trip</RouterLink>
      <RouterLink
        class="btn history-link"
        :to="historyLink('plan', 'the EVCC plan')"
        title="Plan history"
        data-testid="plan-history"
        ><AppIcon name="clock" class="history-icon" /><span class="history-label"
          >Plan history</span
        ></RouterLink
      >
    </div>
  </section>
</template>

<style scoped>
.ready {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

/* The car's name stays on one line; the badges (climate, location,
   connection) move below it when they don't fit beside it. */
.ready .card-title {
  margin-bottom: 0;
  flex-wrap: wrap;
  row-gap: var(--space-2);
}

.ready .card-title > :first-child {
  white-space: nowrap;
}

/* The gauge beside the next departure. */
.ready-hero {
  --gauge-size: 168px;
  display: flex;
  align-items: center;
  gap: var(--space-6);
  padding-block: var(--space-1) var(--space-2);
}

.gauge-readout {
  display: flex;
  flex-direction: column;
  align-items: center;
  /* Clear of the gauge's opening at the bottom. */
  padding-top: var(--space-1);
}

.gauge-range {
  font-size: var(--text-xs);
  font-weight: var(--weight-medium);
  margin-top: 2px;
}

.ready-next {
  display: grid;
  gap: var(--space-1);
  min-width: 0;
  flex: 1;
}

.ready-headline {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
  margin-bottom: var(--space-1);
}

.ready-title {
  font-size: var(--text-xl);
  font-weight: var(--weight-semibold);
  line-height: 1.25;
  letter-spacing: -0.01em;
  padding-top: 3px;
  text-wrap: balance;
}

/* The status at a glance: a tinted square icon before the headline. */
.ready-icon {
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  border-radius: var(--radius-sm);
  flex: none;
}

.ready-icon .icon {
  width: 18px;
  height: 18px;
  stroke-width: 2.5;
}

/* Phones: a smaller gauge, no room around it, beside the departure. */
@media (max-width: 560px) {
  .ready-hero {
    --gauge-size: 112px;
    gap: var(--space-3);
    padding-block: 0;
  }

  .gauge-readout .big {
    font-size: 1.8rem;
  }

  .gauge-range {
    font-size: 0.68rem;
  }

  .ready-title {
    font-size: var(--text-lg);
    padding-top: 0;
  }

  .ready-icon {
    width: 28px;
    height: 28px;
    border-radius: 8px;
  }

  .ready-icon .icon {
    width: 15px;
    height: 15px;
  }

  .ready-headline {
    gap: var(--space-2);
  }
}

/* The smallest phones: the departure below the gauge. */
@media (max-width: 340px) {
  .ready-hero {
    flex-direction: column;
    align-items: stretch;
  }

  .ready-gauge {
    align-self: center;
  }
}

/* The trip plans' mode, with its details button at the end of the row. */
.mode-line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

/* No line height of its own around the button, so the mode lines up with
   its label. */
.mode-line .info-tip {
  display: flex;
}

.tip-label {
  margin-right: 0.3em;
}

/* Each part of the details on its own line, apart from the next. */
.tip-part {
  display: block;
}

.tip-part + .tip-part,
ul + .tip-part {
  margin-top: var(--space-2);
}

/* What the planner does about it: label and value rows, divided by
   hairlines. */
.ready-plan {
  column-gap: 0;
  row-gap: 0;
  border-top: 1px solid var(--border);
}

.ready-plan dt,
.ready-plan dd {
  padding-block: 9px;
  border-bottom: 1px solid var(--border);
}

.ready-plan dt {
  padding-right: var(--space-5);
}

.ready-plan > dt:last-of-type,
.ready-plan > dd:last-of-type {
  border-bottom: none;
}

/* With the card stretched beside the advice, the buttons stay at the bottom. */
.ready-actions {
  margin-top: auto;
}

/* Phones: Plan history as an icon, so the buttons fit on one line. */
.history-icon {
  display: none;
}

@media (max-width: 640px) {
  .ready-actions {
    gap: 6px;
  }

  /* Phones: tighter rows, and more room for the values. */
  .ready-plan dt,
  .ready-plan dd {
    padding-block: 6px;
  }

  .ready-plan dt {
    padding-right: var(--space-3);
  }

  /* A button beside a row's text (Run AI now, End now) reaches into the
     row's padding instead of making the row taller. */
  .row-btn {
    margin-block: -5px;
  }

  .history-icon {
    display: inline;
  }

  .history-label {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
  }
}
</style>

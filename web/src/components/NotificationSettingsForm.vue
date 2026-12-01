<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { api } from '../api/client'
import type {
  NotificationCopy,
  NotificationSettings,
  NotificationVerb,
  PhoneNotification,
} from '../api/types'
import { dateTime } from '../lib/format'
import { useUnsaved } from '../lib/unsaved'
import { notify, refresh, state } from '../store'
import InfoTip from './InfoTip.vue'
import NotificationCopyList from './NotificationCopyList.vue'
import SaveBar from './SaveBar.vue'
import ToggleSwitch from './ToggleSwitch.vue'

const settings = ref<NotificationSettings | null>(null)
const emit = defineEmits<{ dirty: [dirty: boolean] }>()
const unsaved = useUnsaved(settings)
watch(unsaved.dirty, (d) => emit('dirty', d))
const phones = ref<string[]>([])
const phonesError = ref('')
const recent = ref<PhoneNotification[]>([])
// What each notification says, by the setting it belongs to.
const copy = ref<NotificationCopy[]>([])
const copyFor = (setting: string) => copy.value.filter((c) => c.setting === setting)
const saving = ref(false)
const testing = ref(false)
const error = ref('')

const toggles: {
  key:
    | 'problems'
    | 'questions'
    | 'ready'
    | 'solar'
    | 'extra'
    | 'arrival'
    | 'prices'
    | 'planSent'
    | 'extraPlan'
    | 'heatingOn'
    | 'coolingOn'
  label: string
  hint: string
}[] = [
  {
    key: 'problems',
    label: 'Charging problems',
    hint: 'Charging stopped, unplugged early, EVCC not in Smart mode while plugged in, or a trip that left below its target.',
  },
  {
    key: 'questions',
    label: 'Questions about trips',
    hint: 'Asks about calendar events marked Needs review (Count it or Not a trip), and about trips Google Routes finds no drive for.',
  },
  {
    key: 'ready',
    label: 'Ready messages',
    hint: 'Tells you when the car reached its target before a departure.',
  },
  {
    key: 'solar',
    label: 'Solar reminders',
    hint: 'Asks you to plug in when the car is home on a day whose advice is to charge extra from the sun.',
  },
  {
    key: 'extra',
    label: 'Charge extra reminders',
    hint: "Asks you to plug in before charge extra's cheap hours when the car is home.",
  },
  {
    key: 'planSent',
    label: 'Plans sent',
    hint: 'On plug-in, Automatic, and AI mode: tells you when the planner sends EVCC a plan for the next departure, once per departure (later changes to it come without a message). Outside quiet hours. With an extra plan created at the same time, only the higher target is told.',
  },
  {
    key: 'extraPlan',
    label: 'Extra plans created',
    hint: 'Tells you when an extra plan is created automatically from the advice (with automatic plans on). Outside quiet hours. With a plan sent for a trip at the same time, only the higher target is told.',
  },
  {
    key: 'prices',
    label: 'Plan changes after new prices',
    hint: 'Automatic and AI mode: when tomorrow’s prices (around 14:00) change the plan for the next trip or bring charge extra, and the car is unplugged, asks you to plug in. Outside quiet hours.',
  },
  {
    key: 'arrival',
    label: 'Back home reminders',
    hint: 'Asks you to plug in when the car gets back home from the day’s last trip and still needs charging: for the next trip, charge ahead, or charge extra. Needs the car location sensor.',
  },
  {
    key: 'heatingOn',
    label: 'Car heating on',
    hint: 'Tells you when car climate (Settings → Climate) turns the heating on, by itself or after Heat now. Also in quiet hours, as the car is about to leave; cleared after 30 minutes.',
  },
  {
    key: 'coolingOn',
    label: 'Car cooling on',
    hint: 'Tells you when car climate (Settings → Climate) turns the cooling on, by itself or after Cool now. Also in quiet hours, as the car is about to leave; cleared after 30 minutes.',
  },
]

const verbTitles: Record<NotificationVerb, string> = {
  snooze: 'Remind later',
  skip: 'Skip trip',
  view: 'View plan',
  count: 'Count it',
  notrip: 'Not a trip',
  heat: 'Heat now',
  cool: 'Cool now',
}

const stateText: Record<PhoneNotification['state'], string> = {
  pending: 'Waiting',
  sent: 'On the phone',
  snoozed: 'Snoozed',
  retrying: 'Trying again',
  done: 'Done',
  failed: 'Failed',
}

async function loadRecent() {
  recent.value = await api.notifications().catch(() => [])
}

onMounted(async () => {
  try {
    settings.value = await api.notificationSettings()
    unsaved.mark()
  } catch (e) {
    error.value = (e as Error).message
  }
  try {
    phones.value = await api.phones()
  } catch (e) {
    phonesError.value = (e as Error).message
  }
  copy.value = await api.notificationCopy().catch(() => [])
  await loadRecent()
})

function togglePhone(p: string, on: boolean) {
  const s = settings.value
  if (!s) return
  s.phones = on ? [...s.phones.filter((x) => x !== p), p] : s.phones.filter((x) => x !== p)
}

async function save() {
  const s = settings.value
  if (!s) return
  saving.value = true
  error.value = ''
  try {
    settings.value = await api.saveNotificationSettings(s)
    unsaved.mark()
    notify('Notification settings saved')
    refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

async function sendTest() {
  testing.value = true
  try {
    await api.testNotification()
    notify('Test notification sent')
  } catch (e) {
    notify((e as Error).message, 'error')
  } finally {
    testing.value = false
    await loadRecent()
  }
}

async function press(n: PhoneNotification, verb: NotificationVerb) {
  try {
    await api.pressNotification(n.id, verb)
    notify(`${verbTitles[verb]} pressed`)
    await refresh()
  } catch (e) {
    notify((e as Error).message, 'error')
  }
  await loadRecent()
}
</script>

<template>
  <section class="card" aria-labelledby="notifications-title">
    <div id="notifications-title" class="card-title">Phone notifications</div>
    <div v-if="error" class="banner tone-bad" role="alert">{{ error }}</div>
    <form v-if="settings" class="stack gap-3" @submit.prevent="save">
      <div class="row items-start nowrap">
        <ToggleSwitch
          v-model="settings.enabled"
          label="Notifications"
          aria-describedby="hint-notify"
          data-testid="notify-enabled"
        />
        <div class="small">
          <strong>Notifications</strong>
          <InfoTip v-if="copyFor('test').length" label="What the test notification says">
            <NotificationCopyList :copies="copyFor('test')" :snooze-min="settings.snoozeMin" />
          </InfoTip>
          <div id="hint-notify" class="field-hint">
            Plug-in reminders and charging problems on your phone, through the Home Assistant Companion app.
            Buttons on them (Remind later, Skip trip) come back over Home Assistant's connection; no
            automation needed.
          </div>
        </div>
      </div>

      <fieldset class="stack fieldset-plain gap-2">
        <legend class="small mb-1"><strong>Phones</strong></legend>
        <p v-if="phonesError" class="small text-warn m-0">{{ phonesError }}</p>
        <p v-else-if="!phones.length" class="small muted m-0">
          Home Assistant has no mobile app to notify; install the Companion app and sign in.
        </p>
        <label v-for="p in phones" :key="p" class="row small">
          <input
            type="checkbox"
            :checked="settings.phones.includes(p)"
            :data-testid="`phone-${p}`"
            @change="togglePhone(p, ($event.target as HTMLInputElement).checked)"
          />
          notify.{{ p }}
        </label>
      </fieldset>

      <div class="form-grid">
        <label class="field">
          Link address
          <input
            v-model.trim="settings.linkUrl"
            placeholder="http://…:7201/"
            aria-describedby="hint-link"
            data-testid="notify-link"
          />
          <span id="hint-link" class="field-hint">
            The planner's address as your phone reaches it, for View plan. Empty leaves that button out.
          </span>
        </label>
        <label class="field">
          Car location sensor (optional)
          <input
            v-model.trim="settings.locationEntity"
            placeholder="device_tracker.car"
            aria-describedby="hint-location"
          />
          <span id="hint-location" class="field-hint">
            A Home Assistant entity that is “home” while the car is home; plug-in reminders wait while it is
            elsewhere, and the Overview shows Home or Away.
          </span>
        </label>
      </div>

      <div class="row items-start nowrap">
        <ToggleSwitch v-model="settings.early" label="Early reminders" aria-describedby="hint-early" />
        <div class="small">
          <strong>Early reminders</strong>
          <InfoTip v-if="copyFor('early').length" label="What early reminders say">
            <NotificationCopyList :copies="copyFor('early')" :snooze-min="settings.snoozeMin" />
          </InfoTip>
          <div id="hint-early" class="field-hint">
            Before the cheapest charging window of the plan, when the car is unplugged. In quiet hours, just
            before they start.
          </div>
        </div>
      </div>
      <div class="row items-start nowrap">
        <ToggleSwitch
          v-model="settings.evening"
          label="Evening reminder"
          aria-describedby="hint-evening"
          data-testid="notify-evening"
        />
        <div class="small">
          <strong>Evening reminder</strong>
          <InfoTip v-if="copyFor('evening').length" label="What the evening reminder says">
            <NotificationCopyList :copies="copyFor('evening')" :snooze-min="settings.snoozeMin" />
          </InfoTip>
          <div id="hint-evening" class="field-hint">
            An extra reminder at this time when charging is planned for tonight (for a trip or charge extra)
            and the car is unplugged, so there's time to go out and plug in. The usual reminders still come
            later if it isn't plugged in by then.
          </div>
        </div>
      </div>
      <div class="form-grid">
        <label class="field">
          Early reminder
          <span class="unit"
            ><input v-model.number="settings.earlyLeadMin" type="number" min="0" max="240" required /><span
              >min before</span
            ></span
          >
        </label>
        <label class="field">
          Evening reminder at
          <input
            v-model="settings.eveningAt"
            type="time"
            required
            :disabled="!settings.evening"
            aria-describedby="hint-evening-at"
            data-testid="notify-evening-at"
          />
          <span id="hint-evening-at" class="field-hint">Before quiet hours start.</span>
        </label>
        <label class="field">
          Urgent reminder
          <span class="unit"
            ><input v-model.number="settings.urgentLeadMin" type="number" min="0" max="240" required /><span
              >min before</span
            ></span
          >
          <span class="field-hint">Before the latest plug-in time that still reaches the trip's target.</span>
        </label>
        <label class="field">
          Snooze
          <span class="unit"
            ><input v-model.number="settings.snoozeMin" type="number" min="5" max="240" required /><span
              >min</span
            ></span
          >
          <span class="field-hint">Remind later never goes past the latest plug-in time.</span>
        </label>
        <label class="field">
          Quiet hours from
          <input v-model="settings.quietFrom" type="time" required data-testid="notify-quiet-from" />
        </label>
        <label class="field">
          Quiet hours until
          <input v-model="settings.quietTo" type="time" required data-testid="notify-quiet-to" />
        </label>
      </div>
      <div class="row items-start nowrap">
        <ToggleSwitch v-model="settings.urgentInQuiet" label="Urgent reminders in quiet hours" />
        <div class="small">
          <strong>Urgent reminders in quiet hours</strong>
          <InfoTip v-if="copyFor('urgent').length" label="What urgent reminders say">
            <NotificationCopyList :copies="copyFor('urgent')" :snooze-min="settings.snoozeMin" />
          </InfoTip>
          <div class="field-hint">On: send them anyway. Off: wait until quiet hours end.</div>
        </div>
      </div>
      <div v-for="t in toggles" :key="t.key" class="row items-start nowrap">
        <ToggleSwitch v-model="settings[t.key]" :label="t.label" />
        <div class="small">
          <strong>{{ t.label }}</strong>
          <InfoTip v-if="copyFor(t.key).length" :label="`What ${t.label.toLowerCase()} say`">
            <NotificationCopyList :copies="copyFor(t.key)" :snooze-min="settings.snoozeMin" />
          </InfoTip>
          <div class="field-hint">{{ t.hint }}</div>
          <label v-if="t.key === 'arrival'" class="row small mt-1">
            <input
              v-model="settings.arrivalInQuiet"
              type="checkbox"
              :disabled="!settings.arrival"
              data-testid="notify-arrival-quiet"
            />
            Also in quiet hours, right after the car arrives home (separate from urgent reminders)
          </label>
        </div>
      </div>
      <SaveBar
        :dirty="unsaved.dirty.value"
        :saving="saving"
        label="Save notification settings"
        @discard="unsaved.discard"
      >
        <button
          class="btn"
          type="button"
          :disabled="testing || !settings.phones.length"
          data-testid="notify-test"
          @click="sendTest"
        >
          Send test notification
        </button>
      </SaveBar>
    </form>

    <div v-if="recent.length" class="mt-5">
      <div class="card-title mb-1">Recent notifications</div>
      <ul class="list-plain" data-testid="recent-notifications">
        <li
          v-for="n in recent"
          :key="n.id"
          class="stack gap-1 list-row"
          :data-testid="`notification-${n.kind}`"
        >
          <div class="row">
            <strong>{{ n.title }}</strong>
            <span
              class="pill"
              :class="{
                'tone-warn': n.state === 'snoozed' || n.state === 'retrying',
                'tone-bad': n.state === 'failed',
              }"
            >
              {{ stateText[n.state] }}
            </span>
            <span class="spacer" />
            <span class="small muted">{{ dateTime(n.sentAt ?? n.createdAt) }}</span>
          </div>
          <div class="small">{{ n.message }}</div>
          <div v-if="n.note" class="small muted">{{ n.note }}</div>
          <div v-if="state.meta?.demo && (n.state === 'sent' || n.state === 'snoozed')" class="row">
            <span class="small muted">Demo phone:</span>
            <button
              v-for="v in n.verbs.filter((v) => v !== 'view')"
              :key="v"
              class="btn sm"
              type="button"
              @click="press(n, v)"
            >
              {{ v === 'snooze' ? `Remind in ${settings?.snoozeMin ?? 30} min` : verbTitles[v] }}
            </button>
          </div>
        </li>
      </ul>
    </div>
  </section>
</template>

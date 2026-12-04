import { expect, test, type Page } from '@playwright/test'

// Demo data at the fixed clock (Monday 9 November 2026, 19:00 Amsterdam):
// school runs on weekdays (Wednesday's drop-off skipped), an office visit on
// Tuesday, and an unplugged car at 38%: last read by EVCC at 16:45, and by
// the Home Assistant stub 20 minutes ago.

test.beforeEach(async ({ request }) => {
  const res = await request.post('/api/demo/reset', { data: {} })
  expect(res.status()).toBe(204)
})

async function shot(page: Page, name: string) {
  await page.screenshot({ path: test.info().outputPath(`${name}.png`), fullPage: true })
}

test('overview shows status, the next departure, and seven days', async ({ page, isMobile }) => {
  await page.goto('/')
  await expect(page.getByTestId('soc')).toHaveText('38%')
  await expect(page.getByTestId('soc-range')).toHaveText('122 km range')
  await expect(page.getByTestId('location')).toHaveText('Home')
  await expect(page.getByTestId('connection')).toHaveText('Unplugged')
  await expect(page.getByTestId('ready-headline')).toHaveText('Plug in by 06:36 for tomorrow 07:48')
  await expect(page.getByTestId('next-target')).toHaveText('42%')
  const tue = page.getByTestId('day-2026-11-10')
  await expect(tue).toContainText('100 km')
  await expect(tue).toContainText('18.0 kWh')
  await expect(tue).toContainText('42% by 07:48')
  await expect(page.getByTestId('day-2026-11-14')).toContainText('1 trip to review')
  // The published prices in detail, with now's price and the day's range
  // (on their own page on phones).
  if (isMobile) await page.getByTestId('bottom-nav').getByRole('link', { name: 'Charts' }).click()
  await expect(page.getByTestId('price-readout')).toHaveText(/^Now · €0\.\d\d\/kWh$/)
  await expect(page.getByTestId('price-summary')).toContainText('lowest €0.')
  // The SoC chart labels each day's driving distance.
  await expect(page.getByTestId('chart-summary')).toHaveAttribute(
    'aria-label',
    /Driving .*100 km and 18\.0 kWh on Tue 10/,
  )
  await page.goto('/trips#day-2026-11-10')
  await expect(page.getByTestId('trip-recurring:1:2026-11-10').getByTestId('departure-target')).toHaveText(
    'Needs 42% at departure',
  )
  await shot(page, 'overview')
})

test('on phones the car card is short: the plan rows open with Details, remembered', async ({
  page,
  isMobile,
}) => {
  test.skip(!isMobile, 'The short car card is for phones')
  await page.goto('/')
  // The charge as a bar under the SoC, with the next target beside it.
  await expect(page.getByTestId('soc-bar')).toHaveAttribute(
    'aria-label',
    'State of charge 38%; the next departure needs 42%',
  )
  await expect(page.getByTestId('next-target')).toHaveText('42%')
  const details = page.getByTestId('ready-details')
  await expect(details).toHaveAttribute('aria-expanded', 'false')
  await expect(page.getByTestId('evcc-plan')).toBeHidden()
  await expect(page.getByTestId('energy-now')).toBeHidden()
  await details.click()
  await expect(details).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByTestId('trip-plans')).toHaveText('Automatic')
  await expect(page.getByTestId('evcc-plan')).toHaveText('None')
  await expect(page.getByTestId('energy-now')).toBeVisible()
  await shot(page, 'overview-details')
  // Remembered on this device.
  await page.reload()
  await expect(page.getByTestId('evcc-plan')).toBeVisible()
  // The next departure opens its day on the Trips page.
  await page.getByTestId('next-link').click()
  await expect(page).toHaveURL(/\/trips#day-2026-11-10$/)
  await expect(page.getByTestId('trip-recurring:1:2026-11-10')).toBeVisible()
})

test('the week and the chart show fewer days on request; the advice still covers all seven', async ({
  page,
  isMobile,
}) => {
  await page.goto('/')
  const title = page.locator('#week-title')
  await expect(title).toHaveText('Next 7 days')
  await page.getByTestId('days-shown').selectOption('4')
  await expect(title).toHaveText('Next 4 days')
  await expect(page.getByTestId('day-2026-11-12')).toBeVisible()
  await expect(page.getByTestId('day-2026-11-13')).toHaveCount(0)
  // The advice still steps through every day, hidden ones included.
  const advice = page.getByTestId('advice-card')
  for (let i = 0; i < 6; i++) await advice.getByRole('button', { name: 'Next day' }).click()
  await expect(advice.locator('#advice-title')).toContainText("Sunday's advice")
  // Remembered on this device; the chart ends with the last day shown (on
  // its own page on phones, with the same choice).
  await page.reload()
  await expect(title).toHaveText('Next 4 days')
  if (isMobile) await page.getByTestId('bottom-nav').getByRole('link', { name: 'Charts' }).click()
  await expect(page.getByTestId('days-shown')).toHaveValue('4')
  const summary = page.getByTestId('chart-summary')
  await expect(summary).toHaveAttribute('aria-label', /on Thu 12/)
  // Prices end at Thursday's midnight; no figures for Friday itself.
  await expect(summary).toHaveAttribute('aria-label', /Estimated prices .* until Fri 13 00:00/)
  await expect(summary).not.toHaveAttribute('aria-label', /(on|for) Fri 13/)
})

test('the week shows as columns or as a list, remembered on this device', async ({
  page,
  isMobile,
  request,
}) => {
  // A past week of prices, so Tuesday's advice has something to compare with.
  expect((await request.post('/api/demo/history', { data: { low: 0.4 } })).status()).toBe(204)
  await page.goto('/')
  await expect(page.getByTestId('week-view-columns')).toHaveAttribute('aria-pressed', 'true')
  await page.getByTestId('week-view-list').click()
  // The list has every detail of the day's advice.
  const tue = page.getByTestId('day-2026-11-10')
  await expect(tue).toContainText('+8% charge')
  await expect(tue.getByTestId('badge-confidence')).toHaveText('2/3')
  await expect(tue.getByTestId('badge-sunshine')).toHaveText(/^(\d+%|–)$/)
  await expect(tue.getByTestId('badge-wind')).toContainText('Bft')
  await shot(page, 'week-list')

  await page.reload()
  await expect(page.getByTestId('week-view-list')).toHaveAttribute('aria-pressed', 'true')
  await page.getByTestId('day-2026-11-10').click()
  if (!isMobile) {
    // With every column showing, a row only picks the advice card's day;
    // the button in the last column opens the day.
    await expect(page.getByTestId('advice-card').locator('#advice-title')).toContainText("Tuesday's advice")
    await expect(page.getByTestId('day-panel')).toHaveCount(0)
    await page.getByTestId('open-2026-11-10').click()
  } else {
    // Phones stack the row, which opens the day itself.
    await expect(page.getByTestId('open-2026-11-10')).toBeHidden()
  }
  await expect(page.getByTestId('day-panel')).toContainText('Tuesday 10 November')
  await page.keyboard.press('Escape')
  await page.getByTestId('week-view-columns').click()
  await expect(page.getByTestId('day-2026-11-10').getByTestId('badge-confidence')).toHaveCount(0)
})

test('the price history shows each recorded day over the period chosen', async ({ page, isMobile }) => {
  // With the week's charts: on the Overview, or on their own page on phones.
  await page.goto(isMobile ? '/charts' : '/')
  const card = page.getByTestId('history-card')
  await card.scrollIntoViewIfNeeded()
  await expect(card.getByTestId('history-period')).toHaveValue('month')
  // Recording starts today; nothing is filled in for past days.
  await expect(card.getByTestId('history-readout')).toHaveText(
    /^Today · average €0\.\d\d\/kWh · €0\.\d\d–€0\.\d\d · wind Bft 3 · sun 20% · solar forecast \d+\.\d kWh · \d+ km, \d+\.\d kWh$/,
  )
  await expect(card.getByTestId('history-summary')).toHaveText(/· 1 day$/)
  await expect(card.getByRole('img')).toHaveAttribute(
    'aria-label',
    /lowest, average, and highest of each day/,
  )
  await expect(card).toContainText('saved since Mon 9 Nov')

  // Wind, sun, driving, energy, and the solar forecast on request; the
  // choices are remembered on this device.
  const wind = card.getByTestId('history-legend-wind')
  const driving = card.getByTestId('history-legend-driving')
  await expect(wind).toHaveAttribute('aria-pressed', 'false')
  await expect(driving).toHaveAttribute('aria-pressed', 'false')
  await expect(card.getByTestId('history-legend-energy')).toHaveAttribute('aria-pressed', 'false')
  await wind.click()
  await card.getByTestId('history-legend-sun').click()
  await driving.click()
  await card.getByTestId('history-legend-solar').click()
  await card.getByTestId('history-period').selectOption('week')
  await shot(page, 'price-history')
  await page.reload()
  await card.scrollIntoViewIfNeeded()
  await expect(card.getByTestId('history-period')).toHaveValue('week')
  await expect(wind).toHaveAttribute('aria-pressed', 'true')
  await expect(card.getByTestId('history-legend-sun')).toHaveAttribute('aria-pressed', 'true')
  await expect(driving).toHaveAttribute('aria-pressed', 'true')
  await expect(card.getByTestId('history-legend-energy')).toHaveAttribute('aria-pressed', 'false')
  await expect(card.getByTestId('history-legend-solar')).toHaveAttribute('aria-pressed', 'true')
})

test('sync the calendar from the Trips page', async ({ page }) => {
  await page.goto('/trips')
  const button = page.getByTestId('sync-calendar')
  await button.click()
  await expect(page.getByText('Calendar synced')).toBeVisible()
  await expect(button).toBeEnabled()
  // The demo calendar's trips are listed.
  await expect(page.getByText('Swimming lessons').first()).toBeVisible()
  await page.evaluate(() => window.scrollTo(0, 0))
  await page.screenshot({ path: test.info().outputPath('trips-sync.png') })
})

test('add a manual trip and keep it after reload', async ({ page }) => {
  await page.goto('/trips')
  await page.getByRole('button', { name: 'Add trip', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Add trip' })
  await dialog.getByLabel('Stop 1', { exact: true }).fill('Bouwmarkt 5, Demo Town')
  await dialog.getByLabel('Title').fill('Hardware store')
  await dialog.getByLabel('Date').fill('2026-11-15')
  await dialog.getByLabel('Arrive by').fill('10:00')
  await dialog.getByRole('button', { name: 'Save trip' }).click()
  await expect(dialog).toBeHidden()

  const sunday = page.locator('#day-2026-11-15')
  await expect(sunday).toContainText('Hardware store')
  await expect(sunday).toContainText('until 10:15')
  await page.reload()
  await expect(page.locator('#day-2026-11-15')).toContainText('Hardware store')
  await page.goto('/')
  await expect(page.getByTestId('day-2026-11-15')).not.toContainText('No trips')
})

test('a trip with more stops, reordered, then one way', async ({ page }) => {
  await page.goto('/trips')
  await page.getByRole('button', { name: 'Add trip', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Add trip' })
  await dialog.getByLabel('Stop 1', { exact: true }).fill('Supermarket 4, Demo Town')
  await dialog.getByRole('button', { name: 'Add stop' }).click()
  await dialog.getByLabel('Stop 2', { exact: true }).fill('School')
  // The school first, then the shop.
  await dialog.getByRole('button', { name: 'Move Stop 2 up' }).click()
  await expect(dialog.getByLabel('Stop 1', { exact: true })).toHaveValue('School')
  await expect(dialog.getByLabel('Arrive by (first stop)')).toBeVisible()
  await dialog.getByLabel('Title').fill('School and shopping')
  await dialog.getByLabel('Date').fill('2026-11-15')
  await dialog.getByLabel('Arrive by').fill('10:00')
  await dialog.getByLabel('Until').fill('11:00')
  await dialog.getByRole('button', { name: 'Save trip' }).click()
  await expect(dialog).toBeHidden()

  const row = page.locator('#day-2026-11-15 li', { hasText: 'School and shopping' })
  await expect(row).toContainText(
    'Leave 09:33 · until 11:00 · Home → School → Supermarket 4, Demo Town → Home',
  )
  await page.reload()
  await row.getByRole('button', { name: 'Edit' }).click()
  const edit = page.getByRole('dialog', { name: 'Edit trip' })
  // Each drive as calculated: 6 km to the school, 3 km to the shop, 3 km home.
  await expect(edit.getByTestId('route-leg')).toHaveText([
    '6.0 km · 12 min',
    '3.0 km · 8 min',
    '3.0 km · 8 min',
  ])

  // One way: drop the stops and the trip home.
  await edit.getByRole('button', { name: 'Remove End' }).click()
  await edit.getByRole('button', { name: 'Remove Stop 1' }).click()
  await expect(edit.getByLabel('Until')).toHaveCount(0)
  await expect(edit.getByTestId('route-ends-away')).toBeVisible()
  await expect(edit.getByRole('button', { name: 'Remove End' })).toBeDisabled()
  await edit.getByRole('button', { name: 'Save trip' }).click()
  await expect(edit).toBeHidden()
  await expect(row).toContainText('Leave 09:37 · Home → Supermarket 4, Demo Town · Manual')
})

test('disable one date of a recurring trip', async ({ page }) => {
  await page.goto('/trips#day-2026-11-12')
  const row = page.getByTestId('trip-recurring:2:2026-11-12')
  await row.getByRole('switch').click()
  await expect(row.getByRole('switch')).toHaveAttribute('aria-checked', 'false')
  await page.reload()
  await expect(page.getByTestId('trip-recurring:2:2026-11-12').getByRole('switch')).toHaveAttribute(
    'aria-checked',
    'false',
  )

  await page.goto('/recurring')
  const pickup = page.getByTestId('template-2')
  await expect(pickup.getByRole('button', { name: /Thu 12/ })).toHaveAttribute('aria-pressed', 'false')
  await expect(pickup.getByRole('button', { name: /Fri 13/ })).toHaveAttribute('aria-pressed', 'true')
  await shot(page, 'recurring')
})

test('schedule edits keep per-date changes', async ({ page }) => {
  // Move Friday's drop-off on the Trips page.
  await page.goto('/trips#day-2026-11-13')
  await page.getByTestId('trip-recurring:1:2026-11-13').getByRole('button', { name: 'Edit' }).click()
  const edit = page.getByRole('dialog', { name: 'Edit trip' })
  await edit.getByLabel('Arrive by').fill('08:45')
  await edit.getByRole('button', { name: 'Save this date' }).click()
  await expect(edit).toBeHidden()

  // Change the schedule's time.
  await page.goto('/recurring')
  await page.getByTestId('template-1').getByRole('button', { name: 'Edit schedule' }).click()
  const sched = page.getByRole('dialog', { name: 'Edit schedule' })
  await sched.getByLabel('Arrive by').fill('08:10')
  await sched.getByRole('button', { name: 'Save schedule' }).click()
  await expect(sched).toBeHidden()

  await page.goto('/trips')
  await expect(page.getByTestId('trip-recurring:1:2026-11-12')).toContainText('08:10')
  await expect(page.getByTestId('trip-recurring:1:2026-11-13')).toContainText('08:45')
  await expect(page.getByTestId('trip-recurring:1:2026-11-13')).toContainText('Edited')
})

test('confirm an unclear calendar trip', async ({ page }) => {
  await page.goto('/trips#day-2026-11-14')
  const day = page.locator('#day-2026-11-14')
  await expect(day).toContainText('Needs review')
  await day.getByRole('button', { name: 'Confirm car trip' }).click()
  await expect(day).not.toContainText('Needs review')
  await expect(page.getByText('Calendar events not counted as trips (1)')).toBeVisible()
})

test('calendar events without a location are shown disabled', async ({ page }) => {
  await page.goto('/trips#day-2026-11-13')
  const friday = page.locator('#day-2026-11-13')
  const piano = friday.locator('li', { hasText: 'Piano lesson' })
  await expect(piano.getByRole('switch')).toHaveAttribute('aria-checked', 'false')
  await expect(piano.getByRole('switch')).toBeDisabled()
  await expect(piano.getByTestId('disabled-reason')).toHaveText('No location')
  await expect(page.getByText('Some trips have no distance')).toHaveCount(0)
})

test('consumption in either unit, or from a Home Assistant sensor', async ({ page }) => {
  await page.goto('/settings')
  const value = page.getByTestId('setting-consumptionKWhPer100Km')
  const both = page.getByTestId('consumption-both')
  await expect(both).toHaveText('18.0 kWh/100 km · 5.6 km/kWh')
  await page.getByTestId('setting-consumptionUnit').selectOption('km_per_kwh')
  await expect(value).toHaveValue('5.56')
  await value.fill('5')
  await expect(both).toHaveText('20.0 kWh/100 km · 5.0 km/kWh')
  await page.getByRole('button', { name: 'Save settings' }).click()
  await expect(page.getByText('Settings saved')).toBeVisible()
  await page.reload()
  await expect(value).toHaveValue('5')
  await expect(page.getByTestId('setting-consumptionUnit')).toHaveValue('km_per_kwh')

  // The demo car's efficiency sensor (6.4 km/kWh): its unit comes from
  // Home Assistant, and once saved the plan uses it.
  await page.getByTestId('setting-consumptionEntity').fill('sensor.demo_car_efficiency')
  await expect(page.getByTestId('setting-consumptionEntityUnit')).toHaveValue('km_per_kwh')
  const sensor = page.getByTestId('consumption-sensor')
  await expect(sensor).toHaveText('Reads 6.4 km/kWh now: 15.6 kWh/100 km · 6.4 km/kWh. Save to use it.')
  await page.getByRole('button', { name: 'Save settings' }).click()
  await expect(sensor).toHaveText(
    'The plan uses 15.6 kWh/100 km · 6.4 km/kWh from this sensor, read 20 min ago.',
  )
  await shot(page, 'settings-consumption')
  await page.goto('/')
  await expect(page.getByTestId('day-2026-11-10')).toContainText('15.6 kWh')
})

test('settings persist and change the plan', async ({ page }) => {
  await page.goto('/settings')
  await expect(page.getByTestId('home-address')).toHaveValue('Demo Home 1, Demo Town')
  await expect(page.getByTestId('setting-chargeBufferMin')).toHaveAccessibleDescription(
    /Charging must be done this long before each departure/,
  )
  await page.getByTestId('setting-consumptionKWhPer100Km').fill('20')
  await page.getByRole('button', { name: 'Save settings' }).click()
  await expect(page.getByText('Settings saved')).toBeVisible()
  await page.reload()
  await expect(page.getByTestId('setting-consumptionKWhPer100Km')).toHaveValue('20')
  await page.goto('/')
  await expect(page.getByTestId('day-2026-11-10')).toContainText('20.0 kWh')

  await page.goto('/settings')
  await page.getByRole('link', { name: 'Places' }).click()
  await page.getByLabel('New place name').fill('Gym')
  await page.getByLabel('New place address').fill('Sportlaan 9, Demo Town')
  await page.getByRole('button', { name: 'Add place' }).click()
  await expect(page.getByText('Sportlaan 9, Demo Town')).toBeVisible()
  await shot(page, 'settings-places')
})

test('send a plan to EVCC only after confirmation', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Send plan to EVCC' }).click()
  let dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('once the car is plugged in')
  await expect(page.getByTestId('current-plan')).toHaveText('None')
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(page.getByTestId('evcc-plan')).toHaveText('None')

  // Plug in the demo car so EVCC can preview.
  await page.goto('/settings')
  await page.getByRole('link', { name: 'Connections' }).click()
  await expect(page.getByTestId('connection-Home Assistant')).toContainText(
    'SoC 38% from sensor.demo_car_battery, reported Mon 9 Nov 18:40',
  )
  await page.getByLabel('Plugged in').check()
  await page.getByRole('button', { name: 'Apply' }).click()
  await expect(page.getByText('Demo car plugged in', { exact: true })).toBeVisible()

  await page.goto('/')
  await page.getByRole('button', { name: 'Send plan to EVCC' }).click()
  dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('EVCC plans')
  await expect(page.getByTestId('plan-soc')).toHaveValue('42')
  // The car already has 42%: nothing to charge, so no cost. At 60%, what
  // EVCC's planned slots cost.
  await expect(dialog.getByTestId('preview-cost')).toHaveCount(0)
  await page.getByTestId('plan-soc').fill('60')
  await expect(dialog.getByTestId('preview-cost')).toHaveText(
    /Average €0\.\d\d\/kWh · total about €\d+\.\d\d for \d+\.\d kWh$/,
  )
  await shot(page, 'send-plan')
  await page.getByTestId('plan-soc').fill('42')
  await expect(dialog.getByTestId('preview-cost')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Confirm and send' }).click()
  await expect(page.getByText('Plan sent to EVCC: 42% by Tue 10 Nov, 07:48')).toBeVisible()
  await expect(page.getByTestId('evcc-plan')).toContainText('42% by Tue 10 Nov, 07:48')
  await expect(page.getByTestId('evcc-plan')).toContainText('Set by planner')
})

test('send a plan covering more days from the menu', async ({ page, request, isMobile }) => {
  await page.goto('/')
  const more = page.getByRole('button', { name: 'More plans: cover more days' })
  await more.click()
  await expect(more).toHaveAttribute('aria-expanded', 'true')
  // Tuesday's 100 km on one charge needs 46%; the minimum plan (42%)
  // counts on charging between the trips.
  await expect(page.getByTestId('send-option-1')).toContainText('Trips tomorrow')
  await expect(page.getByTestId('send-option-1')).toContainText('46%')
  await expect(page.getByTestId('send-option-2')).toContainText('Tomorrow and Wed 11 Nov')
  await expect(page.getByTestId('send-option-2')).toContainText('67%')
  await expect(page.getByTestId('send-option-3')).toContainText('Tomorrow to Thu 12 Nov')
  await expect(page.getByTestId('option-covered')).toHaveCount(0) // 38% covers none of them
  const box = (await page.getByTestId('send-option-1').locator('..').boundingBox())!
  expect(box.x).toBeGreaterThanOrEqual(15)
  expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width - 15)
  await shot(page, 'send-plan-menu')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('send-option-1')).toBeHidden()
  await expect(more).toBeFocused()

  await more.click()
  await page.getByTestId('send-option-2').click()
  const dialog = page.getByRole('dialog', { name: 'Send plan to EVCC — tomorrow and Wed 11 Nov' })
  await expect(page.getByTestId('plan-soc')).toHaveValue('67')
  await expect(dialog.getByTestId('plan-covers')).toContainText('Enough for 5 trips through Wed 11 Nov')
  await dialog.getByRole('button', { name: 'Confirm and send' }).click()
  await expect(
    page.getByText('Plan sent to EVCC: 67% by Tue 10 Nov, 07:48, for trips through Wed 11 Nov'),
  ).toBeVisible()
  await expect(page.getByTestId('evcc-plan')).toContainText('67% by Tue 10 Nov, 07:48')

  // On phones the plan's history is under the car card's Details.
  if (isMobile) await page.getByTestId('ready-details').click()
  await page.getByTestId('plan-history').click()
  await expect(page.locator('li.activity').first()).toContainText(
    'Sent plan 67% by Tue 10 Nov, 07:48 to EVCC, covering trips through Wed 11 Nov',
  )

  // At 70% the first two options are already covered, as in the days table.
  await request.post('/api/demo/vehicle', { data: { connected: true, soc: 70 } })
  await page.goto('/')
  await more.click()
  await expect(page.getByTestId('send-option-1').getByTestId('option-covered')).toHaveText('Covered')
  await expect(page.getByTestId('send-option-2').getByTestId('option-covered')).toHaveText('Covered')
  await expect(page.getByTestId('send-option-3').getByTestId('option-covered')).toHaveCount(0)
  await shot(page, 'send-plan-menu-covered')
  await page.getByTestId('send-option-1').click()
  await expect(page.getByRole('dialog')).toContainText('The current charge already covers these trips')
})

test('automatic plans follow the car and pause for a chosen plan', async ({ page, isMobile }) => {
  await page.goto('/')
  await expect(page.getByTestId('trip-plans')).toHaveText('Automatic')
  await expect(page.getByTestId('control-detail')).toHaveText(
    'Sends 42% by Tue 10 Nov, 07:48 when plugged in.',
  )
  await expect(page.getByTestId('evcc-plan')).toHaveText('None')

  await page.goto('/settings')
  await page.getByRole('link', { name: 'Connections' }).click()
  await page.getByLabel('Plugged in').check()
  // Below the 42% target: at 42% or more the charge already covers it.
  await page.getByTestId('demo-soc').fill('30')
  await page.getByRole('button', { name: 'Apply' }).click()
  await expect(page.getByText('Demo car plugged in', { exact: true })).toBeVisible()

  await page.goto('/')
  await expect(page.getByTestId('evcc-plan')).toContainText('42% by Tue 10 Nov, 07:48')
  await expect(page.getByTestId('evcc-plan')).toContainText('Set by planner')
  if (isMobile) await page.getByTestId('ready-details').click()
  await page.getByTestId('plan-history').click()
  const sent = page.locator('li.activity').first()
  await expect(sent).toContainText('Car plugged in: sent plan 42% by Tue 10 Nov, 07:48 to EVCC')
  await expect(sent).toContainText('Automation')

  // A plan sent by hand pauses automatic plans; Resume hands it back.
  await page.goto('/')
  await page.getByRole('button', { name: 'Send plan to EVCC' }).click()
  await page.getByTestId('plan-soc').fill('60')
  await page.getByRole('dialog').getByRole('button', { name: 'Confirm and send' }).click()
  await expect(page.getByTestId('trip-plans')).toHaveText('Automatic · paused')
  await expect(page.getByTestId('control-detail')).toContainText('chosen plan (60% by Tue 10 Nov, 07:48)')
  await shot(page, 'automatic-paused')
  page.once('dialog', (d) => d.accept())
  await page.getByTestId('resume').click()
  await expect(page.getByText('Automatic plans resumed')).toBeVisible()
  await expect(page.getByTestId('trip-plans')).toHaveText('Automatic')
  await expect(page.getByTestId('evcc-plan')).toContainText('42% by Tue 10 Nov, 07:48')

  // The mode lives in Settings → Charging.
  await page.goto('/settings')
  await page.getByRole('link', { name: 'Charging', exact: true }).click()
  await expect(page.getByTestId('trip-plans-automatic')).toBeChecked()
  await expect(page.getByTestId('planning-status')).toContainText('Target 42% by Tue 10 Nov, 07:48.')
  await shot(page, 'settings-planning')
  await page.getByTestId('trip-plans-manual').check()
  await page.getByRole('button', { name: 'Save settings' }).click()
  await expect(page.getByText('Settings saved')).toBeVisible()
  await page.goto('/')
  await expect(page.getByTestId('trip-plans')).toHaveText('Send manually')
})

test('connection settings are edited in the UI and kept', async ({ page }) => {
  await page.goto('/settings')
  await page.getByRole('link', { name: 'Connections' }).click()
  const form = page.getByRole('region', { name: 'Connection settings' })
  await expect(form.getByTestId('connection-evccUrl')).toHaveValue('http://127.0.0.1:7070')
  await expect(form.getByTestId('connection-group-Google Routes')).toContainText(
    'GOOGLE_MAPS_API_KEY: not set',
  )

  await form.getByTestId('connection-haPollIntervalMin').fill('5')
  await form.getByTestId('connection-haSocEntity').fill('sensor.demo_car_battery')
  await form.getByTestId('save-connections').click()
  await expect(page.getByText('Connection settings saved')).toBeVisible()
  await expect(page.getByTestId('connection-Home Assistant')).toContainText('sensor.demo_car_battery')

  await page.reload()
  await page.getByRole('link', { name: 'Connections' }).click()
  await expect(form.getByTestId('connection-haPollIntervalMin')).toHaveValue('5')
  await expect(form.getByTestId('connection-haSocEntity')).toHaveValue('sensor.demo_car_battery')
  await shot(page, 'connection-settings')

  await page.goto('/activity')
  await expect(page.locator('li.activity').first()).toContainText(
    'Changed connection settings: Home Assistant poll interval, Home Assistant SoC sensor',
  )
})

test('installable as an app: manifest and icons', async ({ page, request }) => {
  await page.goto('/')
  await expect(page.locator('link[rel="manifest"]')).toHaveAttribute('href', '/manifest.webmanifest')
  await expect(page.locator('link[rel="apple-touch-icon"]')).toHaveAttribute('href', '/apple-touch-icon.png')
  const res = await request.get('/manifest.webmanifest')
  expect(res.headers()['content-type']).toContain('application/manifest+json')
  const manifest = await res.json()
  expect(manifest).toMatchObject({ name: 'EVCC Planner', start_url: '/', display: 'standalone' })
  const sizes = manifest.icons.map((i: { sizes: string }) => i.sizes)
  expect(sizes).toEqual(expect.arrayContaining(['192x192', '512x512']))
  expect(manifest.icons.some((i: { purpose: string }) => i.purpose === 'maskable')).toBe(true)
  for (const src of [...manifest.icons.map((i: { src: string }) => i.src), '/apple-touch-icon.png']) {
    const icon = await request.get(src)
    expect(icon.status(), src).toBe(200)
    expect(icon.headers()['content-type'], src).toMatch(/^image\//)
  }
  // iOS launch images: every current iPhone screen, light and dark.
  const splash = page.locator('link[rel="apple-touch-startup-image"]')
  await expect(splash).toHaveCount(22)
  for (const href of await splash.evaluateAll((links) => links.map((l) => l.getAttribute('href')!))) {
    const image = await request.get(href)
    expect(image.status(), href).toBe(200)
    expect(image.headers()['content-type'], href).toBe('image/png')
  }
})

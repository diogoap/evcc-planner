import { expect, test, type Page } from '@playwright/test'

// Demo mode at the fixed clock (Monday 19:00). A trip to School at 19:30
// leaves home at 19:03, so with 15 minutes ahead car climate's time has
// come. The demo car is unplugged; the demo phone's buttons are pressed in
// Settings → Notifications. The demo car's inside temperature follows the
// demo outside temperature.

test.beforeEach(async ({ page, request }) => {
  const res = await request.post('/api/demo/reset', { data: {} })
  expect(res.status()).toBe(204)
  const notify = await (await page.request.get('/api/settings/notifications')).json()
  const on = { ...notify, enabled: true, phones: ['mobile_app_demo_phone'], questions: false }
  expect((await page.request.put('/api/settings/notifications', { data: on })).status()).toBe(200)
})

// setOutside sets the demo outside temperature. On phones the bottom bar is
// hidden while typing and comes back just after (lib/keyboard.ts); the
// field is left and the bar waited for, so it doesn't take the button's
// click.
async function setOutside(page: Page, c: string) {
  const field = page.getByTestId('climate-demo-outside')
  await field.fill(c)
  await field.blur()
  await expect(page.locator('html')).not.toHaveClass(/\btyping\b/)
  await page.getByTestId('climate-demo-set').click()
}

const trip = {
  title: 'Evening class',
  destination: 'School',
  date: '2026-11-09',
  start: '19:30',
  end: '20:30',
}

test('turn on car heating, confirm it on the phone, and see it on the Overview', async ({ page }) => {
  await page.goto('/settings')
  await page.getByRole('link', { name: 'Climate', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Car climate' })).toBeVisible()
  await expect(page.getByTestId('climate-climateEntity')).toHaveValue('climate.demo_car')
  await expect(page.getByTestId('climate-outside')).toContainText('2 °C')
  await expect(page.getByTestId('climate-turns-on')).toHaveText(
    'to heat: heat_cool at 20 °C · to cool: heat_cool at 21 °C',
  )
  await page.getByTestId('heat-enabled').click()
  await page.getByRole('button', { name: 'Save car climate settings' }).click()
  await expect(page.getByText('Car climate settings saved')).toBeVisible()

  expect((await page.request.post('/api/trips', { data: trip })).status()).toBe(201)
  // The demo control checks right away (the job also does, every minute).
  await setOutside(page, '1')
  await expect(page.getByTestId('climate-recent')).toContainText('Asked to heat at 19:00')

  await page.getByRole('link', { name: 'Notifications', exact: true }).click()
  const question = page.getByTestId('notification-heat_ask')
  await expect(question).toContainText('[EVCC Planner] ❄️ Heat the car?')
  await expect(question).toContainText('Evening class leaves at 19:03. Heat it to 20 °C?')
  await question.getByRole('button', { name: 'Heat now' }).click()
  await expect(page.getByText('Heat now pressed')).toBeVisible()
  await expect(question).toContainText('Heating turned on')
  // Car heating on (Settings → Notifications) says so on the phone.
  await expect(page.getByTestId('notification-heat_on')).toContainText('[EVCC Planner] 🔥 Car heating on')
  await expect(page.getByTestId('notification-heat_on')).toContainText('Heating the car to 20 °C')

  await page.goto('/')
  await expect(page.getByTestId('climate-plan')).toContainText('Heating on since 19:00, after Heat now')
  await expect(page.getByTestId('climate-plan')).toContainText('1 °C in the car')
  // The car's climate from Home Assistant, next to Home and Unplugged.
  await expect(page.getByTestId('climate')).toHaveText('Heating')
  await page.goto('/activity')
  await expect(page.locator('li.activity').filter({ hasText: 'Heat now pressed' })).toHaveCount(1)
  await expect(
    page.locator('li.activity').filter({ hasText: 'Turned on the car heating for Evening class' }),
  ).toHaveCount(1)
})

test('turn on car cooling, and on a hot day it cools by itself', async ({ page }) => {
  await page.goto('/settings')
  await page.getByRole('link', { name: 'Climate', exact: true }).click()
  await page.getByTestId('cool-enabled').click()
  await page.getByTestId('cool-askUnplugged').uncheck()
  await page.getByRole('button', { name: 'Save car climate settings' }).click()
  await expect(page.getByText('Car climate settings saved')).toBeVisible()

  expect((await page.request.post('/api/trips', { data: trip })).status()).toBe(201)
  await setOutside(page, '30')
  await expect(page.getByTestId('climate-recent')).toContainText('Cooling on since 19:00 (30 °C outside)')

  await page.getByRole('link', { name: 'Notifications', exact: true }).click()
  const on = page.getByTestId('notification-cool_on')
  await expect(on).toContainText('[EVCC Planner] 🧊 Car cooling on')
  await expect(on).toContainText('Cooling the car to 21 °C: 30 °C outside, Evening class leaves at 19:03.')

  await page.goto('/')
  await expect(page.getByTestId('climate-plan')).toContainText('Cooling on since 19:00 (30 °C outside)')
  await expect(page.getByTestId('climate-plan')).toContainText('30 °C in the car')
  await expect(page.getByTestId('climate')).toHaveText('Cooling')
  await page.goto('/activity')
  await expect(
    page.locator('li.activity').filter({ hasText: 'Turned on the car cooling for Evening class' }),
  ).toHaveCount(1)
})

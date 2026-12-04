# Features

What EVCC Planner does today, in short. The goal: the car has enough
charge for every trip, charged at the cheapest practical time. EVCC does the
charging; the planner tells it how much and by when.

Setup is in [README.md](README.md), and every rule for automatic plans and
notifications is in [AUTOMATION.md](AUTOMATION.md).

## Trips

- Trips come from three places: Google Calendar (read-only, through each calendar's secret iCal link, synced every hour or at once with **Sync calendar** on the Trips page), recurring trips such as school runs, and one-off trips you add.
- A trip's time is when you must arrive. The planner works out when to leave from the route and a buffer. The trip home starts at the trip's end time.
- Each trip shows its route, by default Home → destination → Home. Calendar and one-off trips can have their own route of 2 to 5 points: add, remove, edit, or reorder stops (A → B → C → A), start somewhere other than home, or go one way (A → B). With more stops, the time is when you arrive at the first stop and the end time is when you leave the last one. After a one-way trip the car stays away, without charging, until a later trip brings it home. Recurring trips always go from home and back.
- Calendar events count as trips when they have a real place other than home. All-day events and video calls are skipped. Unclear events are marked "Needs review".
- You can turn off, edit, or reset a single trip, or one date of a recurring trip. Your edits survive calendar syncs.
- Saved places give short names to addresses (for example "School").

## Planning

- Distance and travel time come from Google Routes (with traffic, cached per drive). A trip takes at most two lookups, the drive out through its stops and the drive back, and the editor shows each drive's distance and time. Energy comes from the car's consumption.
- When Google Routes finds no drive (say, to an airport abroad), the trip is left out of the plan and shown as off with "No route found". That answer is kept for the route cache's lifetime, so the drive isn't looked up again each time the plan is built. A distance set by hand puts the trip back in the plan.
- Consumption is set in kWh/100 km or km/kWh (both are shown), or read from a Home Assistant sensor in either unit. The sensor's latest valid value is used; zero, unavailable, or implausible readings keep the previous value.
- For each departure: the battery level needed (state of charge, SoC), with a reserve for arrival, charging losses, and time to charge.
- The car is assumed to charge whenever it is home. Trips the car can't make in time, or that need more than a full battery, are flagged.
- The SoC comes from EVCC while the car is plugged in, otherwise from Home Assistant. The app shows where each value comes from and how old it is.
- A rolling seven-day plan in Amsterdam time, with daylight saving taken into account.

## Charging plans in EVCC

- Send a plan (target SoC and deadline) to EVCC yourself. A confirmation first shows EVCC's preview, with the planned charging's average price and total cost (also for extra plans).
- Four modes: Manual (only what you send; the advice only recommends); On plug-in (sends once when you plug in, with charge ahead); Automatic (the default: keeps EVCC's single plan in line with your trips); AI mode (like Automatic, but an AI model decides, see below).
- Settings → Charging has two parts, **Automatic rules** and **AI mode**; the parts that don't apply to the chosen mode are greyed out and say why (in AI mode all of Automatic rules).
- A plan you set yourself pauses Automatic until that plan is done, or until you press Resume.
- Charge ahead (every mode but Manual): the target also covers later trips when charging now is at least €0.05/kWh cheaper (solar counts first), up to 90%. On plug-in keeps a plan in EVCC with at least that target and replaces a lower one.
- When tomorrow's prices arrive (around 14:00), plans made automatically from advice follow the new advice (replaced, or ended so the previous plan comes back), and in Automatic and AI mode a plan you chose is raised when the planner now wants more, never lowered.
- The planner never changes EVCC's limits, repeating plans, or charging mode.

## Prices and daily advice

- Every price is in €/kWh including VAT.
- Published prices come from EVCC: today, and tomorrow from about 14:00. Later days use EVCC's estimated prices (its planner forecast, such as EPEX Predictor, about a week ahead), checked against the published prices and always shown as estimates (dashed, with ~). Wind and sun come from KNMI's weather outlook.
- Charging has three layers: the next departure (always), charge ahead for later trips (Settings → Charging, Trip plans), and charge extra on top (daily advice). EVCC gets the higher target.
- Each day with published prices gets one piece of advice:
  - **Defer** when tomorrow's lowest price is clearly lower (8%) than today's lowest while the car is home: charge only for the trips, and from the sun if it's cheaper still.
  - **Charge extra** when blocks at home are much cheaper than tomorrow's lowest price. Before tomorrow's prices are published, that's tomorrow's lowest estimated price, but no higher than the past week's average lowest price. How much depends on the discount and on how strongly the coming days look cheaper (estimates, wind, sun). Settings → Charging has the steps, such as "30% cheaper → 80%", for each level. The target is only what those cheap blocks can charge.
  - **Charge extra from solar**: keep the car plugged in when the sun is no dearer than the reference.
- Later days show what EVCC's estimates expect ("Looks cheaper"), with their lowest estimated price. Automatic plans act only on published prices unless you lower the minimum confidence; in AI mode too.
- On a day the trip plan charges later trips ahead (without charge extra), the advice says "Charge ahead to 80%" rather than "No plan needed".
- Hints for a trip that misses very cheap or negative prices, and for negative prices while the sun shines (use the solar or switch the panels off).
- **Create extra plan** and **Review postponement** ask before changing anything and are undone when they expire. An extra plan is ready by the next trip, not when its cheap hours end, so EVCC picks the cheapest hours before that trip (no later than the last published price, as EVCC only plans within its prices). When those hours come after the next trips (the AI can choose a cheap night after the evening's trips), it is still made right away and is ready by the first trip after them, but the trips before get their own plans first, and EVCC only gets the extra plan after them. Applying advice automatically is optional, off by default, and never happens in Manual mode. A plan you end isn't made again that day, until new prices or a new AI plan bring new advice (Automatic and AI mode).

## AI mode

- A fourth way to plan (Settings → Charging). Like Automatic, but an AI model decides charge ahead, charge extra, charging from solar, and when to wait for cheaper prices.
- It gets the published prices (every 15-minute slot), the trips of the next 7 days (names, times, and distances; no places or addresses), the charge each day needs, EVCC's estimated prices for the later days, KNMI's weather, EVCC's solar forecast, the past 30 days (prices, driving, energy, wind, sun), the car and charger, the SoC, and the goals. It may add a reserve when the coming days drive more than usual.
- It answers with the target for the next trip, each day's advice (how much and when), what mattered, and a short explanation. For how much to charge extra, the prompt gives a rough guide with example values (your Advice steps are not sent; in AI mode they only apply until there is an AI plan). The solar forecast shows, per hour, the surplus the car can use and its price (the grid price minus the tax not paid on own solar). The advice always shows it, with an **AI** badge, the same actions (Create extra plan, Review postponement), and the planner's own prices. Its own switch under Settings → Charging → AI mode creates those plans automatically (off by default); the Automatic rules part doesn’t apply in AI mode.
- The rules stay: every trip's own minimum is charged by the planner itself (also right when you plug in), charge ahead stays at or below its cap, a plan you choose pauses it, and windows outside the published prices are ignored. Every answer is checked; corrections are listed with the run.
- The AI can ask for more than the next trip needs, but the planner only charges that extra before the trip when it isn't clearly dearer than charging at home later (by the minimum saving). Otherwise it keeps the trip's own minimum, and the trip plan details say why. So it won't ask you to plug in at a price peak for charge you could get cheaper tonight.
- Charge extra from the AI must beat the next chance to charge: the cheapest hours in its window must cost at least the minimum saving less than the lowest price in the day after it (or, without published prices after it, the estimated or past days' lowest). Lowest against lowest, as the automatic rules do, never against a day's average. Otherwise the day has no extra charge and says why.
- It runs when tomorrow's prices are published and when you plug in, at most 3 times a day (configurable; the last run waits for tomorrow's prices), and with **Run now** on the Overview or under Settings → Charging → AI mode. A failed run is tried again after an hour. Until the first AI plan, or when the last one is more than a day old, the automatic rules apply.
- Settings → Charging → AI mode shows the goals the AI gets (by default the planner's rules with your settings, such as EVCC's charge limit as a battery-care preference) and lets you edit them, and edits the prompt, with placeholders such as `{{energy_prices}}` and `{{trips}}` filled with the data; a default prompt is included. **Preview with today's data** shows what would be sent. Each run keeps what was sent and what came back.
- Uses OpenRouter (`OPENROUTER_API_KEY`); the model is its own setting: pick one of 19, each with its cost per run, and the chosen one with an estimate per month at your runs per day (default `~anthropic/claude-haiku-latest`), or type another. Demo mode has a stand-in that repeats the automatic rules.

## Price history

- One row per day, kept indefinitely: the lowest, average, and highest price; the km of the day's trips (trips already driven included) and the energy they need; wind (Beaufort); sun (share of the possible sunshine); and EVCC's solar forecast for the whole day (kWh), saved as the day starts only (by the evening the sun has passed).
- Saved twice a day: as the day starts, and again at 23:45 to include trips that changed during the day. Past days never change. Recording starts the day the feature is installed; earlier days are not filled in.
- A chart below the week's charts shows the prices as a band (lowest to highest) with the average as a line. Wind, sun, driving (km, as bars), the energy the trips need, and the solar forecast (on the same kWh axis as the energy, to compare) can be added (all off by default). Periods: 1 week, 1 month (default), 3 months, 1 year, or everything. Your choices are remembered on the device. Up to a month, each day has dots: point at one to see its day and value.
- The history is meant for later comparisons, such as today's prices against past prices.

## Car climate

- Heating and cooling, each off by default (Settings → Climate). A set time before each trip that leaves from home (15 minutes by default, set for each), it turns on the car's climate in Home Assistant: to heat when it's cold outside, so the car is warm and defrosted, or to cool when it's hot.
- Both use the same climate entity and outside temperature sensor, and need both chosen. Cold means below a set temperature (3 °C by default); hot means above another (25 °C by default). Without a sensor reading from the last 2 hours, the departure is skipped and says why; no forecast stands in.
- It sets the climate to a target temperature (20 °C to heat, 21 °C to cool by default, kept within what the car accepts) in its heating or cooling mode. Heating and cooling each decide once per departure; never when the car isn't home or the climate is already on. It never turns it off: the car's own timer does.
- Each can ask first on the phone, separately while plugged in (off by default) and unplugged (on by default): "Heat the car?" with **Heat now**, or "Cool the car?" with **Cool now**, also in quiet hours. Without an answer within 30 minutes, it stays off. Each time it turns on, the phone gets "Car heating on" or "Car cooling on", each with its own switch under Settings → Notifications (on by default). All these messages are cleared after 30 minutes.
- The Overview's car card has a Climate row with the temperatures inside and outside the car: "10 °C in the car · 8 °C outside". Only when car climate will act does it add when: "Below 3 °C: heats to 20 °C at 07:33, before School drop-off", shown while the outside sensor reads below heating's threshold (or above cooling's). Once decided, it shows what it did ("Cooling on since 07:33") or a problem. A badge next to Home/Away and Plugged in shows the car's climate from Home Assistant: Off, Heating, or Cooling (also when it was turned on elsewhere), read every minute once a climate entity is chosen. Settings → Climate shows what the sensors read now, what it would send, and recent decisions. Every change is in the activity log.

## Phone notifications

- Sent through the Home Assistant Companion app; the buttons act on the planner.
- Plug-in reminders: early (cheapest time), urgent (latest time), and too late. Buttons: Remind in 30 min, Skip trip, View plan.
- Evening reminder (off by default): an extra "Plug in tonight" at a set time (19:30 by default) when charging is planned for tonight, for a trip or charge extra, and the car is home but unplugged. The usual reminders still come later if it isn't plugged in by then.
- "Plan sent" (On plug-in, Automatic, and AI mode, on by default) when the planner sends EVCC a plan for the next departure by itself, such as right after you plug in: its target and ready-by time. Once per departure; later changes to that plan come without a message.
- "Extra plan created" when an extra plan is created automatically, with its own setting (on by default). When a plan is sent for a trip and an extra plan is created at the same time (for example right after plugging in, in AI mode), only the message with the higher target comes.
- "New prices: plug in" (Automatic and AI mode) when tomorrow's prices change the plan or bring charge extra while the car is unplugged.
- "Back home: plug in" when the car gets home from the day's last trip (by the car location sensor), unplugged, and still needs charging for the next trip, charge ahead, or charge extra. It comes in quiet hours too, unless its "Also in quiet hours" check is off (on by default).
- Problems: charging stopped, unplugged early, EVCC not in Smart mode, target missed. Questions about unclear calendar events, and about trips Google Routes finds no drive for ("Not a trip" turns one off). An optional "ready" message. "Plug in for the sun".
- Charge extra: "Plug in for charge extra" before its cheap hours when the car is home but unplugged (for a cheap night, just before quiet hours). Reminders to plug in for charge extra wait until the car is back from the last trip before its cheap hours. When the trip's plug-in reminder is due at the same time, both come in one message.
- Quiet hours (23:00–07:00 by default). Each message is sent once and is cleared when you plug in; car climate's messages come in quiet hours too and are cleared after 30 minutes.
- A message that doesn't reach the phone is tried again after 2, 5, and 15 more minutes while it still matters. Settings shows it as "Trying again", and Connections shows the last failure.
- Every title starts with "[EVCC Planner]" and an emoji, such as "[EVCC Planner] 🔌 Extra plan created". In AI mode, messages about charging end their title with "(🤖 AI mode)".
- Settings → Notifications shows what each message says: hover or tap the info icon next to a setting to see its title, text, and buttons, with placeholders for what is filled in.

## Screens

- **Overview:** a "will the car be ready?" card, the week (tiles or a list, 3–7 days), the day's advice, and the charts (published prices, SoC over prices, price history). The card shows the charge on a gauge, with the part the next trip still needs in its status colour and a mark at its target. An info button at the end of the trip plans row shows the details: the later trips the target includes, the AI's reason, a note about the AI plan in use (such as being made for another trip), and whether advice plans are created automatically. A warning that no AI plan applies stays in view. On phones the card is short: the charge is a bar under the SoC, the next trip is one row that opens it on the Trips page, and the plan's rows (trip plans, AI plan, EVCC plan with its history, climate, energy now) open with Details, remembered on the device. A paused plan with Resume and a warning that no AI plan applies stay in view, and the climate badge shows only while climate is on.
- The SoC and prices chart zooms in on the SoC when it varies less than 50 points over the days shown (for example 10–40%); otherwise it shows 0–100%.
- The projected SoC runs to the end of the chart: after the last trip, or without trips, it stays level.
- A warning line at the top of the Overview while a connection has a problem (EVCC, Home Assistant, a calendar, Google Routes, a forecast, phone notifications): what went wrong, when it last worked, and a link to Settings → Connections. Google Routes reports how its last lookup went. Only in the app, never on the phone.
- When a service refuses its key, token, or calendar address (Google Routes, OpenRouter, KNMI, Home Assistant, a calendar), its connection is marked **Rejected** and says which environment variable to renew.
- Each source's data has an age limit (EVCC 3 checks, Home Assistant 3 checks, calendars 3 syncs, forecasts 2 days). Older EVCC data stops automatic changes and the ready card says so; the others show on the warning line. If the planner's background checks stop, the warning line says to restart it, and the container shows as unhealthy.
- Each connection in Settings → Connections has a button for what can be done now: Check now, Sync now, Refresh, Send test, Run now, and Send plan again when a change of EVCC's plan failed. Every problem comes with a short line on what to do, on the Overview too.
- Settings → Connections has a **Price forecast** row: the estimated prices that EVCC's planner forecast (for example EPEX Predictor) gives after the published ones, about a week ahead. They are checked against your published prices; when they don't match (EVCC's charge or tax differs from your tariff's), the row says by how much and the planner doesn't use them. Under the row: each day's lowest estimate, and in Details the average, highest, and cheapest two hours. The SoC and prices chart continues after the published prices with the estimates as a dashed line.
- Settings → Connections shows each connection's status first, with EVCC's estimated prices and KNMI's weather under their own rows (Details shows each day's figures: prices, or sun, rain, temperature, and wind). Below, the settings have a section per connection, plus history.
- In the week, a day's lowest price turns green (with a ⚡) when the plan charges at it: charge extra (also on the next day when its cheap hours run past midnight), or the trip plan charging later trips ahead. Its tooltip says which.
- **Day panel:** one day's trips, charging, prices, weather, and advice, with quick actions. In the week's tiles, a tap shows the day's advice in the advice card; press and hold (or right-click) opens the day, as does the date on the advice card or a tap on the chart.
- **Trips**, **Recurring trips**, **Activity**, and **Settings** pages (Settings → Charging has the trip plans, the advice, and AI mode).
- Works on phones (bottom bar, installable as an app, pull to refresh) and in light and dark mode. Checked for contrast, keyboard focus, screen reader labels, and 44 px touch targets.

## Activity log

- Every change, every write to EVCC, every AI plan, and every call to an outside service, with before → after values. Filter it, or export it as CSV or JSON.
- Monthly use of outside services, such as Google Routes against its free allowance.
- Entries older than 90 days are deleted (you can change this). The price history is kept.
- Keys, tokens, and secret calendar links are never stored.

## Running it

- No login: the app relies on your home network for access. Secrets live only in environment variables; everything else is set in the app.
- One Docker container (Go server, web app, SQLite file). A demo mode with sample data and stand-in services needs no accounts (`make dev` also fills a year of sample price history, so its chart always has data); under Settings → Connections it can take EVCC, Home Assistant, the calendar, or Google Routes down, make them so slow that calls time out, or make them refuse their key, to see how that looks.

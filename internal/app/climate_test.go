package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/homeassistant"
	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/service"
)

// Car climate in the demo: Tuesday's School drop-off leaves home at 07:48,
// so with 15 minutes ahead its time comes at 07:33. The demo outside
// sensor reads 2 °C, below the default 3 °C for heating. Cooling (above
// 25 °C) needs a hot day set on the demo sensor.

const dropOff = "recurring:1:2026-11-10"

func tue(h, m int) time.Time { return time.Date(2026, 11, 10, h, m, 0, 0, ams) }

func ptr(v float64) *float64 { return &v }

func (ta *testApp) climate() *homeassistant.ClimateStub {
	return ta.app.Service.Clients().Climate.(*homeassistant.ClimateStub)
}

// climateSettings turns on car heating or cooling (the demo has its
// entities chosen) and applies change.
func (ta *testApp) climateSettings(on string, change func(map[string]any)) {
	ta.t.Helper()
	var s map[string]any
	ta.json("GET", "/api/settings/climate", nil, http.StatusOK, &s)
	s[on] = true
	if change != nil {
		change(s)
	}
	ta.json("PUT", "/api/settings/climate", s, http.StatusOK, nil)
}

// heating turns car heating on and applies change.
func (ta *testApp) heating(change func(map[string]any)) {
	ta.t.Helper()
	ta.climateSettings("heatEnabled", change)
}

// cooling turns car cooling on and applies change.
func (ta *testApp) cooling(change func(map[string]any)) {
	ta.t.Helper()
	ta.climateSettings("coolEnabled", change)
}

// heatCheck is an EVCC check followed by the car climate job.
func (ta *testApp) heatCheck() {
	ta.t.Helper()
	ta.poll()
	if err := ta.app.Service.CheckClimate(context.Background()); err != nil {
		ta.t.Fatal(err)
	}
}

func (ta *testApp) climateView() service.ClimateView {
	ta.t.Helper()
	var v service.ClimateView
	ta.json("GET", "/api/climate", nil, http.StatusOK, &v)
	return v
}

// lastRun is the latest climate decision.
func (ta *testApp) lastRun() model.ClimateRun {
	ta.t.Helper()
	v := ta.climateView()
	if len(v.Recent) == 0 {
		ta.t.Fatal("no climate decision")
	}
	return v.Recent[0]
}

// heatEvents are the fresh events about car climate.
func heatEvents(l *eventLog) []activityEvent {
	var out []activityEvent
	for _, e := range l.fresh() {
		if e.SubjectType == "climate" || e.Action == "notification.action" {
			out = append(out, e)
		}
	}
	return out
}

func TestCarHeatingSettings(t *testing.T) {
	ta := newTestApp(t, "")
	var s model.ClimateSettings
	ta.json("GET", "/api/settings/climate", nil, http.StatusOK, &s)
	want := model.DefaultClimateSettings()
	want.ClimateEntity, want.OutsideEntity = homeassistant.StubClimateEntity, homeassistant.StubOutsideEntity
	if s != want {
		t.Fatalf("demo settings = %+v", s)
	}
	log := &eventLog{ta: ta}
	log.fresh()
	ta.json("PUT", "/api/settings/climate", map[string]any{"coolEnabled": true, "climateEntity": ""}, http.StatusBadRequest, nil)
	ta.json("PUT", "/api/settings/climate", map[string]any{"heatEnabled": true, "outsideEntity": ""}, http.StatusBadRequest, nil)
	ta.json("PUT", "/api/settings/climate", map[string]any{"heatLeadMin": 90}, http.StatusBadRequest, nil)
	ta.json("PUT", "/api/settings/climate", map[string]any{"aboveC": 15}, http.StatusBadRequest, nil)
	ta.json("PUT", "/api/settings/climate", map[string]any{"coolTargetC": "cold"}, http.StatusBadRequest, nil)
	log.none("invalid settings")
	ta.json("PUT", "/api/settings/climate", map[string]any{"heatEnabled": true, "belowC": 1.5}, http.StatusOK, &s)
	if !s.HeatEnabled || s.CoolEnabled || s.BelowC != 1.5 || s.ClimateEntity != homeassistant.StubClimateEntity {
		t.Errorf("saved = %+v", s)
	}
	if e := log.one("settings.update", model.SourceUI); e.Summary != "Changed car climate settings: heat below, car heating" {
		t.Errorf("event = %+v", e)
	}
	ta.json("PUT", "/api/settings/climate", map[string]any{"coolEnabled": true, "aboveC": 27, "coolLeadMin": 10}, http.StatusOK, &s)
	if e := log.one("settings.update", model.SourceUI); e.Summary !=
		"Changed car climate settings: cool above, car cooling, cooling: minutes before departure" {
		t.Errorf("event = %+v", e)
	}

	// The entities to choose from.
	var sensors []homeassistant.Sensor
	ta.json("GET", "/api/homeassistant/sensors", nil, http.StatusOK, &sensors)
	var kinds []string
	for _, sn := range sensors {
		if sn.Kind == homeassistant.KindClimate || sn.Kind == homeassistant.KindTemperature {
			kinds = append(kinds, sn.EntityID+":"+sn.Kind)
		}
	}
	if strings.Join(kinds, ",") != "climate.demo_car:climate,sensor.demo_outside_temperature:temperature" {
		t.Errorf("climate and temperature sensors = %v", kinds)
	}

	// What it reads now and would send, to heat and to cool; asking needs
	// notifications.
	v := ta.climateView()
	if v.Outside.C == nil || *v.Outside.C != 2 || v.Outside.At == nil || v.Climate.State != "off" ||
		v.Climate.HeatMode != "heat_cool" || *v.Climate.HeatC != 20 || v.Climate.CoolMode != "heat_cool" || *v.Climate.CoolC != 21 ||
		len(v.Recent) != 0 || len(v.Notes) != 1 || !strings.HasPrefix(v.Notes[0], "Asking first needs phone notifications: notifications are off") {
		t.Errorf("view = %+v", v)
	}
	// The demo control sets the outside temperature.
	ta.json("POST", "/api/demo/climate", map[string]any{"outsideC": -3.5}, http.StatusOK, &v)
	if v.Outside.C == nil || *v.Outside.C != -3.5 {
		t.Errorf("after the demo control = %+v", v.Outside)
	}
	// Without a reading there is no stand-in, and car climate (on since
	// above) says so.
	ta.json("POST", "/api/demo/climate", map[string]any{"unavailable": true}, http.StatusOK, &v)
	if v.Outside.C != nil || v.Outside.Note != "sensor.demo_outside_temperature is unavailable" {
		t.Errorf("unavailable sensor = %+v", v.Outside)
	}
	if len(v.Notes) != 2 || v.Notes[0] != "Car climate needs an outside temperature sensor reading from the last 2 hours "+
		"(sensor.demo_outside_temperature is unavailable). Until then, departures are skipped." {
		t.Errorf("notes = %q", v.Notes)
	}
	ta.json("POST", "/api/demo/climate", map[string]any{"outsideC": 99}, http.StatusBadRequest, nil)
}

func TestCarHeatingTurnsOnByItselfWhilePluggedIn(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"] = false, false })
	ta.heating(func(s map[string]any) { s["heatTargetC"] = 30 })
	ta.at(tue(7, 0))
	ta.plug(true, 70)
	ta.phone().Take()
	log := &eventLog{ta: ta}
	log.fresh()

	ta.at(tue(7, 32))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 0 {
		t.Fatalf("heated too early: %+v", calls)
	}
	ta.at(tue(7, 33))
	ta.heatCheck()
	// 30 °C is more than the demo climate takes: 26 °C.
	if calls := ta.climate().Take(); len(calls) != 1 || calls[0] != (homeassistant.ClimateCall{Entity: homeassistant.StubClimateEntity, Temp: 26, Mode: "heat_cool"}) {
		t.Fatalf("climate calls = %+v", calls)
	}
	ta.expectSent("Car heating on")
	if n := ta.notification("heat_on:" + dropOff); n.Message != "Heating the car to 26 °C: 2 °C outside, School drop-off leaves at 07:48." ||
		n.Urgent || n.State != model.NotifySent {
		t.Errorf("message = %+v", n)
	}
	events := heatEvents(log)
	if len(events) != 1 || events[0].Action != "climate.on" || events[0].Source != model.SourceAutomation ||
		events[0].Summary != "Turned on the car heating for School drop-off: 26 °C, 2 °C outside" ||
		events[0].Related != "trip:"+dropOff || events[0].Detail["plugged"] != "yes" {
		t.Fatalf("events = %+v", events)
	}
	changed(t, events[0], "climate", "off, 18 °C", "heat_cool, 26 °C")
	if r := ta.lastRun(); r.Mode != model.ClimateHeat || r.Outcome != model.ClimateOn || r.OnAt == nil || r.Plugged == nil ||
		!*r.Plugged || *r.OutsideC != 2 || r.NotificationID == 0 || r.BelowC == nil || *r.BelowC != 3 || r.AboveC != nil {
		t.Errorf("run = %+v", r)
	}
	var status struct {
		Summary *service.ClimateSummary `json:"climateSummary"`
		Climate *service.ClimateStatus  `json:"climate"`
	}
	ta.json("GET", "/api/status", nil, http.StatusOK, &status)
	if status.Summary == nil || len(status.Summary.Last) != 1 || status.Summary.Last[0].Outcome != model.ClimateOn ||
		!status.Summary.HeatEnabled || status.Summary.CoolEnabled {
		t.Errorf("status = %+v", status.Summary)
	}
	// The Overview's badge: heating, right after it was turned on.
	if c := status.Climate; c == nil || c.Mode != "heat_cool" || c.Action != "heating" || *c.TargetC != 26 {
		t.Errorf("climate = %+v", status.Climate)
	}

	// Once per departure.
	ta.climate().SetState("off")
	ta.at(tue(7, 40))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 0 {
		t.Errorf("heated twice: %+v", calls)
	}
	ta.expectSent()
	// Off the phone after half an hour.
	ta.at(tue(8, 2))
	ta.heatCheck()
	ta.expectSent()
	ta.at(tue(8, 3))
	ta.heatCheck()
	ta.expectSent("-Car heating on")
	if n := ta.notification("heat_on:" + dropOff); n.State != model.NotifyDone || n.Note != "Cleared after 30 minutes" {
		t.Errorf("after 30 minutes = %+v", n)
	}
}

// Unplugged it asks first, also in quiet hours; Heat now turns it on.
func TestCarHeatingAsksFirstWhileUnplugged(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) {
		s["questions"], s["early"], s["quietFrom"], s["quietTo"] = false, false, "06:00", "08:00"
	})
	ta.heating(nil)
	ta.phone().Take()
	log := &eventLog{ta: ta}
	log.fresh()

	ta.at(tue(7, 33))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 0 {
		t.Fatalf("heated without asking: %+v", calls)
	}
	ta.expectSent("Heat the car?")
	n := ta.notification("heat_ask:" + dropOff)
	if n.Message != "2 °C outside, School drop-off leaves at 07:48. Heat it to 20 °C?" || !n.Urgent ||
		strings.Join(n.Verbs, ",") != "heat,view" {
		t.Fatalf("question = %+v", n)
	}
	if r := ta.lastRun(); r.Outcome != model.ClimateAsked || r.Plugged == nil || *r.Plugged || r.NotificationID != n.ID {
		t.Fatalf("run = %+v", r)
	}
	log.fresh()

	press := func() {
		t.Helper()
		ta.json("POST", "/api/demo/notification-action", map[string]any{"action": "EVCCP_HEAT_" + itoa(n.ID)}, http.StatusNoContent, nil)
	}
	ta.at(tue(7, 36))
	press()
	if calls := ta.climate().Take(); len(calls) != 1 || calls[0].Temp != 20 || calls[0].Mode != "heat_cool" {
		t.Fatalf("climate calls = %+v", calls)
	}
	// The question leaves the phone, and a message says the heating is on.
	ta.expectSent("-Heat the car?", "Car heating on")
	if n := ta.notification("heat_on:" + dropOff); n.Message != "Heating the car to 20 °C: 2 °C outside, School drop-off leaves at 07:48." {
		t.Errorf("message = %q", n.Message)
	}
	events := heatEvents(log)
	if len(events) != 2 || events[0].Action != "climate.on" || events[0].Source != model.SourceNotification ||
		events[0].Summary != "Turned on the car heating for School drop-off (Heat now): 20 °C, 2 °C outside" ||
		events[1].Action != "notification.action" || events[1].Summary != `Heat now pressed on "[EVCC Planner] ❄️ Heat the car?": car heating on at 20 °C` {
		t.Fatalf("events = %+v", events)
	}
	if r := ta.lastRun(); r.Outcome != model.ClimateConfirmed || r.OnAt == nil {
		t.Errorf("run = %+v", r)
	}
	// A second press changes nothing.
	press()
	if calls := ta.climate().Take(); len(calls) != 0 {
		t.Errorf("second press: %+v", calls)
	}
	// The question's half hour passes: nothing else happens; the message
	// leaves the phone half an hour after it came.
	ta.at(tue(8, 5))
	ta.heatCheck()
	ta.expectSent()
	if r := ta.lastRun(); r.Outcome != model.ClimateConfirmed {
		t.Errorf("run after the half hour = %+v", r)
	}
	ta.at(tue(8, 6))
	ta.heatCheck()
	ta.expectSent("-Car heating on")
}

// The Car heating on message has its own switch under Settings →
// Notifications.
func TestCarHeatingOnMessageCanBeTurnedOff(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"], s["heatingOn"] = false, false, false })
	ta.heating(func(s map[string]any) { s["heatAskUnplugged"] = false })
	ta.phone().Take()
	ta.at(tue(7, 33))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 1 {
		t.Fatalf("climate calls = %+v", calls)
	}
	ta.expectSent()
	if r := ta.lastRun(); r.Outcome != model.ClimateOn || r.NotificationID != 0 {
		t.Errorf("run = %+v", r)
	}
}

func TestCarHeatingQuestionWithoutAnAnswer(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"] = false, false })
	ta.heating(nil)
	ta.phone().Take()
	ta.at(tue(7, 33))
	ta.heatCheck()
	ta.expectSent("Heat the car?")
	n := ta.notification("heat_ask:" + dropOff)
	log := &eventLog{ta: ta}
	log.fresh()

	ta.at(tue(8, 2))
	ta.heatCheck()
	ta.expectSent()
	ta.at(tue(8, 3))
	ta.heatCheck()
	ta.expectSent("-Heat the car?")
	if r := ta.lastRun(); r.Outcome != model.ClimateNoAnswer {
		t.Errorf("run = %+v", r)
	}
	if events := heatEvents(log); len(events) != 1 || events[0].Action != "climate.skip" ||
		events[0].Summary != "Car heating not turned on for School drop-off: no answer within 30 minutes" {
		t.Errorf("events = %+v", events)
	}
	// A late press does nothing.
	ta.json("POST", "/api/demo/notification-action", map[string]any{"action": "EVCCP_HEAT_" + itoa(n.ID)}, http.StatusNoContent, nil)
	if calls := ta.climate().Take(); len(calls) != 0 {
		t.Errorf("late press: %+v", calls)
	}
}

func TestCarHeatingSkips(t *testing.T) {
	for _, c := range []struct {
		name    string
		setup   func(ta *testApp)
		outcome string
		reason  string
	}{
		{"warm", func(ta *testApp) { ta.climate().SetOutside(ptr(8.0), time.Time{}) }, model.ClimateNotNeeded, ""},
		{"car away", func(ta *testApp) { ta.phone().MoveCar("not_home", tue(7, 0)) }, model.ClimateSkipped,
			"the car isn't home (device_tracker.demo_car is not_home)"},
		{"already on", func(ta *testApp) { ta.climate().SetState("heat_cool") }, model.ClimateSkipped,
			"the climate is already on (heat_cool)"},
		{"no notifications to ask", func(ta *testApp) {
			ta.json("PUT", "/api/settings/notifications", map[string]any{"enabled": false}, http.StatusOK, nil)
		}, model.ClimateSkipped, "it asks first while unplugged, but notifications are off (Settings → Notifications)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta := newTestApp(t, "")
			ta.notifications(func(s map[string]any) { s["questions"], s["early"] = false, false })
			ta.heating(nil)
			c.setup(ta)
			ta.phone().Take()
			log := &eventLog{ta: ta}
			log.fresh()
			ta.at(tue(7, 33))
			ta.heatCheck()
			if calls := ta.climate().Take(); len(calls) != 0 {
				t.Errorf("heated: %+v", calls)
			}
			ta.expectSent()
			r := ta.lastRun()
			if r.Outcome != c.outcome || r.Reason != c.reason {
				t.Errorf("run = %+v", r)
			}
			events := heatEvents(log)
			switch {
			case c.outcome == model.ClimateNotNeeded && len(events) != 0:
				t.Errorf("a mild day records nothing: %+v", events)
			case c.outcome == model.ClimateSkipped && (len(events) != 1 || events[0].Action != "climate.skip" ||
				events[0].Summary != "Car heating not turned on for School drop-off: "+c.reason):
				t.Errorf("events = %+v", events)
			}
			// Decided: a colder reading later changes nothing.
			ta.climate().SetOutside(ptr(-5.0), time.Time{})
			ta.climate().SetState("off")
			ta.phone().MoveCar("home", tue(7, 34))
			ta.at(tue(7, 35))
			ta.heatCheck()
			if calls := ta.climate().Take(); len(calls) != 0 {
				t.Errorf("heated after the decision: %+v", calls)
			}
		})
	}
}

// With EVCC's data too old to say whether the car is plugged in, it counts
// as unplugged: asked first.
func TestCarHeatingAsksWhenEVCCIsTooOld(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"] = false, false })
	ta.heating(nil)
	ta.at(tue(7, 0))
	ta.plug(true, 70)
	ta.phone().Take()
	// No EVCC check since 07:00.
	ta.at(tue(7, 33))
	if err := ta.app.Service.CheckClimate(context.Background()); err != nil {
		t.Fatal(err)
	}
	ta.expectSent("Heat the car?")
	if r := ta.lastRun(); r.Outcome != model.ClimateAsked || r.Plugged != nil {
		t.Errorf("run = %+v", r)
	}
}

// Plugged in without notifications it heats quietly.
func TestCarHeatingWithoutNotifications(t *testing.T) {
	ta := newTestApp(t, "")
	ta.heating(nil)
	ta.at(tue(7, 0))
	ta.plug(true, 70)
	ta.phone().Take()
	ta.at(tue(7, 33))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 1 {
		t.Fatalf("climate calls = %+v", calls)
	}
	ta.expectSent()
	if r := ta.lastRun(); r.Outcome != model.ClimateOn || r.NotificationID != 0 {
		t.Errorf("run = %+v", r)
	}
}

// A failure is tried again at the next checks before the departure: Home
// Assistant unreachable, so neither the outside sensor nor the climate can
// be read.
func TestCarHeatingTriesAgainAfterAFailure(t *testing.T) {
	ta := newTestApp(t, "")
	ta.heating(func(s map[string]any) { s["heatAskUnplugged"] = false })
	log := &eventLog{ta: ta}
	log.fresh()
	ta.climate().SetFail(errors.New("home assistant unreachable"))
	ta.at(tue(7, 33))
	ta.heatCheck()
	r := ta.lastRun()
	if r.Outcome != model.ClimateFailed || !r.Retry || r.Tries != 1 ||
		r.Reason != "couldn't read the outside temperature: home assistant unreachable" {
		t.Fatalf("run = %+v", r)
	}
	events := heatEvents(log)
	if len(events) != 1 || events[0].Outcome != model.OutcomeFailure || events[0].Summary !=
		"Car heating for School drop-off failed: couldn't read the outside temperature: home assistant unreachable; trying again" {
		t.Fatalf("events = %+v", events)
	}
	ta.climate().SetFail(nil)
	ta.at(tue(7, 34))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 1 {
		t.Fatalf("climate calls = %+v", calls)
	}
	events = heatEvents(log)
	if len(events) != 1 || events[0].Action != "climate.on" || !strings.HasSuffix(events[0].Summary, " (on try 2)") {
		t.Errorf("events = %+v", events)
	}
	if r := ta.lastRun(); r.Outcome != model.ClimateOn || r.Retry {
		t.Errorf("run = %+v", r)
	}
	if p := ta.activity("?type=climate"); len(p.Events) != 2 { // the settings change is under settings
		t.Errorf("climate activity = %+v", p.Events)
	}
}

// A restart keeps the decision: no second one for the same departure.
func TestCarHeatingDecidesOnceAcrossARestart(t *testing.T) {
	dir := t.TempDir()
	ta := newTestApp(t, dir)
	ta.heating(nil)
	ta.climate().SetOutside(ptr(8.0), time.Time{})
	ta.at(tue(7, 33))
	ta.heatCheck()
	if r := ta.lastRun(); r.Outcome != model.ClimateNotNeeded {
		t.Fatalf("run = %+v", r)
	}
	ta.app.Close()
	ta = openTestApp(t, dir, fixedNow)
	ta.at(tue(7, 40)) // the new demo climate reads 2 °C
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 0 {
		t.Errorf("decided again after the restart: %+v", calls)
	}
}

func TestCarHeatingOffDoesNothing(t *testing.T) {
	ta := newTestApp(t, "")
	ta.at(tue(7, 33))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 0 || len(ta.climateView().Recent) != 0 {
		t.Errorf("car heating and cooling are off by default: %+v", calls)
	}
	var status struct {
		Summary *service.ClimateSummary `json:"climateSummary"`
		Climate *service.ClimateStatus  `json:"climate"`
	}
	ta.json("GET", "/api/status", nil, http.StatusOK, &status)
	if status.Summary != nil {
		t.Errorf("status = %+v", status.Summary)
	}
	// The climate badge only needs the climate entity (the demo has one).
	if c := status.Climate; c == nil || c.Mode != "off" || c.Action != "off" {
		t.Errorf("climate = %+v", status.Climate)
	}
	// It follows the car's climate, also when turned on elsewhere, and goes
	// without an entity.
	ta.climate().SetState("cool")
	ta.heatCheck()
	ta.json("GET", "/api/status", nil, http.StatusOK, &status)
	if c := status.Climate; c == nil || c.Action != "cooling" {
		t.Errorf("climate after cooling = %+v", status.Climate)
	}
	ta.json("PUT", "/api/settings/climate", map[string]any{"climateEntity": ""}, http.StatusOK, nil)
	status.Climate = nil
	ta.json("GET", "/api/status", nil, http.StatusOK, &status)
	if status.Climate != nil {
		t.Errorf("climate without an entity = %+v", status.Climate)
	}
}

// runs are the climate decisions for a departure, by mode.
func (ta *testApp) runs(tripKey string) map[string]model.ClimateRun {
	ta.t.Helper()
	out := map[string]model.ClimateRun{}
	for _, r := range ta.climateView().Recent {
		if r.TripKey == tripKey {
			out[r.Mode] = r
		}
	}
	return out
}

// On a hot day cooling turns the climate on in its cooling mode (heat_cool
// for the demo car) while plugged in, and says so.
func TestCarCoolingTurnsOnByItselfWhilePluggedIn(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"] = false, false })
	ta.cooling(nil)
	ta.climate().SetOutside(ptr(29), time.Time{})
	ta.at(tue(7, 0))
	ta.plug(true, 70)
	ta.phone().Take()
	log := &eventLog{ta: ta}
	log.fresh()

	ta.at(tue(7, 32))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 0 {
		t.Fatalf("cooled too early: %+v", calls)
	}
	ta.at(tue(7, 33))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 1 || calls[0] != (homeassistant.ClimateCall{Entity: homeassistant.StubClimateEntity, Temp: 21, Mode: "heat_cool"}) {
		t.Fatalf("climate calls = %+v", calls)
	}
	ta.expectSent("Car cooling on")
	if n := ta.notification("cool_on:" + dropOff); n.Message != "Cooling the car to 21 °C: 29 °C outside, School drop-off leaves at 07:48." ||
		n.Title != "[EVCC Planner] 🧊 Car cooling on" {
		t.Errorf("message = %+v", n)
	}
	events := heatEvents(log)
	if len(events) != 1 || events[0].Action != "climate.on" || events[0].Detail["mode"] != "cool" ||
		events[0].Summary != "Turned on the car cooling for School drop-off: 21 °C, 29 °C outside" || events[0].Detail["aboveC"] != "25" {
		t.Fatalf("events = %+v", events)
	}
	if r := ta.lastRun(); r.Key != "cool:"+dropOff || r.Mode != model.ClimateCool || r.Outcome != model.ClimateOn ||
		r.AboveC == nil || *r.AboveC != 25 || r.BelowC != nil || *r.OutsideC != 29 {
		t.Errorf("run = %+v", r)
	}
	// The Overview's badge: the demo car cools toward 21 °C from 29 °C.
	var status struct {
		Summary *service.ClimateSummary `json:"climateSummary"`
		Climate *service.ClimateStatus  `json:"climate"`
	}
	ta.json("GET", "/api/status", nil, http.StatusOK, &status)
	if c := status.Climate; c == nil || c.Action != "cooling" || *c.CurrentC != 29 {
		t.Errorf("climate = %+v", status.Climate)
	}
	// The outside reading now, for the Overview's Climate row.
	if s := status.Summary; s == nil || !s.CoolEnabled || s.HeatEnabled || len(s.Last) != 1 || s.Last[0].Mode != model.ClimateCool ||
		s.OutsideC == nil || *s.OutsideC != 29 {
		t.Errorf("summary = %+v", status.Summary)
	}
	// Without a usable reading, none.
	ta.climate().SetOutside(nil, time.Time{})
	ta.heatCheck()
	status.Summary = nil
	ta.json("GET", "/api/status", nil, http.StatusOK, &status)
	if s := status.Summary; s == nil || s.OutsideC != nil {
		t.Errorf("summary without a reading = %+v", status.Summary)
	}
}

// Unplugged it asks first; Cool now turns it on.
func TestCarCoolingAsksFirstWhileUnplugged(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"] = false, false })
	ta.cooling(nil)
	ta.climate().SetOutside(ptr(29), time.Time{})
	ta.phone().Take()
	log := &eventLog{ta: ta}

	ta.at(tue(7, 33))
	ta.heatCheck()
	ta.expectSent("Cool the car?")
	n := ta.notification("cool_ask:" + dropOff)
	if n.Message != "29 °C outside, School drop-off leaves at 07:48. Cool it to 21 °C?" || !n.Urgent ||
		strings.Join(n.Verbs, ",") != "cool,view" || n.Title != "[EVCC Planner] 🌡️ Cool the car?" {
		t.Fatalf("question = %+v", n)
	}
	log.fresh()
	ta.at(tue(7, 36))
	ta.json("POST", "/api/demo/notification-action", map[string]any{"action": "EVCCP_COOL_" + itoa(n.ID)}, http.StatusNoContent, nil)
	if calls := ta.climate().Take(); len(calls) != 1 || calls[0].Temp != 21 || calls[0].Mode != "heat_cool" {
		t.Fatalf("climate calls = %+v", calls)
	}
	ta.expectSent("-Cool the car?", "Car cooling on")
	events := heatEvents(log)
	if len(events) != 2 || events[0].Action != "climate.on" || events[0].Source != model.SourceNotification ||
		events[0].Summary != "Turned on the car cooling for School drop-off (Cool now): 21 °C, 29 °C outside" ||
		events[1].Summary != `Cool now pressed on "[EVCC Planner] 🌡️ Cool the car?": car cooling on at 21 °C` {
		t.Fatalf("events = %+v", events)
	}
	if r := ta.lastRun(); r.Outcome != model.ClimateConfirmed || r.OnAt == nil {
		t.Errorf("run = %+v", r)
	}
	if n := ta.notification(n.Key); n.Note != "Cooling turned on" {
		t.Errorf("question after Cool now = %+v", n)
	}
}

func TestCarCoolingQuestionWithoutAnAnswer(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"] = false, false })
	ta.cooling(nil)
	ta.climate().SetOutside(ptr(29), time.Time{})
	ta.phone().Take()
	ta.at(tue(7, 33))
	ta.heatCheck()
	ta.expectSent("Cool the car?")
	log := &eventLog{ta: ta}
	log.fresh()
	ta.at(tue(8, 3))
	ta.heatCheck()
	ta.expectSent("-Cool the car?")
	if r := ta.lastRun(); r.Outcome != model.ClimateNoAnswer {
		t.Errorf("run = %+v", r)
	}
	if events := heatEvents(log); len(events) != 1 || events[0].Action != "climate.skip" ||
		events[0].Summary != "Car cooling not turned on for School drop-off: no answer within 30 minutes" {
		t.Errorf("events = %+v", events)
	}
}

// Heating and cooling only use the outside sensor: without a recent
// reading both are skipped and say why (no forecast stands in).
func TestCarClimateNeedsTheSensor(t *testing.T) {
	for _, c := range []struct {
		name   string
		setup  func(ta *testApp)
		reason string
	}{
		{"unavailable", func(ta *testApp) { ta.climate().SetOutside(nil, time.Time{}) },
			"no outside temperature: sensor.demo_outside_temperature is unavailable"},
		{"old reading", func(ta *testApp) { ta.climate().SetOutside(ptr(-4), tue(5, 0)) },
			"no outside temperature: sensor.demo_outside_temperature was last updated 05:00, more than 2 hours ago"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta := newTestApp(t, "")
			ta.heating(nil)
			ta.cooling(nil)
			c.setup(ta)
			log := &eventLog{ta: ta}
			log.fresh()
			ta.at(tue(7, 33))
			ta.heatCheck()
			if calls := ta.climate().Take(); len(calls) != 0 {
				t.Errorf("climate calls = %+v", calls)
			}
			runs := ta.runs(dropOff)
			for _, mode := range []string{model.ClimateHeat, model.ClimateCool} {
				if r := runs[mode]; r.Outcome != model.ClimateSkipped || r.Reason != c.reason || r.OutsideC != nil || r.Retry {
					t.Errorf("%s = %+v", mode, r)
				}
			}
			events := heatEvents(log)
			if len(events) != 2 || events[0].Summary != "Car heating not turned on for School drop-off: "+c.reason ||
				events[1].Summary != "Car cooling not turned on for School drop-off: "+c.reason {
				t.Errorf("events = %+v", events)
			}
		})
	}
}

// Heating and cooling decide at their own time before the departure: a
// hot morning needs no heating at 07:18, and cooling still decides at
// 07:38. Car cooling on has its own switch.
func TestHeatingAndCoolingDecideAtTheirOwnTime(t *testing.T) {
	ta := newTestApp(t, "")
	ta.notifications(func(s map[string]any) { s["questions"], s["early"], s["coolingOn"] = false, false, false })
	ta.heating(func(s map[string]any) { s["heatLeadMin"] = 30 })
	ta.cooling(func(s map[string]any) { s["coolLeadMin"], s["coolAskUnplugged"] = 10, false })
	ta.climate().SetOutside(ptr(28), time.Time{})
	ta.phone().Take()

	ta.at(tue(7, 18))
	ta.heatCheck()
	runs := ta.runs(dropOff)
	if len(runs) != 1 || runs[model.ClimateHeat].Outcome != model.ClimateNotNeeded {
		t.Fatalf("at 07:18 = %+v", runs)
	}
	ta.at(tue(7, 37))
	ta.heatCheck()
	if runs := ta.runs(dropOff); len(runs) != 1 {
		t.Fatalf("cooled before its time: %+v", runs)
	}
	ta.at(tue(7, 38))
	ta.heatCheck()
	if calls := ta.climate().Take(); len(calls) != 1 || calls[0].Temp != 21 {
		t.Fatalf("climate calls = %+v", calls)
	}
	runs = ta.runs(dropOff)
	if len(runs) != 2 || runs[model.ClimateCool].Outcome != model.ClimateOn || runs[model.ClimateCool].NotificationID != 0 {
		t.Errorf("at 07:38 = %+v", runs)
	}
	ta.expectSent()
	var status struct {
		Summary *service.ClimateSummary `json:"climateSummary"`
	}
	ta.json("GET", "/api/status", nil, http.StatusOK, &status)
	// The latest decision of each mode, newest first.
	if s := status.Summary; s == nil || len(s.Last) != 2 || s.Last[0].Mode != model.ClimateCool || s.Last[1].Mode != model.ClimateHeat {
		t.Errorf("summary = %+v", status.Summary)
	}
}

package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/diogoap/evcc-planner/internal/audit"
	"github.com/diogoap/evcc-planner/internal/homeassistant"
	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/store"
)

// Car climate (AUTOMATION.md): before a departure from home, the car's
// climate is turned on in Home Assistant to heat when it is cold outside,
// or to cool when it is hot, by itself or after Heat now or Cool now on the
// phone. Heating and cooling each decide once per departure, at their own
// time before it. The planner never turns the climate off; the car's own
// timer does.

const (
	// climateClearAfter is when climate messages leave the phone, and when
	// a question without an answer is given up.
	climateClearAfter = 30 * time.Minute
	// outsideMaxAge is how old the outside sensor's reading may be; an
	// older one counts as none.
	outsideMaxAge = 2 * time.Hour
	// climateTries is how often turning on is tried before the departure.
	climateTries = 3
	// climateRecent is how long after its departure a decision still shows
	// on the Overview.
	climateRecent = 12 * time.Hour
)

// climateModes are heating and cooling, in the order they are decided.
var climateModes = []string{model.ClimateHeat, model.ClimateCool}

// climateWords are what differs between heating and cooling in messages
// and the activity log.
type climateWords struct {
	noun     string // heating, cooling
	verb     string // heat, cool
	askKind  string // the question's notification kind
	askTitle string
	onKind   string // the "on" message's notification kind
	onTitle  string
	button   string // the question's button verb
	pressed  string // the button's title
}

var climateText = map[string]climateWords{
	model.ClimateHeat: {noun: "heating", verb: "heat", askKind: model.NotifyHeatAsk, askTitle: "Heat the car?",
		onKind: model.NotifyHeatOn, onTitle: "Car heating on", button: model.VerbHeat, pressed: "Heat now"},
	model.ClimateCool: {noun: "cooling", verb: "cool", askKind: model.NotifyCoolAsk, askTitle: "Cool the car?",
		onKind: model.NotifyCoolOn, onTitle: "Car cooling on", button: model.VerbCool, pressed: "Cool now"},
}

// askMode is the mode a climate question is about, by its kind.
func askMode(kind string) (string, bool) {
	for mode, w := range climateText {
		if w.askKind == kind {
			return mode, true
		}
	}
	return "", false
}

// climateKinds are the climate notifications: questions and "on" messages.
func climateKind(kind string) bool {
	for _, w := range climateText {
		if kind == w.askKind || kind == w.onKind {
			return true
		}
	}
	return false
}

// climateRunKey is a departure's decision key for one mode.
func climateRunKey(mode, tripKey string) string { return mode + ":" + tripKey }

// ---- settings ----

var climateLabels = map[string]string{
	"climateEntity": "car climate", "outsideEntity": "outside temperature sensor",
	"heatEnabled": "car heating", "belowC": "heat below", "heatLeadMin": "heating: minutes before departure",
	"heatTargetC": "heating: target temperature", "heatAskPlugged": "heating: ask while plugged in",
	"heatAskUnplugged": "heating: ask while unplugged",
	"coolEnabled":      "car cooling", "aboveC": "cool above", "coolLeadMin": "cooling: minutes before departure",
	"coolTargetC": "cooling: target temperature", "coolAskPlugged": "cooling: ask while plugged in",
	"coolAskUnplugged": "cooling: ask while unplugged",
}

// ClimateSettings returns the car climate settings.
func (s *Service) ClimateSettings() (model.ClimateSettings, error) {
	return s.Store.ClimateSettings(model.DefaultClimateSettings())
}

// SaveClimateSettings validates and stores the car climate settings.
func (s *Service) SaveClimateSettings(ctx context.Context, v model.ClimateSettings) (model.ClimateSettings, error) {
	v.ClimateEntity, v.OutsideEntity = strings.TrimSpace(v.ClimateEntity), strings.TrimSpace(v.OutsideEntity)
	if err := v.Validate(); err != nil {
		return v, ValidationError{Msg: err.Error()}
	}
	ev := model.AuditEvent{Action: "settings.update", SubjectType: "settings", SubjectID: "climate"}
	err := s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
		before, err := tx.ClimateSettings(model.DefaultClimateSettings())
		if err != nil {
			return err
		}
		if err := tx.SaveClimateSettings(v); err != nil {
			return err
		}
		e.Before, e.After = changes(before, v)
		e.Summary = "Saved car climate settings (no changes)"
		if fields := fieldList(e.After, climateLabels); fields != "" {
			e.Summary = "Changed car climate settings: " + fields
		}
		return nil
	})
	if err == nil {
		// The Overview follows new entities right away.
		s.pollClimate(ctx, v.ClimateEntity)
		s.pollOutside(ctx, v.OutsideEntity)
	}
	return v, err
}

// ---- the decision ----

// outsideReading is the outside sensor's reading that heating and cooling
// compare with. Without one, why says why, or err when the sensor couldn't
// be read (Home Assistant unreachable, say), which is tried again.
type outsideReading struct {
	c   *float64
	why string
	err error
}

// climateInput is what a departure's decisions depend on.
type climateInput struct {
	settings model.ClimateSettings
	// away says where the car is when the location sensor puts it away
	// from home; empty while home or without a sensor.
	away string
	// outside is the outside sensor's reading, for both modes.
	outside    outsideReading
	climate    *homeassistant.Climate
	climateErr error
	plugged    *bool // nil: unknown (EVCC's data too old)
	// noAsk says why no question can be asked; empty when one can.
	noAsk string
}

// climateDecision is what to do for a departure in one mode.
type climateDecision struct {
	outcome string // a model.Climate* outcome; ClimateOn: turn it on now
	reason  string
	retry   bool
	hvac    string
	target  float64
}

// decideClimate decides a departure's heating or cooling. It is pure.
func decideClimate(mode string, in climateInput) climateDecision {
	t, w := in.outside, climateText[mode]
	switch {
	case in.away != "":
		return climateDecision{outcome: model.ClimateSkipped, reason: in.away}
	case t.err != nil:
		return climateDecision{outcome: model.ClimateFailed, reason: "couldn't read the outside temperature: " + t.err.Error(), retry: true}
	case t.c == nil:
		return climateDecision{outcome: model.ClimateSkipped, reason: t.why}
	case mode == model.ClimateHeat && *t.c >= in.settings.BelowC, mode == model.ClimateCool && *t.c <= in.settings.AboveC:
		return climateDecision{outcome: model.ClimateNotNeeded}
	case in.climateErr != nil:
		return climateDecision{outcome: model.ClimateFailed, reason: "couldn't read the car's climate: " + in.climateErr.Error(), retry: true}
	case in.climate.On():
		return climateDecision{outcome: model.ClimateSkipped, reason: fmt.Sprintf("the climate is already on (%s)", in.climate.State)}
	}
	hvac, ok := hvacMode(*in.climate, mode)
	if !ok {
		return climateDecision{outcome: model.ClimateFailed,
			reason: fmt.Sprintf("%s has no %s mode (it offers %s)", in.climate.EntityID, w.noun, strings.Join(in.climate.Modes, ", "))}
	}
	d := climateDecision{outcome: model.ClimateOn, hvac: hvac, target: in.climate.Clamp(in.settings.TargetC(mode))}
	if in.settings.Asks(mode, in.plugged) {
		if in.noAsk != "" {
			return climateDecision{outcome: model.ClimateSkipped, reason: fmt.Sprintf("it asks first %s, but %s", pluggedText(in.plugged), in.noAsk)}
		}
		d.outcome = model.ClimateAsked
	}
	return d
}

// hvacMode is the climate's mode that heats or cools.
func hvacMode(c homeassistant.Climate, mode string) (string, bool) {
	if mode == model.ClimateCool {
		return c.CoolMode()
	}
	return c.HeatMode()
}

// pluggedText says which ask setting applied.
func pluggedText(plugged *bool) string {
	switch {
	case plugged == nil:
		return "while unplugged (EVCC's data is too old to tell)"
	case *plugged:
		return "while plugged in"
	}
	return "while unplugged"
}

// due is a mode whose decision for the next departure is due, with its
// earlier failed attempt, if any.
type due struct {
	mode string
	run  *model.ClimateRun
}

// CheckClimate clears climate messages older than climateClearAfter (also
// when car climate is off), and decides the next departure's heating and
// cooling, each once its time has come: from its minutes before the
// departure until it leaves. It runs every minute, apart from the EVCC
// check, so it also works while EVCC is unreachable or notifications are
// off.
func (s *Service) CheckClimate(ctx context.Context) error {
	ctx = audit.WithSource(ctx, model.SourceAutomation)
	s.climateMu.Lock()
	defer s.climateMu.Unlock()
	notify, err := s.NotificationSettings()
	if err != nil {
		return err
	}
	errEnd := s.endClimateMessages(ctx, notify)
	cs, err := s.ClimateSettings()
	if err != nil {
		return errors.Join(errEnd, err)
	}
	s.pollClimate(ctx, cs.ClimateEntity)
	s.pollOutside(ctx, cs.OutsideEntity)
	if !cs.HeatEnabled && !cs.CoolEnabled {
		return errEnd
	}
	view, err := s.Plan(ctx)
	if err != nil {
		return errors.Join(errEnd, err)
	}
	next, now := view.Next, s.now()
	if next == nil || onTheRoad(view) || !now.Before(next.DepartAt) {
		return errEnd
	}
	var list []due
	for _, mode := range climateModes {
		if !cs.Enabled(mode) || now.Before(next.DepartAt.Add(-time.Duration(cs.LeadMin(mode))*time.Minute)) {
			continue
		}
		run, err := s.Store.ClimateRunByKey(climateRunKey(mode, next.TripKeys[0]))
		if err != nil {
			return errors.Join(errEnd, err)
		}
		if run == nil || run.Retry {
			list = append(list, due{mode, run})
		}
	}
	if len(list) == 0 {
		return errEnd
	}
	in := s.climateInput(ctx, cs, notify)
	errs := []error{errEnd}
	for _, d := range list {
		errs = append(errs, s.applyClimate(ctx, cs, notify, next, d.mode, d.run, in, decideClimate(d.mode, in)))
	}
	return errors.Join(errs...)
}

// onTheRoad reports whether a trip is in progress.
func onTheRoad(view *PlanView) bool {
	for _, b := range view.Blocks {
		if b.Status == "in_progress" {
			return true
		}
	}
	return false
}

// climateInput reads what the decisions need: the car's location, the
// outside temperature, the climate, whether the car is plugged in, and
// whether a question can be asked.
func (s *Service) climateInput(ctx context.Context, cs model.ClimateSettings, notify model.NotificationSettings) climateInput {
	in := climateInput{settings: cs}
	if e := s.carLocation(ctx, notify.LocationEntity); e != nil && e.State != "home" {
		in.away = fmt.Sprintf("the car isn't home (%s is %s)", notify.LocationEntity, e.State)
	}
	cl := s.Clients().Climate
	in.outside = s.outsideSensor(ctx, cl, cs.OutsideEntity)
	if cl == nil {
		in.climateErr = errors.New(s.Clients().ClimateNote)
	} else if e, err := cl.State(ctx, cs.ClimateEntity); err != nil {
		in.climateErr = err
	} else if c, err := homeassistant.ParseClimate(*e); err != nil {
		in.climateErr = err
	} else {
		in.climate = &c
	}
	if snap := s.snapshot(); s.evccFresh(snap) {
		if lp, ok := s.loadpoint(snap.state); ok {
			v := lp.Connected
			in.plugged = &v
		}
	}
	in.noAsk = s.noAsk(notify)
	return in
}

// outsideSensor is the outside sensor's reading when it is a number from
// the last outsideMaxAge; otherwise why (or err) says why not.
func (s *Service) outsideSensor(ctx context.Context, cl homeassistant.ClimateController, entity string) outsideReading {
	switch {
	case entity == "":
		return outsideReading{why: "no outside temperature sensor"}
	case cl == nil:
		return outsideReading{err: errors.New(s.Clients().ClimateNote)}
	}
	e, err := cl.State(ctx, entity)
	if err != nil {
		return outsideReading{err: err}
	}
	v, err := homeassistant.ParseTemperature(*e)
	if err != nil {
		return outsideReading{why: "no outside temperature: " + err.Error()}
	}
	if at := e.Reported(); s.now().Sub(at) > outsideMaxAge {
		return outsideReading{why: fmt.Sprintf("no outside temperature: %s was last updated %s, more than 2 hours ago", entity, s.clockText(at))}
	}
	return outsideReading{c: &v}
}

// noAsk says why no climate question can be asked now, or "".
func (s *Service) noAsk(notify model.NotificationSettings) string {
	s.mu.RLock()
	lerr := s.listenErr
	s.mu.RUnlock()
	switch {
	case s.Clients().Notify == nil:
		return strings.ToLower(s.Clients().NotifyNote[:1]) + s.Clients().NotifyNote[1:]
	case !notify.Enabled || len(notify.Phones) == 0:
		return "notifications are off (Settings → Notifications)"
	case errors.Is(lerr, homeassistant.ErrNotAdmin):
		return "its button needs a token of a Home Assistant administrator"
	}
	return ""
}

// applyClimate carries out a decision for one mode and records it.
func (s *Service) applyClimate(ctx context.Context, cs model.ClimateSettings, notify model.NotificationSettings,
	next *BlockView, mode string, prev *model.ClimateRun, in climateInput, d climateDecision) error {
	t, w := in.outside, climateText[mode]
	r := model.ClimateRun{
		Key: climateRunKey(mode, next.TripKeys[0]), Mode: mode, TripKey: next.TripKeys[0], Title: next.FirstTitle,
		DepartAt: next.DepartAt, DecidedAt: s.now(), Outcome: d.outcome, Reason: d.reason, OutsideC: t.c,
		Plugged: in.plugged, TargetC: d.target, HVACMode: d.hvac,
	}
	if mode == model.ClimateCool {
		r.AboveC = &cs.AboveC
	} else {
		r.BelowC = &cs.BelowC
	}
	if prev != nil {
		r.ID, r.Tries = prev.ID, prev.Tries
	}
	ev := model.AuditEvent{Action: "climate.skip", SubjectType: "climate", SubjectID: cs.ClimateEntity, Related: "trip:" + r.TripKey,
		Detail: s.climateDetail(r)}
	switch d.outcome {
	case model.ClimateNotNeeded:
		// Kept for the Overview, without an event, so mild days stay quiet.
		_, err := s.Store.SaveClimateRun(r)
		return err
	case model.ClimateSkipped:
		ev.Summary = fmt.Sprintf("Car %s not turned on for %s: %s", w.noun, r.Title, d.reason)
		return s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
			_, err := tx.SaveClimateRun(r)
			return err
		})
	case model.ClimateFailed:
		return s.climateFailed(ctx, &r, ev, errors.New(d.reason), d.retry)
	case model.ClimateAsked:
		n := &model.Notification{
			Key: w.askKind + ":" + r.TripKey, Kind: w.askKind, Subject: r.TripKey, Urgent: true, Latest: &r.DepartAt,
			Title: w.askTitle, Verbs: []string{w.button, model.VerbView},
			Message: fmt.Sprintf("%s, %s leaves at %s. %s it to %s?", capitalize(s.outsideText(r)), r.Title,
				s.clockText(r.DepartAt), capitalize(w.verb), tempText(r.TargetC)),
		}
		errSend := s.deliver(ctx, n, notify) // a failed send is tried again (reminders.retry)
		r.NotificationID = n.ID
		_, err := s.Store.SaveClimateRun(r)
		return errors.Join(errSend, err)
	}
	if err := s.turnOnClimate(ctx, &r, cs.ClimateEntity, in.climate, model.ClimateOn, ""); err != nil {
		return s.climateFailed(ctx, &r, ev, err, true)
	}
	return s.notifyClimateOn(ctx, &r, notify)
}

// notifyClimateOn tells the phones that the car heating or cooling is on,
// by itself or after Heat now or Cool now (Settings → Notifications: Car
// heating on, Car cooling on), also in quiet hours. A failed send is tried
// again (reminders.retry).
func (s *Service) notifyClimateOn(ctx context.Context, r *model.ClimateRun, notify model.NotificationSettings) error {
	on := notify.HeatingOn
	if r.Mode == model.ClimateCool {
		on = notify.CoolingOn
	}
	if !on || !notify.Enabled || len(notify.Phones) == 0 || s.Clients().Notify == nil {
		return nil
	}
	w := climateText[r.Mode]
	n := &model.Notification{
		Key: w.onKind + ":" + r.TripKey, Kind: w.onKind, Subject: r.TripKey, Latest: &r.DepartAt,
		Title: w.onTitle, Verbs: []string{model.VerbView},
		Message: fmt.Sprintf("%s the car to %s: %s, %s leaves at %s.", capitalize(w.noun), tempText(r.TargetC), s.outsideText(*r),
			r.Title, s.clockText(r.DepartAt)),
	}
	errSend := s.deliver(ctx, n, notify)
	r.NotificationID = n.ID
	saved, err := s.Store.SaveClimateRun(*r)
	*r = saved
	return errors.Join(errSend, err)
}

// turnOnClimate turns the car's climate on in the run's mode and target,
// and records it with the run's new outcome. A failure changes nothing and
// is returned.
func (s *Service) turnOnClimate(ctx context.Context, r *model.ClimateRun, entity string, before *homeassistant.Climate,
	outcome, how string) error {
	cl := s.Clients().Climate
	if cl == nil {
		return errors.New(s.Clients().ClimateNote)
	}
	if err := cl.SetClimate(ctx, entity, r.TargetC, r.HVACMode); err != nil {
		return err
	}
	now := s.now()
	tries := r.Tries
	r.Outcome, r.Reason, r.OnAt, r.Retry = outcome, "", &now, false
	ev := model.AuditEvent{
		Action: "climate.on", SubjectType: "climate", SubjectID: entity, Related: "trip:" + r.TripKey,
		Summary: fmt.Sprintf("Turned on the car %s for %s%s: %s, %s", climateText[r.Mode].noun, r.Title, how, tempText(r.TargetC),
			s.outsideText(*r)),
		Before: audit.Marshal(map[string]string{"climate": climateStateText(before)}),
		After:  audit.Marshal(map[string]string{"climate": fmt.Sprintf("%s, %s", r.HVACMode, tempText(r.TargetC))}),
		Detail: s.climateDetail(*r),
	}
	if tries > 0 {
		ev.Summary += fmt.Sprintf(" (on try %d)", tries+1)
	}
	err := s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
		saved, err := tx.SaveClimateRun(*r)
		*r = saved
		return err
	})
	s.pollClimate(ctx, entity) // the Overview's badge shows it right away
	return err
}

// ClimateStatus is the car's climate as the Overview's badge shows it.
type ClimateStatus struct {
	// Mode is the HVAC mode (off, heat_cool, heat, cool, ...); Action
	// what it does (heating, cooling, idle, off, ...), when reported.
	Mode     string    `json:"mode"`
	Action   string    `json:"action,omitempty"`
	TargetC  *float64  `json:"targetC,omitempty"`
	CurrentC *float64  `json:"currentC,omitempty"`
	Since    time.Time `json:"since"`
}

// pollClimate reads the car's climate entity for the Overview's badge
// (every minute, with car climate's check); nil without one, or when it
// can't be read.
func (s *Service) pollClimate(ctx context.Context, entity string) {
	var st *ClimateStatus
	if cl := s.Clients().Climate; cl != nil && entity != "" {
		if e, err := cl.State(ctx, entity); err != nil {
			s.Log.Debug("car climate", "entity", entity, "err", err)
		} else if c, err := homeassistant.ParseClimate(*e); err == nil {
			st = &ClimateStatus{Mode: c.State, Action: c.Action, TargetC: c.Target, CurrentC: c.Current, Since: e.LastChanged}
		}
	}
	s.mu.Lock()
	s.carClimate = st
	s.mu.Unlock()
}

// pollOutside reads the outside sensor for the Overview's Climate row,
// which says when heating or cooling will turn on only while the reading is
// past its threshold (every minute, with car climate's check); nil without a
// usable reading.
func (s *Service) pollOutside(ctx context.Context, entity string) {
	var c *float64
	if entity != "" {
		c = s.outsideSensor(ctx, s.Clients().Climate, entity).c
	}
	s.mu.Lock()
	s.carOutside = c
	s.mu.Unlock()
}

// climateFailed records a failed attempt: tried again before the departure
// while retry allows, up to climateTries. Only the first and the last
// failure are in the activity log.
func (s *Service) climateFailed(ctx context.Context, r *model.ClimateRun, ev model.AuditEvent, err error, retry bool) error {
	r.Tries++
	r.Outcome, r.Reason = model.ClimateFailed, err.Error()
	r.Retry = retry && r.Tries < climateTries && s.now().Before(r.DepartAt)
	if r.Tries == 1 || !r.Retry {
		ev.Action, ev.Outcome, ev.Error = "climate.on", model.OutcomeFailure, err.Error()
		ev.Summary = fmt.Sprintf("Car %s for %s failed: %s", climateText[r.Mode].noun, r.Title, err.Error())
		if r.Retry {
			ev.Summary += "; trying again"
		}
		s.record(ctx, ev)
	}
	saved, serr := s.Store.SaveClimateRun(*r)
	*r = saved
	return serr
}

// climateNow turns the heating or cooling on after Heat now or Cool now
// was pressed on its question (HandleAction): only while the question
// still waits. A failure leaves the question open, to press again.
func (s *Service) climateNow(ctx context.Context, n model.Notification, notify model.NotificationSettings, title string) error {
	mode, ok := askMode(n.Kind)
	if !ok || n.Subject == "" {
		return invalid("this notification doesn't turn on the car's climate")
	}
	w := climateText[mode]
	s.climateMu.Lock()
	defer s.climateMu.Unlock()
	run, err := s.Store.ClimateRunByKey(climateRunKey(mode, n.Subject))
	if err != nil {
		return err
	}
	if run == nil || run.Outcome != model.ClimateAsked {
		return s.resolve(ctx, &n, "No longer asked", notify)
	}
	cs, err := s.ClimateSettings()
	if err != nil {
		return err
	}
	ev := model.AuditEvent{Action: "notification.action", SubjectType: "notification", SubjectID: strconv.FormatInt(n.ID, 10),
		Related: "trip:" + n.Subject}
	cl := s.Clients().Climate
	if cl == nil {
		return invalid("%s", s.Clients().ClimateNote)
	}
	e, err := cl.State(ctx, cs.ClimateEntity)
	if err != nil {
		return err
	}
	c, err := homeassistant.ParseClimate(*e)
	if err != nil {
		return err
	}
	if c.On() {
		run.Outcome, run.Reason = model.ClimateSkipped, fmt.Sprintf("the climate was already on (%s) when %s was pressed", c.State, w.pressed)
		if _, err := s.Store.SaveClimateRun(*run); err != nil {
			return err
		}
		ev.Summary = fmt.Sprintf("%s pressed on %q: the car's climate was already on", title, n.Title)
		s.record(ctx, ev)
		return s.resolve(ctx, &n, "Already on", notify)
	}
	hvac, ok := hvacMode(c, mode)
	if !ok {
		return invalid("%s has no %s mode", cs.ClimateEntity, w.noun)
	}
	run.HVACMode, run.TargetC = hvac, c.Clamp(cs.TargetC(mode))
	if err := s.turnOnClimate(ctx, run, cs.ClimateEntity, &c, model.ClimateConfirmed, " ("+w.pressed+")"); err != nil {
		ev.Outcome, ev.Error = model.OutcomeFailure, err.Error()
		ev.Summary = fmt.Sprintf("%s pressed on %q: turning on the car %s failed", title, n.Title, w.noun)
		s.record(ctx, ev)
		return err
	}
	ev.Summary = fmt.Sprintf("%s pressed on %q: car %s on at %s", title, n.Title, w.noun, tempText(run.TargetC))
	s.record(ctx, ev)
	if err := s.resolve(ctx, &n, capitalize(w.noun)+" turned on", notify); err != nil {
		return err
	}
	return s.notifyClimateOn(ctx, run, notify)
}

// endClimateMessages takes climate messages off the phone
// climateClearAfter after they were sent, and gives up questions without an
// answer by then (or that never reached a phone).
func (s *Service) endClimateMessages(ctx context.Context, notify model.NotificationSettings) error {
	now := s.now()
	open, err := s.Store.OpenNotifications()
	if err != nil {
		return err
	}
	var errs []error
	for i := range open {
		n := &open[i]
		if !climateKind(n.Kind) {
			continue
		}
		sent := n.CreatedAt
		if n.SentAt != nil {
			sent = *n.SentAt
		}
		if now.Sub(sent) < climateClearAfter {
			continue
		}
		note := "Cleared after 30 minutes"
		if _, ask := askMode(n.Kind); ask {
			note = "No answer within 30 minutes"
		}
		errs = append(errs, s.resolve(ctx, n, note, notify))
	}
	asked, err := s.Store.AskedClimateRuns()
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for i := range asked {
		r := &asked[i]
		n, err := s.Store.Notification(r.NotificationID)
		if err == nil && n.Open() && now.Sub(r.DecidedAt) < climateClearAfter {
			continue // still waiting
		}
		r.Outcome, r.Reason = model.ClimateNoAnswer, "no answer within 30 minutes"
		if err == nil && n.State == model.NotifyFailed {
			r.Outcome, r.Reason = model.ClimateFailed, "the question didn't reach the phone"
		}
		ev := model.AuditEvent{Action: "climate.skip", SubjectType: "climate", Related: "trip:" + r.TripKey,
			Summary: fmt.Sprintf("Car %s not turned on for %s: %s", climateText[r.Mode].noun, r.Title, r.Reason),
			Detail:  s.climateDetail(*r)}
		errs = append(errs, s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
			_, err := tx.SaveClimateRun(*r)
			return err
		}))
	}
	return errors.Join(errs...)
}

// climateDetail is a decision's facts for the activity log.
func (s *Service) climateDetail(r model.ClimateRun) []byte {
	d := map[string]string{"mode": r.Mode, "tripKey": r.TripKey, "departAt": s.localText(r.DepartAt)}
	if r.BelowC != nil {
		d["belowC"] = strconv.FormatFloat(*r.BelowC, 'f', -1, 64)
	}
	if r.AboveC != nil {
		d["aboveC"] = strconv.FormatFloat(*r.AboveC, 'f', -1, 64)
	}
	if r.OutsideC != nil {
		d["outside"] = tempText(*r.OutsideC)
	}
	switch {
	case r.Plugged == nil:
		d["plugged"] = "unknown"
	case *r.Plugged:
		d["plugged"] = "yes"
	default:
		d["plugged"] = "no"
	}
	return audit.Marshal(d)
}

// outsideText is the temperature a decision used, in a few words: "1 °C
// outside".
func (s *Service) outsideText(r model.ClimateRun) string {
	if r.OutsideC == nil {
		return "outside temperature unknown"
	}
	return tempText(*r.OutsideC) + " outside"
}

// tempText is a temperature to one decimal when it isn't whole: "2.6 °C",
// so a reading never shows as the threshold it is below.
func tempText(v float64) string {
	v = math.Round(v*10) / 10
	if v == 0 {
		v = 0 // no "-0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64) + " °C"
}

// climateStateText is a climate's state for the activity log.
func climateStateText(c *homeassistant.Climate) string {
	if c == nil {
		return "unknown"
	}
	if c.Target == nil {
		return c.State
	}
	return fmt.Sprintf("%s, %s", c.State, tempText(*c.Target))
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// carLocation is the optional car location sensor's state; nil without
// one, or when it cannot be read.
func (s *Service) carLocation(ctx context.Context, entity string) *homeassistant.EntityState {
	if entity == "" {
		return nil
	}
	sr, ok := s.Clients().Notify.(interface {
		State(context.Context, string) (*homeassistant.EntityState, error)
	})
	if !ok {
		return nil
	}
	e, err := sr.State(ctx, entity)
	if err != nil {
		s.Log.Warn("car location sensor", "entity", entity, "err", err)
		return nil
	}
	return e
}

// ---- views ----

// ClimateSummary is car climate on the Overview: its settings, the outside
// sensor's reading now (when usable), and, for each mode, the latest
// decision whose departure is ahead or recent.
type ClimateSummary struct {
	model.ClimateSettings
	OutsideC *float64           `json:"outsideC,omitempty"`
	Last     []model.ClimateRun `json:"last"`
}

// climateSummary is nil while heating and cooling are off and nothing was
// decided recently.
func (s *Service) climateSummary() *ClimateSummary {
	cs, err := s.ClimateSettings()
	if err != nil {
		return nil
	}
	last := []model.ClimateRun{}
	if recent, err := s.Store.RecentClimateRuns(len(climateModes) * 2); err == nil {
		seen := map[string]bool{}
		for _, r := range recent {
			if !seen[r.Mode] && s.now().Sub(r.DepartAt) < climateRecent {
				seen[r.Mode] = true
				last = append(last, r)
			}
		}
	}
	if !cs.HeatEnabled && !cs.CoolEnabled && len(last) == 0 {
		return nil
	}
	s.mu.RLock()
	outside := s.carOutside
	s.mu.RUnlock()
	return &ClimateSummary{ClimateSettings: cs, OutsideC: outside, Last: last}
}

// ClimateView is car climate under Settings: what the sensors read now,
// what would be sent, what keeps it from working, and recent decisions.
type ClimateView struct {
	Settings model.ClimateSettings `json:"settings"`
	Outside  OutsideView           `json:"outside"`
	Climate  CarClimateView        `json:"climate"`
	Notes    []string              `json:"notes"`
	Recent   []model.ClimateRun    `json:"recent"`
}

// OutsideView is the outside sensor's reading now, or why there is none.
type OutsideView struct {
	C    *float64   `json:"c"`
	At   *time.Time `json:"at,omitempty"`   // when it was read
	Note string     `json:"note,omitempty"` // why there is no reading
}

// CarClimateView is the car's climate now and what turning it on would
// send, to heat and to cool.
type CarClimateView struct {
	State    string   `json:"state,omitempty"`
	TargetC  *float64 `json:"targetC,omitempty"`
	MinC     float64  `json:"minC,omitempty"`
	MaxC     float64  `json:"maxC,omitempty"`
	Modes    []string `json:"modes"`
	HeatMode string   `json:"heatMode,omitempty"` // the mode it would turn on to heat
	HeatC    *float64 `json:"heatC,omitempty"`    // the target it would send to heat
	CoolMode string   `json:"coolMode,omitempty"`
	CoolC    *float64 `json:"coolC,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// Climate reads the sensors live and returns the car climate view.
func (s *Service) Climate(ctx context.Context) (*ClimateView, error) {
	cs, err := s.ClimateSettings()
	if err != nil {
		return nil, err
	}
	notify, err := s.NotificationSettings()
	if err != nil {
		return nil, err
	}
	v := &ClimateView{Settings: cs, Notes: []string{}, Climate: CarClimateView{Modes: []string{}}}
	if v.Recent, err = s.Store.RecentClimateRuns(10); err != nil {
		return nil, err
	}
	cl := s.Clients().Climate
	if cl == nil {
		v.Notes = append(v.Notes, s.Clients().ClimateNote+".")
	}
	switch o := s.outsideSensor(ctx, cl, cs.OutsideEntity); {
	case o.c != nil:
		e, _ := cl.State(ctx, cs.OutsideEntity)
		at := e.Reported()
		v.Outside.C, v.Outside.At = o.c, &at
	case o.err != nil:
		v.Outside.Note = o.err.Error()
	default:
		v.Outside.Note = strings.TrimPrefix(o.why, "no outside temperature: ")
	}
	if (cs.HeatEnabled || cs.CoolEnabled) && v.Outside.C == nil {
		v.Notes = append(v.Notes, "Car climate needs an outside temperature sensor reading from the last 2 hours ("+
			v.Outside.Note+"). Until then, departures are skipped.")
	}
	switch {
	case cs.ClimateEntity == "":
		v.Notes = append(v.Notes, "Choose the car's climate entity.")
	case cl != nil:
		if e, err := cl.State(ctx, cs.ClimateEntity); err != nil {
			v.Climate.Error = err.Error()
		} else if c, err := homeassistant.ParseClimate(*e); err != nil {
			v.Climate.Error = err.Error()
		} else {
			v.Climate.State, v.Climate.TargetC, v.Climate.MinC, v.Climate.MaxC = c.State, c.Target, c.Min, c.Max
			if c.Modes != nil {
				v.Climate.Modes = c.Modes
			}
			var missing []string
			for _, mode := range climateModes {
				hvac, ok := hvacMode(c, mode)
				switch {
				case ok && mode == model.ClimateCool:
					send := c.Clamp(cs.CoolTargetC)
					v.Climate.CoolMode, v.Climate.CoolC = hvac, &send
				case ok:
					send := c.Clamp(cs.HeatTargetC)
					v.Climate.HeatMode, v.Climate.HeatC = hvac, &send
				case cs.Enabled(mode):
					missing = append(missing, climateText[mode].noun)
				}
			}
			if len(missing) > 0 {
				v.Climate.Error = fmt.Sprintf("%s has no %s mode", cs.ClimateEntity, strings.Join(missing, " or "))
			}
		}
	}
	if (cs.HeatAskPlugged || cs.HeatAskUnplugged || cs.CoolAskPlugged || cs.CoolAskUnplugged) && s.noAsk(notify) != "" {
		v.Notes = append(v.Notes, "Asking first needs phone notifications: "+s.noAsk(notify)+". Until then, a departure that "+
			"would ask is skipped.")
	}
	if notify.LocationEntity == "" {
		v.Notes = append(v.Notes, "Without a car location sensor (Settings → Notifications), the car counts as home.")
	}
	return v, nil
}

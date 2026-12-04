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
	"github.com/diogoap/evcc-planner/internal/config"
	"github.com/diogoap/evcc-planner/internal/evcc"
	"github.com/diogoap/evcc-planner/internal/homeassistant"
	"github.com/diogoap/evcc-planner/internal/localtime"
	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/rejected"
	"github.com/diogoap/evcc-planner/internal/store"
)

// StatusView is the EVCC status card.
type StatusView struct {
	Mode         string      `json:"mode"`
	Reachable    bool        `json:"reachable"`
	Error        string      `json:"error,omitempty"`
	UpdatedAt    *time.Time  `json:"updatedAt,omitempty"`
	Version      string      `json:"version,omitempty"`
	Charger      string      `json:"charger,omitempty"`
	Vehicle      string      `json:"vehicle,omitempty"`
	VehicleTitle string      `json:"vehicleTitle,omitempty"`
	Connected    bool        `json:"connected"`
	Charging     bool        `json:"charging"`
	ChargePowerW float64     `json:"chargePowerW"`
	ChargeMode   string      `json:"chargeMode,omitempty"`
	LimitSoC     int         `json:"limitSoc,omitempty"`
	GridPrice    *float64    `json:"gridPrice"`
	PVPowerW     float64     `json:"pvPowerW"`
	Currency     string      `json:"currency,omitempty"`
	PriceSlots   []evcc.Rate `json:"priceSlots"`
	// EstimateSlots are the usable estimated prices after the published
	// ones (EVCC's planner forecast); empty when they don't match.
	EstimateSlots []evcc.Rate   `json:"estimateSlots"`
	Solar         []SolarView   `json:"solar"`
	Plan          *EVCCPlanView `json:"plan"`
	// Location is where Home Assistant's car location sensor puts the car;
	// nil without a sensor or a known state.
	Location *LocationView `json:"location"`
	// Health lists the connections that need attention (the Overview's
	// health line).
	Health []HealthIssue `json:"health"`
	// ClimateSummary is car climate's settings and latest decisions; nil
	// while heating and cooling are off and nothing was decided recently.
	ClimateSummary *ClimateSummary `json:"climateSummary,omitempty"`
	// Climate is the car's climate from Home Assistant (car climate's
	// entity); nil without one, or when it can't be read.
	Climate *ClimateStatus `json:"climate,omitempty"`
}

// HealthIssue is a connection with an error: what went wrong, and when it
// last worked.
type HealthIssue struct {
	Name          string     `json:"name"`
	Detail        string     `json:"detail"`
	Fix           string     `json:"fix,omitempty"`
	LastSuccessAt *time.Time `json:"lastSuccessAt,omitempty"`
}

// health lists the background jobs that stopped and the connections with
// an error or a rejected key; failing to list them is one too.
func (s *Service) health() []HealthIssue {
	out := []HealthIssue{}
	if stopped := s.StoppedJobs(); len(stopped) > 0 {
		out = append(out, HealthIssue{Name: "Background checks", Detail: strings.Join(stopped, " · "),
			Fix: "Restart the planner; until then it makes no automatic changes and sends no reminders."})
	}
	list, err := s.Connections()
	if err != nil {
		return append(out, HealthIssue{Name: "Planner", Detail: err.Error()})
	}
	evccDown := false
	for _, c := range list {
		evccDown = evccDown || (c.Name == "EVCC" && c.Status == "error")
		// The price forecast waits for EVCC, whose outage shows once.
		if c.Name == ConnPriceForecast && evccDown {
			continue
		}
		if c.Status == "error" || c.Status == "rejected" {
			out = append(out, HealthIssue{Name: c.Name, Detail: c.Detail, Fix: c.Fix, LastSuccessAt: c.LastSuccessAt})
		}
	}
	return out
}

// LocationView is the car's location: "home", "not_home", or the name of a
// Home Assistant zone.
type LocationView struct {
	State string    `json:"state"`
	Home  bool      `json:"home"`
	Since time.Time `json:"since"`
}

// SolarView is a point of EVCC's PV forecast for the chart: power at an
// instant, linear in between, with EVCC's correction applied.
type SolarView struct {
	Time time.Time `json:"time"`
	KW   float64   `json:"kw"`
}

// EVCCPlanView is the vehicle's current one-off plan in EVCC.
type EVCCPlanView struct {
	SoC          float64   `json:"soc"`
	Time         time.Time `json:"time"`
	SetByPlanner bool      `json:"setByPlanner"`
}

// Status returns the cached EVCC state for the UI.
func (s *Service) Status() StatusView {
	snap := s.snapshot()
	v := StatusView{Mode: s.Cfg.EVCC.Mode, PriceSlots: []evcc.Rate{}, EstimateSlots: []evcc.Rate{}, Solar: []SolarView{},
		Health:         s.health(),
		ClimateSummary: s.climateSummary()}
	s.mu.RLock()
	v.Location, v.Climate = s.carLoc, s.carClimate
	s.mu.RUnlock()
	if snap.err != nil {
		v.Error = snap.err.Error()
	}
	if snap.state == nil {
		return v
	}
	st := snap.state
	v.Reachable = s.evccFresh(snap)
	if snap.err == nil && !v.Reachable {
		v.Error = "no answer since " + s.clockText(snap.okAt)
	}
	v.UpdatedAt = &snap.okAt
	v.Version, v.GridPrice, v.PVPowerW, v.Currency = st.Version, st.GridPrice, st.PVPowerW, st.Currency
	if lp, ok := s.loadpoint(st); ok {
		v.Charger, v.Connected, v.Charging = lp.Title, lp.Connected, lp.Charging
		v.ChargePowerW, v.ChargeMode, v.LimitSoC = lp.ChargePowerW, lp.Mode, lp.EffectiveLimitSoc
	}
	if veh, ok := s.resolveVehicle(st); ok {
		v.Vehicle, v.VehicleTitle = veh.Name, veh.Title
		v.Plan = s.planView(veh)
	}
	// Show slots from the start of the current hour onward.
	cutoff := s.now().Truncate(time.Hour)
	for _, r := range st.PriceSlots {
		if r.End.After(cutoff) {
			v.PriceSlots = append(v.PriceSlots, r)
		}
	}
	v.EstimateSlots = append(v.EstimateSlots, s.estimates()...)
	v.Solar = solarView(st.Solar, cutoff)
	return v
}

// solarView lists the forecast from its last point at or before from, so the
// line starts at the chart's left edge.
func solarView(f *evcc.SolarForecast, from time.Time) []SolarView {
	out := []SolarView{}
	if f == nil {
		return out
	}
	scale := f.Scale
	if scale <= 0 {
		scale = 1
	}
	for i, p := range f.Points {
		if i+1 < len(f.Points) && !f.Points[i+1].Time.After(from) {
			continue
		}
		out = append(out, SolarView{Time: p.Time, KW: math.Round(p.PowerW*scale) / 1000})
	}
	return out
}

func (s *Service) planView(veh evcc.Vehicle) *EVCCPlanView {
	if veh.Plan == nil {
		return nil
	}
	p := &EVCCPlanView{SoC: veh.Plan.Soc, Time: veh.Plan.Time}
	if w, err := s.Store.LastPlanWrite(); err == nil && w != nil {
		p.SetByPlanner = w.Vehicle == veh.Name && int(math.Round(veh.Plan.Soc)) == w.SoC &&
			absDuration(veh.Plan.Time.Sub(w.TargetTime)) < time.Minute
	}
	return p
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// PreviewView is shown in the Send plan dialog.
type PreviewView struct {
	Available       bool          `json:"available"`
	Reason          string        `json:"reason,omitempty"`
	SoC             int           `json:"soc"`
	Time            time.Time     `json:"time"`
	DurationMinutes int           `json:"durationMinutes"`
	PowerW          float64       `json:"powerW"`
	Slots           []evcc.Rate   `json:"slots"`
	PriceSlots      []evcc.Rate   `json:"priceSlots"`
	CurrentPlan     *EVCCPlanView `json:"currentPlan"`
	Vehicle         string        `json:"vehicle"`
}

// Preview asks EVCC to simulate a SoC plan. EVCC assumes 0% while the car
// is unplugged, so the preview is only offered while it is connected.
func (s *Service) Preview(ctx context.Context, soc int, at time.Time) (*PreviewView, error) {
	if soc < 1 || soc > 100 {
		return nil, invalid("target SoC must be 1 to 100")
	}
	v := &PreviewView{SoC: soc, Time: at, Slots: []evcc.Rate{}, PriceSlots: []evcc.Rate{}}
	snap := s.snapshot()
	if snap.state == nil {
		v.Reason = "EVCC is not reachable."
		return v, nil
	}
	if veh, ok := s.resolveVehicle(snap.state); ok {
		v.Vehicle = veh.Name
		v.CurrentPlan = s.planView(veh)
	}
	now := s.now()
	for _, r := range snap.state.PriceSlots {
		if r.End.After(now) && r.Start.Before(at) {
			v.PriceSlots = append(v.PriceSlots, r)
		}
	}
	lp, ok := s.loadpoint(snap.state)
	switch {
	case !ok:
		v.Reason = "The configured EVCC loadpoint was not found."
		return v, nil
	case !lp.Connected || lp.VehicleSoc <= 0:
		v.Reason = "EVCC can preview charging once the car is plugged in; until then it does not know the SoC."
		return v, nil
	case !at.After(now):
		v.Reason = "The departure time has passed."
		return v, nil
	}
	p, err := s.Clients().EVCC.PreviewSocPlan(ctx, s.Conn().EVCCLoadpoint, soc, at)
	if err != nil {
		v.Reason = "EVCC preview failed: " + err.Error()
		return v, nil
	}
	v.Available = true
	v.DurationMinutes = int(math.Ceil(float64(p.Duration) / 60))
	v.PowerW = p.PowerW
	if p.Slots != nil {
		v.Slots = p.Slots
	}
	return v, nil
}

// SendPlanInput is a confirmed request to write a SoC plan.
type SendPlanInput struct {
	SoC     int       `json:"soc"`
	Time    time.Time `json:"time"`
	TripKey string    `json:"tripKey"`
	// Through is the last local date whose trips the target covers, when
	// it was chosen to cover more than the next departure.
	Through string `json:"through"`
	Confirm bool   `json:"confirm"`
	// Reason prefixes the activity entry of an automatic send.
	Reason string `json:"-"`
	// auto marks a send by the trip plan automation; control, if set, is
	// saved with the plan record; about names the trips it is for, for
	// the phone message on a new departure's plan.
	auto    bool
	control *model.PlanControl
	about   string
}

// SendPlan writes the vehicle's one-off SoC plan to EVCC. EVCC keeps one
// such plan per vehicle; limits and repeating plans are left unchanged.
func (s *Service) SendPlan(ctx context.Context, in SendPlanInput) (*EVCCPlanView, error) {
	if !in.Confirm {
		return nil, invalid("confirm the plan before sending it to EVCC")
	}
	if in.SoC < 1 || in.SoC > 100 {
		return nil, invalid("target SoC must be 1 to 100")
	}
	if in.Through != "" {
		if _, err := localtime.ParseDate(s.loc(), in.Through); err != nil {
			return nil, invalid("through must be a date (YYYY-MM-DD)")
		}
	}
	now := s.now()
	if !in.Time.After(now) {
		return nil, invalid("the ready-by time must be in the future")
	}
	// The vehicle and the client come from the same settings.
	cs := s.state()
	snap := s.snapshot()
	if snap.state == nil {
		return nil, errors.New("EVCC is not reachable")
	}
	veh, ok := snap.state.ResolveVehicle(cs.settings.EVCCVehicle, cs.settings.EVCCLoadpoint)
	if !ok {
		return nil, invalid("no EVCC vehicle found; choose it under Settings → Connections")
	}
	at := in.Time.Truncate(time.Minute)
	ev := model.AuditEvent{
		Action: "plan.send", SubjectType: "plan", SubjectID: veh.Name,
		Summary: fmt.Sprintf("Sent plan %d%% by %s to EVCC", in.SoC, dateTimeText(at, s.loc())),
	}
	if in.Reason != "" {
		ev.Summary = in.Reason + ": s" + strings.TrimPrefix(ev.Summary, "S")
	}
	if in.TripKey != "" {
		ev.Related = "trip:" + in.TripKey
	}
	if in.Through != "" {
		ev.Summary += ", covering trips through " + s.dateText(in.Through)
	}
	prev := s.planText(0, time.Time{}, false)
	if veh.Plan != nil {
		prev = s.planText(veh.Plan.Soc, veh.Plan.Time, true)
	}
	ev.Before = audit.Marshal(map[string]string{"evccPlan": prev})
	ev.After = audit.Marshal(map[string]string{"evccPlan": s.planText(float64(in.SoC), at, true)})
	resp, err := cs.EVCC.SetSocPlan(ctx, veh.Name, in.SoC, at)
	if in.auto {
		s.notePlanChange(err)
	}
	if err != nil {
		ev.Outcome, ev.Error = model.OutcomeFailure, err.Error()
		s.record(ctx, ev)
		return nil, err
	}
	detail := map[string]any{"tripKey": in.TripKey, "evccResponse": resp}
	if in.Through != "" {
		detail["coversThrough"] = in.Through
	}
	ev.Detail = audit.Marshal(detail)
	if err := s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
		if _, err := tx.AddPlanWrite(model.PlanWrite{
			Vehicle: veh.Name, SoC: in.SoC, TargetTime: at, TripKey: in.TripKey, WrittenAt: now,
		}); err != nil {
			return err
		}
		if in.control != nil {
			return tx.SavePlanControl(*in.control)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// An automatic write merges an active extra plan; a plan sent by hand
	// replaces it.
	if !in.auto {
		s.keepAfterPlanWrite(ctx)
	}
	s.Log.Info("plan sent to evcc", "vehicle", veh.Name, "soc", in.SoC, "time", at)
	if in.auto {
		s.notifyPlanSent(ctx, in, at)
	}
	if err := s.PollEVCC(ctx); err != nil {
		s.Log.Warn("evcc refresh after plan write failed", "err", err)
	}
	// A plan sent by hand is a chosen plan: in automatic mode it pauses
	// automatic changes right away (or is replaced when too low).
	if !in.auto {
		if err := s.SyncPlan(ctx); err != nil {
			s.Log.Warn("automatic plan check after a manual send failed", "err", err)
		}
	}
	return &EVCCPlanView{SoC: float64(in.SoC), Time: at, SetByPlanner: true}, nil
}

// ConnectionView is one integration's status.
type ConnectionView struct {
	Name   string `json:"name"`
	Mode   string `json:"mode"`
	Status string `json:"status"` // ok, error, rejected, stub, not_configured, planned
	Detail string `json:"detail"`
	// Fix says what to do about an error or a rejected key.
	Fix           string     `json:"fix,omitempty"`
	LastSuccessAt *time.Time `json:"lastSuccessAt,omitempty"`
	// Actions are what can be done about it now (Action…).
	Actions []string `json:"actions,omitempty"`
}

// Actions on a connection (Settings → Connections), see ConnectionAction.
const (
	ActionCheck   = "check"   // check it now
	ActionSync    = "sync"    // sync the calendars now
	ActionRefresh = "refresh" // fetch the forecasts now
	ActionTest    = "test"    // send a test notification
	ActionRun     = "run"     // make an AI plan now
	ActionSend    = "send"    // send the plan to EVCC again
)

// renewKey marks a connection whose key (in the environment variable env)
// was refused, with what to do about it.
func renewKey(c *ConnectionView, env string) {
	c.Status, c.Fix = "rejected", "Set a new "+env+" in the planner's environment and restart it."
}

// Connections reports integration status without exposing secrets.
func (s *Service) Connections() ([]ConnectionView, error) {
	var out []ConnectionView
	snap := s.snapshot()
	ev := ConnectionView{Name: "EVCC", Mode: s.Cfg.EVCC.Mode, Actions: []string{ActionCheck}}
	switch {
	case snap.err != nil:
		ev.Status, ev.Detail = "error", snap.err.Error()
		ev.Fix = "Check that EVCC runs and that its address under Connection settings is right; the planner keeps trying."
	case snap.state != nil && !s.evccFresh(snap):
		ev.Status, ev.Detail = "error", "No answer since "+s.clockText(snap.okAt)
		ev.Fix = "The planner makes no automatic changes until EVCC answers; Check now tries at once."
	case s.Cfg.EVCC.Mode == config.ModeStub:
		ev.Status, ev.Detail = "stub", "Demo feed"
	case snap.state == nil:
		ev.Status, ev.Detail = "error", "Not checked yet"
	default:
		ev.Status, ev.Detail = "ok", "EVCC "+snap.state.Version
	}
	if !snap.okAt.IsZero() {
		ev.LastSuccessAt = &snap.okAt
	}
	s.mu.RLock()
	perr, perrAt := s.planErr, s.planErrAt
	s.mu.RUnlock()
	if perr != nil && ev.Status != "error" {
		ev.Status = "error"
		ev.Detail += fmt.Sprintf("; changing its plan failed at %s: %v", s.clockText(perrAt), perr)
		ev.Fix = "Send the plan again; the planner also tries at its next check."
		ev.Actions = append(ev.Actions, ActionSend)
	}
	out = append(out, ev, s.estimateConnection())

	cal := ConnectionView{Name: "Google Calendar", Mode: s.Cfg.Calendar.Mode}
	statuses, err := s.Store.SyncStatuses()
	if err != nil {
		return nil, err
	}
	cals := s.Calendar.Calendars
	switch {
	case len(cals) == 0:
		cal.Status, cal.Detail = "not_configured", "Set "+s.Cfg.Calendar.URLEnv+" to one or more secret iCal addresses"
	default:
		cal.Status, cal.Actions = "ok", []string{ActionSync}
		if s.Cfg.Calendar.Mode == config.ModeStub {
			cal.Status = "stub"
		}
		var detail string
		refused := false
		for _, c := range cals {
			st := statuses[c.ID]
			name := st.Name
			if name == "" {
				name = c.Label
			}
			part := name + ": "
			switch {
			case st.LastError != "":
				cal.Status = "error"
				part += st.LastError
				refused = refused || rejected.In(st.LastError)
			case st.LastSuccessAt != nil:
				part += plural(st.EventCount, "event")
				if s.tooOld(*st.LastSuccessAt, checksMissed*s.Conn().CalendarSyncInterval()) {
					cal.Status = "error"
					part += ", last synced " + s.clockText(*st.LastSuccessAt)
				}
			default:
				part += "not synced yet"
			}
			if st.LastSuccessAt != nil && (cal.LastSuccessAt == nil || st.LastSuccessAt.Before(*cal.LastSuccessAt)) {
				cal.LastSuccessAt = st.LastSuccessAt
			}
			if detail != "" {
				detail += " · "
			}
			detail += part
		}
		cal.Detail = detail
		if cal.Status == "error" {
			cal.Fix = "The planner tries again at its next sync, or now with Sync now."
		}
		if refused {
			cal.Status = "rejected"
			cal.Fix = "Set " + s.Cfg.Calendar.URLEnv + " to the calendar's current secret address in the planner's environment and restart it."
		}
	}
	out = append(out, cal)

	rt := ConnectionView{Name: "Google Routes", Mode: s.Cfg.Routes.Mode, Actions: []string{ActionCheck}}
	okAt, failedAt, rerr := s.Clients().Routes.Health()
	if !okAt.IsZero() {
		rt.LastSuccessAt = &okAt
	}
	switch {
	case rerr != nil:
		rt.Status, rt.Detail = "error", fmt.Sprintf("The last lookup failed at %s: %v; trips use a cached route where there is one",
			s.clockText(failedAt), rerr)
		rt.Fix = "New places get a distance once a lookup works; Check now tries one."
		if rejected.Is(rerr) {
			renewKey(&rt, s.Cfg.Routes.APIKeyEnv)
		}
	case s.Clients().Routes.Router.Name() == "stub":
		rt.Status, rt.Detail = "stub", "Stub distances"
		if s.Clients().RoutesNote != "" {
			rt.Detail = s.Clients().RoutesNote
		}
	default:
		rt.Status, rt.Detail = "ok", "API key configured; traffic-aware, cached routes"
	}
	out = append(out, rt)

	fc, err := s.forecastConnections()
	if err != nil {
		return nil, err
	}
	out = append(out, fc...)
	out = append(out, s.homeAssistantConnection(), s.notificationConnection())
	return out, nil
}

// homeAssistantConnection reports the always-on SoC source.
func (s *Service) homeAssistantConnection() ConnectionView {
	s.mu.RLock()
	r, err, okAt := s.haReading, s.haErr, s.haOKAt
	s.mu.RUnlock()
	c := ConnectionView{Name: "Home Assistant", Mode: s.Cfg.HomeAssistant.Mode}
	if !okAt.IsZero() {
		c.LastSuccessAt = &okAt
	}
	if s.Clients().HA != nil {
		c.Actions = []string{ActionCheck}
	}
	switch {
	case s.Clients().HA == nil:
		c.Status, c.Detail = "not_configured", s.Clients().HANote
	case err != nil:
		c.Status, c.Detail = "error", err.Error()
		c.Fix = "The SoC comes from EVCC while plugged in. Check that Home Assistant runs and that its address under Connection settings is right."
		switch {
		case rejected.Is(err):
			renewKey(&c, s.Cfg.HomeAssistant.TokenEnv)
		case errors.Is(err, homeassistant.ErrNotFound):
			c.Fix = "Choose the car's sensors again under Connection settings."
		}
	case r == nil:
		c.Status, c.Detail = "error", "Not checked yet"
	case s.tooOld(okAt, checksMissed*s.Conn().HAPollInterval()):
		c.Status, c.Detail = "error", "No answer since "+s.clockText(okAt)
		c.Fix = "The SoC comes from EVCC while plugged in; Check now tries at once."
	default:
		c.Status = "ok"
		if s.Cfg.HomeAssistant.Mode == config.ModeStub {
			c.Status = "stub"
		}
		c.Detail = fmt.Sprintf("SoC %.0f%% from %s, reported %s", r.Percent, r.Entity,
			r.ObservedAt.In(s.loc()).Format("Mon 2 Jan 15:04"))
	}
	return c
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// Package homeassistant reads the car's state of charge from Home
// Assistant's REST API, which has it even while the car is unplugged (EVCC
// only reads it while plugged in), and sends phone notifications through
// the Companion app, receiving their button presses over the websocket API.
// For car climate it reads an outside temperature sensor and turns the
// car's climate entity on to heat or cool (climate.set_temperature and
// set_hvac_mode). It
// changes nothing else in Home Assistant. Stubs with the same contracts
// serve demo mode.
package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/diogoap/evcc-planner/internal/rejected"
)

// Reader is the Home Assistant contract used by the planner.
type Reader interface {
	SoC(ctx context.Context) (*Reading, error)
}

// Locator reads one entity, such as the car's device tracker.
type Locator interface {
	State(ctx context.Context, entityID string) (*EntityState, error)
}

// SensorLister lists sensors that could hold the car's SoC, range, reading
// time, consumption, or the outside temperature, and climate entities.
type SensorLister interface {
	Sensors(ctx context.Context) ([]Sensor, error)
}

// Sensor is a candidate for the SoC, range, reading-time, consumption, or
// outside temperature sensor, or the car's climate.
type Sensor struct {
	EntityID string `json:"entityId"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Unit     string `json:"unit"`
	Kind     string `json:"kind"` // battery, range, timestamp, efficiency, temperature, or climate
}

// Sensor kinds.
const (
	KindBattery    = "battery"
	KindRange      = "range"
	KindTimestamp  = "timestamp"
	KindEfficiency = "efficiency"
	// KindTemperature is a temperature sensor, such as the outside
	// temperature; KindClimate a climate entity, such as the car's.
	KindTemperature = "temperature"
	KindClimate     = "climate"
)

// Candidates picks battery level sensors (%), distance sensors (km, mi),
// timestamp sensors, consumption sensors (km/kWh, kWh/100 km), temperature
// sensors (°C, °F), and climate entities, sorted by entity ID.
func Candidates(states []EntityState) []Sensor {
	var out []Sensor
	for _, e := range states {
		name, _ := e.Attributes["friendly_name"].(string)
		if strings.HasPrefix(e.EntityID, "climate.") {
			out = append(out, Sensor{EntityID: e.EntityID, Name: name, State: e.State, Kind: KindClimate})
			continue
		}
		if !strings.HasPrefix(e.EntityID, "sensor.") {
			continue
		}
		class, _ := e.Attributes["device_class"].(string)
		sn := Sensor{EntityID: e.EntityID, Name: name, State: e.State, Unit: e.Unit()}
		switch {
		case class == "battery" && sn.Unit == "%":
			sn.Kind = KindBattery
		case efficiencyUnits[strings.ReplaceAll(strings.ToLower(sn.Unit), " ", "")]:
			sn.Kind = KindEfficiency
		case class == "distance" || sn.Unit == "km" || sn.Unit == "mi":
			sn.Kind = KindRange
		case class == "timestamp":
			sn.Kind = KindTimestamp
		case class == "temperature" || sn.Unit == "°C" || sn.Unit == "°F":
			sn.Kind = KindTemperature
		default:
			continue
		}
		out = append(out, sn)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EntityID < out[j].EntityID })
	return out
}

// efficiencyUnits are consumption units, lower case without spaces.
var efficiencyUnits = map[string]bool{"km/kwh": true, "kwh/100km": true}

// Reading is the car's SoC as Home Assistant reports it.
type Reading struct {
	Entity     string
	Percent    float64
	RangeKm    *float64 // from the optional range entity
	ObservedAt time.Time
	// ChangedAt is when the value last changed, never after ObservedAt: a
	// value reported again recently can still be old news.
	ChangedAt time.Time
}

// EntityState is one entity's state from /api/states.
type EntityState struct {
	EntityID   string         `json:"entity_id"`
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
	// LastReported is when the integration last wrote the state, even
	// unchanged (Home Assistant 2024.3 and later); LastUpdated when the state
	// or an attribute last changed; LastChanged when the state last changed.
	LastChanged  time.Time `json:"last_changed"`
	LastUpdated  time.Time `json:"last_updated"`
	LastReported time.Time `json:"last_reported"`
}

// Reported is when Home Assistant last received the state.
func (e EntityState) Reported() time.Time {
	for _, t := range []time.Time{e.LastReported, e.LastUpdated, e.LastChanged} {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// Unit is the entity's unit of measurement, or "".
func (e EntityState) Unit() string {
	u, _ := e.Attributes["unit_of_measurement"].(string)
	return u
}

// unknown reports a state Home Assistant uses for missing values.
func (e EntityState) unknown() bool {
	return e.State == "" || e.State == "unknown" || e.State == "unavailable"
}

// ParseSoC turns the SoC entity into a reading, dated to when Home
// Assistant last received the state; its change time is when the value last
// changed. Zero counts as unknown, as in EVCC.
func ParseSoC(e EntityState) (Reading, error) {
	r := Reading{Entity: e.EntityID}
	if e.unknown() {
		return r, fmt.Errorf("%s is %s", e.EntityID, orDefault(e.State, "empty"))
	}
	v, err := strconv.ParseFloat(e.State, 64)
	if err != nil {
		return r, fmt.Errorf("%s is %q, not a number", e.EntityID, e.State)
	}
	if u := e.Unit(); u != "" && u != "%" {
		return r, fmt.Errorf("%s is in %s, not %%", e.EntityID, u)
	}
	if v <= 0 || v > 100 {
		return r, fmt.Errorf("%s reports %g%%, treated as unknown", e.EntityID, v)
	}
	r.Percent = v
	r.ObservedAt = e.Reported()
	if r.ObservedAt.IsZero() {
		return r, fmt.Errorf("%s has no update time", e.EntityID)
	}
	r.ChangedAt = e.LastChanged
	if r.ChangedAt.IsZero() || r.ChangedAt.After(r.ObservedAt) {
		r.ChangedAt = r.ObservedAt
	}
	return r, nil
}

// ParseConsumption reads a consumption sensor's value: a positive number.
// Zero, unknown, and unavailable count as no value.
func ParseConsumption(e EntityState) (float64, error) {
	if e.unknown() {
		return 0, fmt.Errorf("%s is %s", e.EntityID, orDefault(e.State, "empty"))
	}
	v, err := strconv.ParseFloat(e.State, 64)
	if err != nil {
		return 0, fmt.Errorf("%s is %q, not a number", e.EntityID, e.State)
	}
	if v <= 0 {
		return 0, fmt.Errorf("%s reads %g", e.EntityID, v)
	}
	return v, nil
}

// ParseTimestamp reads a timestamp sensor, such as when the car last
// reported to its cloud.
func ParseTimestamp(e EntityState, loc *time.Location) (time.Time, error) {
	if e.unknown() {
		return time.Time{}, fmt.Errorf("%s is %s", e.EntityID, orDefault(e.State, "empty"))
	}
	t, err := parseTime(e.State, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", e.EntityID, err)
	}
	return t, nil
}

// SetCarTime dates the reading to the car's own reading time from a
// reading-time sensor, or to when the SoC value last changed if that is
// later (the sensor lagging). The SoC sensor's own update times are not
// used: an unchanged value is often not written again when the car reports.
// The result is also when the value is news.
func (r *Reading) SetCarTime(t time.Time) {
	r.ObservedAt = t
	if r.ChangedAt.After(t) {
		r.ObservedAt = r.ChangedAt
	}
	r.ChangedAt = r.ObservedAt
}

// ParseRange returns the range entity's value in km, or nil when it is
// unknown. Miles are converted.
func ParseRange(e EntityState) (*float64, error) {
	if e.unknown() {
		return nil, nil
	}
	v, err := strconv.ParseFloat(e.State, 64)
	if err != nil {
		return nil, fmt.Errorf("%s is %q, not a number", e.EntityID, e.State)
	}
	switch e.Unit() {
	case "", "km":
	case "mi":
		v *= 1.609344
	default:
		return nil, fmt.Errorf("%s is in %s, not km or mi", e.EntityID, e.Unit())
	}
	if v <= 0 {
		return nil, nil
	}
	v = math.Round(v)
	return &v, nil
}

// parseTime reads a time: RFC 3339 (how Home Assistant serializes
// timestamps), or a local time without zone.
func parseTime(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a time", s)
}

func orDefault(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// ---- HTTP client ----

// HTTPClient reads a real Home Assistant with a long-lived access token.
type HTTPClient struct {
	BaseURL string
	Token   string
	HTTP    *http.Client

	SoCEntity     string
	RangeEntity   string // optional
	UpdatedEntity string // optional: a timestamp sensor with when the car last reported
	Location      *time.Location
}

// APIError is a non-2xx response from Home Assistant.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("home assistant returned %d: %s", e.Status, e.Message)
}

// ErrNotFound means the entity does not exist.
var ErrNotFound = errors.New("entity not found")

// SoC reads the SoC entity and, if configured, the reading-time and range
// entities. The caller caps a reading time in the future. A failing reading-time entity fails the reading (its time would
// be wrong); a failing range entity only drops the range.
func (c *HTTPClient) SoC(ctx context.Context) (*Reading, error) {
	e, err := c.State(ctx, c.SoCEntity)
	if err != nil {
		return nil, err
	}
	r, err := ParseSoC(*e)
	if err != nil {
		return nil, err
	}
	if c.UpdatedEntity != "" {
		ue, err := c.State(ctx, c.UpdatedEntity)
		if err != nil {
			return nil, err
		}
		t, err := ParseTimestamp(*ue, c.Location)
		if err != nil {
			return nil, err
		}
		r.SetCarTime(t)
	}
	if c.RangeEntity != "" {
		if re, err := c.State(ctx, c.RangeEntity); err == nil {
			r.RangeKm, _ = ParseRange(*re)
		}
	}
	return &r, nil
}

// State reads one entity.
func (c *HTTPClient) State(ctx context.Context, entityID string) (*EntityState, error) {
	body, err := c.get(ctx, "/api/states/"+url.PathEscape(entityID))
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		return nil, fmt.Errorf("%s: %w", entityID, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	var e EntityState
	if err := json.Unmarshal(body, &e); err != nil {
		return nil, fmt.Errorf("decode %s: %w", entityID, err)
	}
	return &e, nil
}

// Sensors lists the battery and distance sensors to choose from.
func (c *HTTPClient) Sensors(ctx context.Context) ([]Sensor, error) {
	list, err := c.States(ctx)
	if err != nil {
		return nil, err
	}
	return Candidates(list), nil
}

// States lists all entities.
func (c *HTTPClient) States(ctx context.Context) ([]EntityState, error) {
	body, err := c.get(ctx, "/api/states")
	if err != nil {
		return nil, err
	}
	var list []EntityState
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("decode states: %w", err)
	}
	return list, nil
}

func (c *HTTPClient) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("home assistant unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, apiError(resp.StatusCode, body)
	}
	return body, nil
}

// apiError describes a non-2xx response; a refused token is a refusal
// (package rejected).
func apiError(status int, body []byte) error {
	if status == http.StatusUnauthorized {
		return fmt.Errorf("home assistant: %w", &rejected.Error{What: "access token", Status: status})
	}
	msg := strings.TrimSpace(string(body))
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil && e.Message != "" {
		msg = e.Message
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return &APIError{Status: status, Message: msg}
}

// ---- stub ----

// Entities the stub reports.
const (
	StubEntity        = "sensor.demo_car_battery"
	StubRangeEntity   = "sensor.demo_car_range"
	StubUpdatedEntity = "sensor.demo_car_last_update"
	// StubLocationEntity is the demo car's device tracker; the car is home.
	StubLocationEntity = "device_tracker.demo_car"
	// StubConsumptionEntity is the demo car's efficiency, in km/kWh.
	StubConsumptionEntity = "sensor.demo_car_efficiency"
	stubConsumption       = "6.4"
)

// stubLag is how far the stub's readings trail the car, like a cloud
// integration that polls the car now and then.
const stubLag = 20 * time.Minute

// Stub reports a demo car's SoC as Home Assistant would: also while the car
// is unplugged, a little behind.
type Stub struct {
	Now func() time.Time
	// Car returns the simulated battery: SoC % and range in km.
	Car func() (soc, rangeKm float64)
	// Climate, if set, adds the demo climate and outside temperature to
	// the sensors to choose from.
	Climate *ClimateStub
}

// SoC reports the demo car's battery.
func (s Stub) SoC(ctx context.Context) (*Reading, error) {
	soc, rangeKm := s.Car()
	at := s.Now().Add(-stubLag).Truncate(time.Minute)
	return &Reading{Entity: StubEntity, Percent: soc, RangeKm: &rangeKm, ObservedAt: at, ChangedAt: at}, nil
}

// State reports the demo car's location (home) and efficiency; other
// entities are unknown.
func (s Stub) State(ctx context.Context, entityID string) (*EntityState, error) {
	at := s.Now().Add(-stubLag).Truncate(time.Minute)
	e := &EntityState{EntityID: entityID, LastChanged: at, LastUpdated: at, LastReported: at}
	switch entityID {
	case StubLocationEntity:
		e.State = "home"
	case StubConsumptionEntity:
		e.State, e.Attributes = stubConsumption, map[string]any{"unit_of_measurement": "km/kWh"}
	default:
		return nil, fmt.Errorf("%s: %w", entityID, ErrNotFound)
	}
	return e, nil
}

// Sensors lists the demo car's sensors.
func (s Stub) Sensors(ctx context.Context) ([]Sensor, error) {
	soc, rangeKm := s.Car()
	at := s.Now().Add(-stubLag).Truncate(time.Minute)
	out := []Sensor{
		{EntityID: StubEntity, Name: "Demo car battery", State: strconv.FormatFloat(soc, 'f', -1, 64), Unit: "%", Kind: KindBattery},
		{EntityID: StubConsumptionEntity, Name: "Demo car efficiency", State: stubConsumption, Unit: "km/kWh", Kind: KindEfficiency},
		{EntityID: StubUpdatedEntity, Name: "Demo car last update", State: at.UTC().Format(time.RFC3339), Kind: KindTimestamp},
		{EntityID: StubRangeEntity, Name: "Demo car range", State: strconv.FormatFloat(rangeKm, 'f', -1, 64), Unit: "km", Kind: KindRange},
	}
	if s.Climate != nil {
		out = append(out, s.Climate.Sensors()...)
		sort.Slice(out, func(i, j int) bool { return out[i].EntityID < out[j].EntityID })
	}
	return out, nil
}

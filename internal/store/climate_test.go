package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/model"
)

func TestClimateSettingsAndRuns(t *testing.T) {
	s := open(t)
	if v, err := s.ClimateSettings(model.DefaultClimateSettings()); err != nil || v != model.DefaultClimateSettings() {
		t.Fatalf("defaults = %+v, %v", v, err)
	}
	custom := model.DefaultClimateSettings()
	custom.HeatEnabled, custom.CoolEnabled, custom.ClimateEntity, custom.BelowC, custom.AboveC = true, true, "climate.car_climate", -1.5, 27
	if err := s.SaveClimateSettings(custom); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.ClimateSettings(model.DefaultClimateSettings()); v != custom {
		t.Errorf("saved = %+v", v)
	}

	if r, err := s.ClimateRunByKey("heat:manual:1"); err != nil || r != nil {
		t.Fatalf("no run: %+v, %v", r, err)
	}
	day := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, time.UTC) }
	one, three := 1.5, 3.0
	asked, err := s.SaveClimateRun(model.ClimateRun{
		Key: "heat:manual:1", Mode: model.ClimateHeat, TripKey: "manual:1", Title: "Office", DepartAt: day(10, 7), DecidedAt: day(10, 6),
		Outcome: model.ClimateAsked, OutsideC: &one, BelowC: &three, TargetC: 20,
	})
	if err != nil || asked.ID == 0 {
		t.Fatalf("save = %+v, %v", asked, err)
	}
	if _, err := s.SaveClimateRun(model.ClimateRun{Key: "heat:manual:1", DepartAt: day(10, 7)}); err == nil {
		t.Error("a second heating decision for the same departure must fail")
	}
	// Cooling decides the same departure on its own.
	if _, err := s.SaveClimateRun(model.ClimateRun{Key: "cool:manual:1", Mode: model.ClimateCool, DepartAt: day(10, 7),
		Outcome: model.ClimateNotNeeded}); err != nil {
		t.Errorf("cooling's decision: %v", err)
	}
	s.SaveClimateRun(model.ClimateRun{Key: "heat:manual:2", DepartAt: day(1, 7), Outcome: model.ClimateNotNeeded})
	if list, _ := s.AskedClimateRuns(); len(list) != 1 || list[0].ID != asked.ID || *list[0].OutsideC != 1.5 || *list[0].BelowC != 3 {
		t.Errorf("asked = %+v", list)
	}
	asked.Outcome = model.ClimateConfirmed
	if _, err := s.SaveClimateRun(asked); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.AskedClimateRuns(); len(list) != 0 {
		t.Errorf("asked after confirming = %+v", list)
	}
	recent, err := s.RecentClimateRuns(5)
	if err != nil || len(recent) != 3 || recent[0].Key != "cool:manual:1" || recent[1].Outcome != model.ClimateConfirmed {
		t.Errorf("recent = %+v, %v", recent, err)
	}

	// Clean-up deletes decisions for departures before the cutoff.
	deleted, err := s.Cleanup(day(5, 0), time.UTC)
	if err != nil || deleted["climate_runs"] != 1 {
		t.Errorf("cleanup = %v, %v", deleted, err)
	}
	if err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	if recent, _ := s.RecentClimateRuns(5); len(recent) != 0 {
		t.Errorf("after reset = %+v", recent)
	}
}

// Car climate replaces car heating: its settings and decisions from before
// cooling came are dropped.
func TestCarHeatingMakesWayForCarClimate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	last := slices.IndexFunc(migrations, func(m string) bool { return strings.Contains(m, "DROP TABLE heating_runs") })
	for _, m := range migrations[:last] {
		if _, err := db.Exec(m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, last)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO settings (key, value, updated_at) VALUES
		('heating', '{"enabled":true,"climateEntity":"climate.car"}', '2026-11-27T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO heating_runs (key, depart_at, data) VALUES
		('heat:manual:1', '2026-11-28T07:00:00Z', '{"key":"heat:manual:1","outcome":"heated"}')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, err := s.ClimateSettings(model.DefaultClimateSettings()); err != nil || v != model.DefaultClimateSettings() {
		t.Errorf("settings = %+v, %v", v, err)
	}
	if found, err := s.setting("heating", &struct{}{}); err != nil || found {
		t.Errorf("car heating's settings: %v %v", found, err)
	}
	if runs, err := s.RecentClimateRuns(5); err != nil || len(runs) != 0 {
		t.Errorf("runs = %+v, %v", runs, err)
	}
	if _, err := s.SaveClimateRun(model.ClimateRun{Key: "heat:manual:1", Mode: model.ClimateHeat,
		DepartAt: time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC)}); err != nil {
		t.Errorf("a new decision: %v", err)
	}
}

// EVCC's estimated prices replace Tibber's outlook: its stored outlook goes,
// KNMI's stays.
func TestTibbersOutlookIsDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	last := slices.IndexFunc(migrations, func(m string) bool { return strings.Contains(m, "source = 'tibber'") })
	for _, m := range migrations[:last] {
		if _, err := db.Exec(m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, last)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO forecast_sources (source, last_success_at, payload) VALUES
		('tibber', '2026-11-30T18:00:00Z', '{"validFrom":"2026-11-30"}'),
		('knmi', '2026-12-03T18:00:00Z', '{"days":[]}')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if r, err := s.Forecast("tibber"); err != nil || r != nil {
		t.Errorf("Tibber's outlook = %+v, %v", r, err)
	}
	if r, err := s.Forecast("knmi"); err != nil || r == nil || string(r.Payload) != `{"days":[]}` {
		t.Errorf("KNMI's outlook = %+v, %v", r, err)
	}
}

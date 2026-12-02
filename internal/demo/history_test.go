package demo

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/store"
)

var ams = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		panic(err)
	}
	return loc
}()

// Monday 9 November 2026, 19:00 in Amsterdam.
var now = time.Date(2026, 11, 9, 19, 0, 0, 0, ams)

func TestHistoryIsAYearOfPlausibleDaysBeforeToday(t *testing.T) {
	days := History(now, ams, HistoryDays)
	if len(days) != HistoryDays || days[0].Date != "2025-11-09" || days[len(days)-1].Date != "2026-11-08" {
		t.Fatalf("%d days from %s to %s", len(days), days[0].Date, days[len(days)-1].Date)
	}
	for _, d := range days {
		if *d.PriceMin > *d.PriceAvg || *d.PriceAvg > *d.PriceMax || *d.PriceMin < -0.1 || *d.PriceMax > 0.7 {
			t.Errorf("%s prices %v ≤ %v ≤ %v", d.Date, *d.PriceMin, *d.PriceAvg, *d.PriceMax)
		}
		if *d.WindBft < 1 || *d.WindBft > 8 || *d.SunshinePct < 0 || *d.SunshinePct > 100 || *d.SolarKWh < 0 {
			t.Errorf("%s weather wind %d sun %d solar %v", d.Date, *d.WindBft, *d.SunshinePct, *d.SolarKWh)
		}
		if *d.DistanceKm < 0 || (*d.DistanceKm == 0) != (*d.EnergyKWh == 0) {
			t.Errorf("%s driving %v km, %v kWh", d.Date, *d.DistanceKm, *d.EnergyKWh)
		}
		// Complete days, so charge extra can compare with them.
		if d.PriceHours < 23 {
			t.Errorf("%s covers %v h", d.Date, d.PriceHours)
		}
	}
	// The clock change: 29 March 2026 has 23 hours, 25 October 25.
	for _, d := range days {
		if (d.Date == "2026-03-29" && d.PriceHours != 23) || (d.Date == "2026-10-25" && d.PriceHours != 25) {
			t.Errorf("%s covers %v h", d.Date, d.PriceHours)
		}
	}
	// Summer is sunnier and its lowest prices are deeper than winter's.
	month := func(prefix string) (sun, low float64) {
		n := 0.0
		for _, d := range days {
			if d.Date[:7] == prefix {
				sun, low, n = sun+float64(*d.SunshinePct), low+*d.PriceMin, n+1
			}
		}
		return sun / n, low / n
	}
	julySun, julyLow := month("2026-07")
	janSun, janLow := month("2026-01")
	if julySun <= janSun || julyLow >= janLow {
		t.Errorf("July sun %.0f%% low €%.3f, January sun %.0f%% low €%.3f", julySun, julyLow, janSun, janLow)
	}
}

func TestHistoryGivesEachDateTheSameFigures(t *testing.T) {
	a := History(now, ams, 30)
	b := History(now.Add(36*time.Hour), ams, 31)
	// One day later, the same dates have the same figures.
	if !reflect.DeepEqual(a[1:], b[:29]) {
		t.Fatal("the same date should always get the same figures")
	}
}

func TestSeedHistoryKeepsRecordedDays(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "demo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	low := 0.4
	recorded := model.DayStats{Date: "2026-11-05", PriceMin: &low, PriceAvg: &low, PriceMax: &low, PriceHours: 24,
		UpdatedAt: time.Date(2026, 11, 5, 23, 45, 0, 0, ams)}
	if err := st.SaveDayStats(recorded); err != nil {
		t.Fatal(err)
	}
	if err := SeedHistory(st, now, ams, 10); err != nil {
		t.Fatal(err)
	}
	// Again: nothing changes.
	if err := SeedHistory(st, now, ams, 10); err != nil {
		t.Fatal(err)
	}
	days, err := st.DayStats("", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 10 || days[0].Date != "2026-10-30" || days[9].Date != "2026-11-08" {
		t.Fatalf("%d days from %s to %s", len(days), days[0].Date, days[len(days)-1].Date)
	}
	for _, d := range days {
		if d.Date == "2026-11-05" && (*d.PriceMin != 0.4 || d.WindBft != nil) {
			t.Errorf("the recorded day was replaced: %+v", d)
		}
		if d.Date == "2026-11-09" {
			t.Error("today is left to the planner")
		}
	}
}

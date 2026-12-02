package demo

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
	"time"

	"github.com/diogoap/evcc-planner/internal/localtime"
	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/store"
)

// HistoryDays is how many past days SeedHistory fills: a year, so every
// period of the price history chart has data.
const HistoryDays = 365

// SeedHistory fills the price history with sample days for the `days` days
// before today, so the demo's chart always has something to show. Days
// already saved (recorded by the planner itself) are kept as they are.
func SeedHistory(s *store.Store, now time.Time, loc *time.Location, days int) error {
	today := localtime.StartOfDay(now, loc)
	from := localtime.AddDays(today, -days).Format(localtime.DateLayout)
	to := localtime.AddDays(today, -1).Format(localtime.DateLayout)
	saved, err := s.DayStats(from, to)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, d := range saved {
		have[d.Date] = true
	}
	return s.InTx(func(tx *store.Store) error {
		for _, d := range History(now, loc, days) {
			if have[d.Date] {
				continue
			}
			if err := tx.SaveDayStats(d); err != nil {
				return err
			}
		}
		return nil
	})
}

// History makes the sample days, oldest first. Each date always gets the
// same figures, shaped like a Dutch dynamic tariff (EUR/kWh incl. VAT) and
// the demo's driving: dearer and windier in winter, sunnier with deeper
// midday lows in summer, cheaper at weekends and on windy days, school runs
// on weekdays.
func History(now time.Time, loc *time.Location, days int) []model.DayStats {
	today := localtime.StartOfDay(now, loc)
	out := make([]model.DayStats, 0, days)
	for i := days; i >= 1; i-- {
		day := localtime.AddDays(today, -i)
		out = append(out, sampleDay(day, localtime.AddDays(day, 1)))
	}
	return out
}

func sampleDay(day, end time.Time) model.DayStats {
	date := day.Format(localtime.DateLayout)
	h := fnv.New64a()
	h.Write([]byte(date))
	r := rand.New(rand.NewPCG(h.Sum64(), 0x5eed))
	noise := func(spread float64) float64 { return (r.Float64()*2 - 1) * spread }

	// +1 in mid-January, -1 in mid-July.
	winter := math.Cos(2 * math.Pi * float64(day.YearDay()-15) / 365.25)
	summer := (1 - winter) / 2 // 0 in winter, 1 in summer
	weekend := day.Weekday() == time.Saturday || day.Weekday() == time.Sunday

	wind := clampInt(int(math.Round(3.5+winter+noise(2.2))), 1, 8)
	sun := clampInt(int(math.Round(22+28*summer+noise(22))), 0, 95)
	solar := (5 + 25*summer) * (0.25 + 0.75*float64(sun)/100)

	avg := 0.235 + 0.035*winter - 0.012*float64(wind-3) + noise(0.025)
	if weekend {
		avg -= 0.02
	}
	low := avg - 0.07 - 0.16*summer*float64(sun)/100 + noise(0.015)
	high := avg + 0.12 + 0.03*winter + noise(0.03)

	km := 24.0 // two school runs
	switch {
	case weekend:
		km = []float64{0, 0, 18, 37, 52}[r.IntN(5)]
	case r.IntN(4) == 0:
		km += 76 // an office visit
	}
	kwh := km * (0.17 + 0.02*(winter+1)/2) // more in winter

	return model.DayStats{
		Date:        date,
		PriceMin:    ptr(round(low, 4)),
		PriceAvg:    ptr(round(avg, 4)),
		PriceMax:    ptr(round(high, 4)),
		PriceHours:  end.Sub(day).Hours(),
		DistanceKm:  ptr(km),
		EnergyKWh:   ptr(round(kwh, 2)),
		WindBft:     &wind,
		SunshinePct: &sun,
		SolarKWh:    ptr(round(solar, 1)),
		UpdatedAt:   end.Add(-15 * time.Minute),
	}
}

func ptr[T any](v T) *T { return &v }

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func clampInt(v, lo, hi int) int { return min(max(v, lo), hi) }

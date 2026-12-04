package evcc

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/clock"
)

var day = time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

// quarters returns n quarter-hour rates from start with value(i).
func quarters(start time.Time, n int, estimate bool, value func(i int) float64) []Rate {
	out := make([]Rate, n)
	for i := range out {
		t := start.Add(time.Duration(i) * 15 * time.Minute)
		out[i] = Rate{Start: t, End: t.Add(15 * time.Minute), Value: value(i), Estimate: estimate}
	}
	return out
}

func TestEstimateMarkInBothForms(t *testing.T) {
	body := `{"forecast":{
		"grid":[[1796342400,1796343300,0.30],[1796343300,1796344200,0.31,1]],
		"planner":[{"start":"2026-12-04T00:00:00Z","end":"2026-12-04T00:15:00Z","value":0.30},
			{"start":"2026-12-04T00:15:00Z","end":"2026-12-04T00:30:00Z","value":0.29,"estimate":true}]}}`
	st, err := ParseState([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	// The grid's estimated row is never published.
	if len(st.PriceSlots) != 1 || st.PriceSlots[0].Value != 0.30 || st.PriceSlots[0].Estimate {
		t.Errorf("published = %+v", st.PriceSlots)
	}
	// With a planner forecast, its rows after the published end are the
	// estimates, whatever the grid's own marks say.
	if len(st.EstimateSlots) != 1 || st.EstimateSlots[0].Value != 0.29 || !st.EstimateSlots[0].Estimate {
		t.Errorf("estimates = %+v", st.EstimateSlots)
	}
}

func TestSplitPricesKeepsEstimatesApart(t *testing.T) {
	published := quarters(day, 96, false, func(i int) float64 { return 0.20 + float64(i%8)/100 })
	// The planner repeats today's prices, adds tomorrow's before the supplier
	// publishes them, then estimates.
	planner := append(append(quarters(day, 96, false, func(i int) float64 { return published[i].Value }),
		quarters(day.Add(24*time.Hour), 96, false, func(int) float64 { return 0.25 })...),
		quarters(day.Add(48*time.Hour), 40, true, func(int) float64 { return 0.22 })...)
	p := SplitPrices(published, planner)
	if len(p.Published) != 96 {
		t.Fatalf("published = %d slots", len(p.Published))
	}
	// Only the supplier publishes: the planner's EPEX prices for tomorrow are
	// estimates too.
	if len(p.Estimates) != 136 || !p.Estimates[0].Start.Equal(day.Add(24*time.Hour)) {
		t.Fatalf("estimates = %d from %v", len(p.Estimates), p.Estimates[0].Start)
	}
	for _, r := range p.Estimates {
		if !r.Estimate {
			t.Fatalf("estimate without its mark: %+v", r)
		}
	}
	if p.Check.SameSource || p.Check.Compared != 24*time.Hour || p.Check.Offset != 0 {
		t.Errorf("check = %+v", p.Check)
	}
}

func TestSplitPricesComparesHourlyWithQuarterHours(t *testing.T) {
	// Quarter-hourly grid prices; an hourly planner forecast 13.6 ct below
	// their hourly average (VAT without the charge).
	grid := quarters(day, 16, false, func(i int) float64 { return 0.30 + float64(i%4)/100 })
	var planner []Rate
	for h := 0; h < 4; h++ {
		t0 := day.Add(time.Duration(h) * time.Hour)
		planner = append(planner, Rate{Start: t0, End: t0.Add(time.Hour), Value: 0.315 - 0.136})
	}
	planner = append(planner, Rate{Start: day.Add(4 * time.Hour), End: day.Add(5 * time.Hour), Value: 0.2, Estimate: true})
	p := SplitPrices(grid, planner)
	if p.Check.Compared != 4*time.Hour || math.Abs(p.Check.Offset+0.136) > 1e-9 {
		t.Errorf("check = %+v", p.Check)
	}
	if len(p.Estimates) != 1 {
		t.Errorf("estimates = %+v", p.Estimates)
	}
}

func TestSplitPricesWithoutPlanner(t *testing.T) {
	// A merged grid tariff: published, then its own estimates.
	grid := append(quarters(day, 8, false, func(int) float64 { return 0.3 }),
		quarters(day.Add(2*time.Hour), 8, true, func(int) float64 { return 0.25 })...)
	p := SplitPrices(grid, nil)
	if len(p.Published) != 8 || len(p.Estimates) != 8 || !p.Check.SameSource {
		t.Errorf("split = %d published, %d estimates, check %+v", len(p.Published), len(p.Estimates), p.Check)
	}
	// Nothing at all.
	if p := SplitPrices(nil, nil); len(p.Published)+len(p.Estimates) != 0 {
		t.Errorf("empty split = %+v", p)
	}
}

func TestParseStateWithPlannerFixture(t *testing.T) {
	var rows []string
	for i, v := range []float64{0.31, 0.30, 0.29} {
		start := day.Unix() + int64(i)*900
		mark := ""
		if i == 2 {
			mark = ",1"
		}
		rows = append(rows, fmt.Sprintf("[%d,%d,%g%s]", start, start+900, v, mark))
	}
	body := `{"forecast":{"grid":[[` + fmt.Sprint(day.Unix()) + `,` + fmt.Sprint(day.Unix()+1800) + `,0.305]],"planner":[` +
		strings.Join(rows, ",") + `]}}`
	st, err := ParseState([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.PriceSlots) != 1 || len(st.EstimateSlots) != 1 || st.EstimateSlots[0].Value != 0.29 {
		t.Errorf("published %+v, estimates %+v", st.PriceSlots, st.EstimateSlots)
	}
	if st.EstimateCheck.Compared != 30*time.Minute || math.Abs(st.EstimateCheck.Offset) > 0.0051 {
		t.Errorf("check = %+v", st.EstimateCheck)
	}
}

func TestStubPublishesAPlannerForecast(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Amsterdam")
	now := time.Date(2026, 11, 9, 19, 0, 0, 0, loc)
	st, err := NewStub(clock.Fixed{T: now}, loc).State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	published, est := st.PriceSlots, st.EstimateSlots
	if len(published) == 0 || len(est) == 0 {
		t.Fatalf("published %d, estimates %d", len(published), len(est))
	}
	if !est[0].Start.Equal(published[len(published)-1].End) {
		t.Errorf("estimates start %v, published end %v", est[0].Start, published[len(published)-1].End)
	}
	// To the end of the week shown: Sun 15 Nov.
	if end := est[len(est)-1].End.In(loc); !end.Equal(time.Date(2026, 11, 16, 0, 0, 0, 0, loc)) {
		t.Errorf("estimates end %v", end)
	}
	// Its published part repeats the grid's, so the scales match.
	if st.EstimateCheck.Compared == 0 || st.EstimateCheck.Offset != 0 {
		t.Errorf("check = %+v", st.EstimateCheck)
	}
}

package evcc

import (
	"sort"
	"time"
)

// Prices are EVCC's grid prices split into the published ones and the
// estimated ones after them.
type Prices struct {
	// Published are the grid tariff's prices without EVCC's estimate mark:
	// what the supplier has published (today, tomorrow from about 14:00).
	Published []Rate
	// Estimates follow the last published price: EVCC's planner forecast
	// (such as EPEX Predictor), or the grid tariff's own estimates when no
	// planner forecast is set. Each has Estimate set.
	Estimates []Rate
	// Check compares the planner forecast with the published prices.
	Check PriceCheck
}

// PriceCheck tells whether the estimates are on the scale of the prices you
// pay: EVCC's planner forecast has its own charges and tax, which must match
// the grid tariff's.
type PriceCheck struct {
	// SameSource: the estimates come from the grid tariff itself, so there is
	// nothing to compare.
	SameSource bool
	// Compared is how long both had a published price.
	Compared time.Duration
	// Offset is the median of planner minus grid over that time, EUR/kWh.
	Offset float64
}

// SplitPrices splits EVCC's grid and planner forecasts. Rows EVCC marks as
// estimates never count as published, whichever forecast they are in.
func SplitPrices(grid, planner []Rate) Prices {
	grid, planner = sorted(grid), sorted(planner)
	var p Prices
	var gridEstimates []Rate
	for _, r := range grid {
		if r.Estimate {
			gridEstimates = append(gridEstimates, r)
		} else {
			p.Published = append(p.Published, r)
		}
	}
	var end time.Time
	if n := len(p.Published); n > 0 {
		end = p.Published[n-1].End
	}
	from := planner
	if len(planner) == 0 {
		from, p.Check.SameSource = gridEstimates, true
	}
	for _, r := range from {
		// The planner's own published part (EPEX prices before the
		// supplier's) is an estimate too: only the grid tariff publishes.
		if !r.Start.Before(end) {
			r.Estimate = true
			p.Estimates = append(p.Estimates, r)
		}
	}
	if len(planner) > 0 {
		p.Check.Compared, p.Check.Offset = compare(p.Published, planner)
	}
	return p
}

// compare matches each published planner row with the grid's time-weighted
// average over the same interval, where the grid covers all of it, and
// returns how long was compared and the median difference (planner − grid).
// Matching intervals rather than start times copes with hourly against
// quarter-hourly rows.
func compare(grid, planner []Rate) (time.Duration, float64) {
	type diff struct {
		value  float64
		weight time.Duration
	}
	var diffs []diff
	var total time.Duration
	for _, r := range planner {
		if r.Estimate || !r.End.After(r.Start) {
			continue
		}
		var sum float64
		var covered time.Duration
		for _, g := range grid {
			if !g.End.After(r.Start) {
				continue
			}
			if !g.Start.Before(r.End) {
				break
			}
			d := minTime(g.End, r.End).Sub(maxTime(g.Start, r.Start))
			sum += g.Value * d.Hours()
			covered += d
		}
		dur := r.End.Sub(r.Start)
		if covered < dur {
			continue
		}
		diffs = append(diffs, diff{r.Value - sum/dur.Hours(), dur})
		total += dur
	}
	if total == 0 {
		return 0, 0
	}
	sort.Slice(diffs, func(i, j int) bool { return diffs[i].value < diffs[j].value })
	var acc time.Duration
	for _, d := range diffs {
		acc += d.weight
		if 2*acc >= total {
			return total, d.value
		}
	}
	return total, diffs[len(diffs)-1].value
}

func sorted(rr []Rate) []Rate {
	out := append([]Rate(nil), rr...)
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

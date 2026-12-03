package advice

import (
	"math"
	"sort"
	"time"
)

// Slot is a published price interval, EUR/kWh including VAT.
type Slot struct {
	Start time.Time
	End   time.Time
	Price float64
}

// WindowCheck compares charge extra in a window chosen elsewhere (AI mode)
// with the next chance to charge, lowest with lowest, as the automatic
// rules compare a day's blocks with the next day's lowest price.
type WindowCheck struct {
	// Price is what the extra charge costs: the average of the window's
	// cheapest slots that charge it.
	Price float64
	// Reference is the lowest price after the window (see CheckWindow);
	// nil when there is nothing to compare with. LowestAt is when that
	// lowest published price starts.
	Reference *Reference
	LowestAt  time.Time
	// OK: Price is at least the minimum saving below Reference, or there
	// is no reference to compare with.
	OK bool
}

// afterWindow is how far after a window its price is compared: a day,
// so the next night is in it.
const afterWindow = 24 * time.Hour

// CheckWindow checks charge extra that needs hours of charging in the
// window [from, until): its cheapest slots must cost at least minSaving
// less than the lowest published price in the day after the window. When
// no published price follows the window, fallback (the next day's
// expected lowest, or the past days' average lowest) is the reference.
// ok is false when no published slot is in the window.
func CheckWindow(slots []Slot, from, until time.Time, hours float64, fallback *Reference, minSaving float64) (WindowCheck, bool) {
	type part struct {
		price, hours float64
	}
	var in []part
	var low *Slot
	end := until.Add(afterWindow)
	for i, s := range slots {
		if start, stop := maxTime(s.Start, from), minTime(s.End, until); stop.After(start) {
			in = append(in, part{s.Price, stop.Sub(start).Hours()})
		}
		if !s.Start.Before(until) && s.Start.Before(end) && (low == nil || s.Price < low.Price) {
			low = &slots[i]
		}
	}
	if len(in) == 0 {
		return WindowCheck{}, false
	}
	sort.SliceStable(in, func(i, j int) bool { return in[i].price < in[j].price })
	hours = math.Max(hours, 0.25)
	var sum, got float64
	for _, p := range in {
		h := math.Min(p.hours, hours-got)
		if h <= 0 {
			break
		}
		sum += p.price * h
		got += h
	}
	c := WindowCheck{Price: sum / got, OK: true}
	if low != nil {
		c.Reference = &Reference{Value: low.Price, Basis: RefPublished, Detail: "the lowest published price after it"}
		c.LowestAt = low.Start
	}
	if c.Reference == nil {
		c.Reference = fallback
	}
	if c.Reference != nil {
		c.OK = c.Price+minSaving <= c.Reference.Value+1e-9
	}
	return c, true
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

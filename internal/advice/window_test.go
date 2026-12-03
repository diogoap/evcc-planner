package advice

import (
	"testing"
	"time"
)

// quarter-hour slots from Monday 12:00 to end, at price(t).
func windowSlots(end time.Time, price func(time.Time) float64) []Slot {
	var out []Slot
	for t := sameDay(12, 0); t.Before(end); t = t.Add(15 * time.Minute) {
		out = append(out, Slot{Start: t, End: t.Add(15 * time.Minute), Price: price(t)})
	}
	return out
}

// A night at €0.45 against a day at €0.90 and the next night at €0.44.
func nights(t time.Time) float64 {
	if h := t.Hour(); h >= 7 && h < 23 {
		return 0.90
	}
	if t.Day() == 10 && t.Hour() >= 23 {
		return 0.44
	}
	return 0.45
}

func TestCheckWindowComparesLowestWithLowest(t *testing.T) {
	from, until := sameDay(23, 0), sameDay(23, 0).Add(8*time.Hour)

	// The next night is as cheap: no saving, although the night is half
	// the next day's average.
	c, ok := CheckWindow(windowSlots(sameDay(24+24, 0), nights), from, until, 2, nil, 0.05)
	if !ok || c.OK || c.Reference == nil || c.Reference.Basis != RefPublished || c.Reference.Value != 0.44 ||
		!c.LowestAt.Equal(sameDay(24+23, 0)) {
		t.Fatalf("check = %+v, want no saving against the next night's €0.44", c)
	}
	if c.Price < 0.4499 || c.Price > 0.4501 {
		t.Errorf("price = %.3f, want the window's €0.45", c.Price)
	}

	// A cheap hour in the window: the extra charge's two hours average its
	// €0.20 and the night's €0.45, €0.325, still €0.115 below €0.44.
	cheap := func(t time.Time) float64 {
		if t.Day() == 10 && t.Hour() == 2 {
			return 0.20
		}
		return nights(t)
	}
	c, _ = CheckWindow(windowSlots(sameDay(24+24, 0), cheap), from, until, 2, nil, 0.05)
	if !c.OK || c.Price < 0.3249 || c.Price > 0.3251 {
		t.Errorf("cheap hour: %+v, want OK at €0.325", c)
	}

	// The day after the window (until Wednesday 07:00) counts, not later:
	// a cheaper Wednesday morning doesn't stop it.
	far := func(t time.Time) float64 {
		if t.Day() == 11 && t.Hour() >= 7 && t.Hour() < 10 {
			return 0.10
		}
		return cheap(t)
	}
	if c, _ := CheckWindow(windowSlots(sameDay(24+48, 0), far), from, until, 2, nil, 0.05); !c.OK || c.Reference.Value != 0.44 {
		t.Errorf("a cheaper night after the day: %+v", c)
	}
}

func TestCheckWindowFallsBackWithoutLaterPrices(t *testing.T) {
	// Prices end with the window: the past days' average lowest is the
	// reference.
	from, until := sameDay(23, 0), sameDay(24+7, 0)
	slots := windowSlots(until, nights)
	history := &Reference{Value: 0.38, Basis: RefHistory, Days: 7}
	c, ok := CheckWindow(slots, from, until, 1, history, 0.05)
	if !ok || c.OK || c.Reference != history {
		t.Errorf("against the history: %+v", c)
	}
	if c, _ := CheckWindow(slots, from, until, 1, &Reference{Value: 0.60, Basis: RefHistory}, 0.05); !c.OK {
		t.Errorf("against a dearer history: %+v", c)
	}
	// Nothing to compare with: the window is kept.
	if c, _ := CheckWindow(slots, from, until, 1, nil, 0.05); !c.OK || c.Reference != nil {
		t.Errorf("without a reference: %+v", c)
	}
	// No published slot in the window: nothing to check.
	if _, ok := CheckWindow(slots, until, until.Add(time.Hour), 1, history, 0.05); ok {
		t.Error("checked a window without prices")
	}
}

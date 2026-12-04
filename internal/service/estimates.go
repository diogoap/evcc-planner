package service

import (
	"fmt"
	"math"
	"time"

	"github.com/diogoap/evcc-planner/internal/config"
	"github.com/diogoap/evcc-planner/internal/evcc"
)

// Estimated prices are EVCC's planner forecast after the published prices
// (such as EPEX Predictor's, a week ahead). They are never published: they
// stay out of the EVCC state's PriceSlots, which every rule treats as
// published, and only the reads named in AUTOMATION.md use them.

// ConnPriceForecast names the estimated prices' connection.
const ConnPriceForecast = "Price forecast"

const (
	// estimateTolerance is how far EVCC's planner forecast may sit from the
	// published prices it shares with the grid tariff (median, EUR/kWh): its
	// own charges and tax must match the tariff's.
	estimateTolerance = 0.005
	// estimateMinCompared is how long both must have published prices to
	// compare them; a constant offset shows within the hour.
	estimateMinCompared = time.Hour
)

// estimateState is what the planner can do with EVCC's estimates: the usable
// slots (none unless the status is ok or stub) and how its connection reads.
type estimateState struct {
	slots              []evcc.Rate
	status, detail, fx string
}

func (s *Service) estimateState(snap evccSnapshot) estimateState {
	if !s.evccFresh(snap) {
		// EVCC's own connection says why; the health line lists it once.
		return estimateState{status: "error", detail: "No estimates while EVCC doesn't answer"}
	}
	st, now := snap.state, s.now()
	var est []evcc.Rate
	for _, r := range st.EstimateSlots {
		if r.End.After(now) {
			est = append(est, r)
		}
	}
	check := st.EstimateCheck
	mismatch := !check.SameSource && (check.Compared < estimateMinCompared || math.Abs(check.Offset) > estimateTolerance)
	switch {
	case len(est) == 0:
		return estimateState{status: "not_configured",
			detail: "Add a planner forecast in EVCC (Configuration → Planner forecast, e.g. EPEX Predictor) for prices after tomorrow"}
	case len(st.PriceSlots) == 0:
		return estimateState{status: "not_configured", detail: "No published prices to compare the estimates with"}
	// A planner forecast can't match a fixed tariff; that explains it.
	case mismatch && fixedTariff(st.PriceSlots):
		return estimateState{status: "not_configured", detail: "Not used with a fixed tariff"}
	case !check.SameSource && check.Compared < estimateMinCompared:
		return estimateState{status: "error",
			detail: "EVCC's planner forecast shares no published prices with your tariff to compare with",
			fx:     "Choose a planner forecast in EVCC that also lists today's prices, such as EPEX Predictor."}
	case !check.SameSource && math.Abs(check.Offset) > estimateTolerance:
		side := "below"
		if check.Offset > 0 {
			side = "above"
		}
		return estimateState{status: "error",
			detail: fmt.Sprintf("%.1f ct/kWh %s your prices on published slots", math.Abs(check.Offset)*100, side),
			fx:     "Set the charge and tax in EVCC's planner forecast so its prices match your tariff (see the README)."}
	}
	source := "EVCC's planner forecast"
	if check.SameSource {
		source = "EVCC's grid tariff"
	}
	status := "ok"
	if s.Cfg.EVCC.Mode == config.ModeStub {
		status = "stub"
	}
	return estimateState{slots: est, status: status,
		detail: fmt.Sprintf("Estimated prices until %s (%s)", dateTimeText(est[len(est)-1].End, s.loc()), source)}
}

// estimates returns the usable estimated prices still ahead, or none.
func (s *Service) estimates() []evcc.Rate {
	return s.estimateState(s.snapshot()).slots
}

// estimateConnection reports the estimated prices under Settings →
// Connections.
func (s *Service) estimateConnection() ConnectionView {
	snap := s.snapshot()
	e := s.estimateState(snap)
	c := ConnectionView{Name: ConnPriceForecast, Mode: s.Cfg.EVCC.Mode, Status: e.status, Detail: e.detail, Fix: e.fx}
	if e.slots != nil && !snap.okAt.IsZero() {
		c.LastSuccessAt = &snap.okAt
	}
	return c
}

// fixedTariff reports whether the published prices look fixed: at most three
// distinct prices over at least six hours.
func fixedTariff(slots []evcc.Rate) bool {
	if len(slots) == 0 || slots[len(slots)-1].End.Sub(slots[0].Start) < 6*time.Hour {
		return false
	}
	seen := map[float64]bool{}
	for _, r := range slots {
		seen[math.Round(r.Value*10000)] = true
		if len(seen) > 3 {
			return false
		}
	}
	return true
}

package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/evcc"
	"github.com/diogoap/evcc-planner/internal/service"
)

// estimating is the demo EVCC with its planner forecast changed by edit.
type estimating struct {
	*evcc.Stub
	edit func(*evcc.State)
}

func (e *estimating) State(ctx context.Context) (*evcc.State, error) {
	st, err := e.Stub.State(ctx)
	if err == nil && e.edit != nil {
		e.edit(st)
	}
	return st, err
}

// serviceConnection is a connection as the service reports it.
func serviceConnection(t *testing.T, ta *testApp, name string) service.ConnectionView {
	t.Helper()
	list, err := ta.app.Service.Connections()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %s connection in %+v", name, list)
	return service.ConnectionView{}
}

func TestDemoPriceForecastConnection(t *testing.T) {
	ta := newTestApp(t, "")
	c := serviceConnection(t, ta, service.ConnPriceForecast)
	// The demo's estimates run to the end of the week shown.
	if c.Status != "stub" || c.Detail != "Estimated prices until Mon 16 Nov, 00:00 (EVCC's planner forecast)" ||
		c.LastSuccessAt == nil {
		t.Errorf("connection = %+v", c)
	}
	st := ta.app.Service.Status()
	if len(st.EstimateSlots) == 0 || !st.EstimateSlots[0].Estimate {
		t.Fatalf("status estimates = %+v", st.EstimateSlots)
	}
	// Estimates never pass for published prices.
	last := st.PriceSlots[len(st.PriceSlots)-1]
	if last.Estimate || !last.End.Equal(time.Date(2026, 11, 11, 0, 0, 0, 0, ams)) ||
		!st.EstimateSlots[0].Start.Equal(last.End) {
		t.Errorf("published end %v, first estimate %v", last.End, st.EstimateSlots[0].Start)
	}
}

func TestPriceForecastStates(t *testing.T) {
	for _, c := range []struct {
		name   string
		edit   func(*evcc.State)
		status string
		detail string
		usable bool
	}{
		{"none", func(st *evcc.State) { st.EstimateSlots = nil }, "not_configured", "Add a planner forecast in EVCC", false},
		{"scale off", func(st *evcc.State) { st.EstimateCheck.Offset = -0.1357 }, "error",
			"13.6 ct/kWh below your prices on published slots", false},
		{"too little to compare", func(st *evcc.State) { st.EstimateCheck.Compared = 30 * time.Minute }, "error",
			"shares no published prices", false},
		{"fixed tariff", func(st *evcc.State) {
			for i := range st.PriceSlots {
				st.PriceSlots[i].Value = 0.25
			}
			st.EstimateCheck.Offset = -0.04
		}, "not_configured", "Not used with a fixed tariff", false},
		// Flat published prices the forecast matches: no fixed tariff.
		{"flat but matching", func(st *evcc.State) {
			for i := range st.PriceSlots {
				st.PriceSlots[i].Value = 0.25
			}
		}, "stub", "Estimated prices until", true},
		{"from the grid tariff", func(st *evcc.State) { st.EstimateCheck = evcc.PriceCheck{SameSource: true} }, "stub",
			"(EVCC's grid tariff)", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta := newTestApp(t, "")
			ta.app.Service.UseIntegrations(func(i *service.Integrations) {
				i.EVCC = &estimating{Stub: ta.app.Stub, edit: c.edit}
			})
			ta.poll()
			got := serviceConnection(t, ta, service.ConnPriceForecast)
			if got.Status != c.status || !strings.Contains(got.Detail, c.detail) {
				t.Errorf("connection = %+v", got)
			}
			if c.status == "error" && got.Fix == "" {
				t.Error("an error says what to do")
			}
			if usable := len(ta.app.Service.Status().EstimateSlots) > 0; usable != c.usable {
				t.Errorf("estimates usable = %v", usable)
			}
		})
	}
}

func TestPriceForecastWaitsForEVCC(t *testing.T) {
	ta := newTestApp(t, "")
	// EVCC's last answer was at 19:00, more than three checks ago.
	ta.at(time.Date(2026, 11, 9, 19, 4, 0, 0, ams))
	if c := serviceConnection(t, ta, service.ConnPriceForecast); c.Status != "error" || c.Fix != "" {
		t.Errorf("connection = %+v", c)
	}
	// The health line lists the outage once, under EVCC.
	var names []string
	for _, h := range ta.app.Service.Status().Health {
		names = append(names, h.Name)
	}
	if strings.Contains(strings.Join(names, ","), service.ConnPriceForecast) || !strings.Contains(strings.Join(names, ","), "EVCC") {
		t.Errorf("health = %v", names)
	}
	if len(ta.app.Service.Status().EstimateSlots) != 0 {
		t.Error("no estimates while EVCC doesn't answer")
	}
}

func TestEstimatesAreNoNewPrices(t *testing.T) {
	ta := newTestApp(t, "")
	newPublishing(ta, 0.30, 0.25)
	// Estimates reaching further are no publication.
	before := ta.app.Service.Status().PriceSlots
	ta.poll()
	if err := ta.app.Service.ReviewNewPrices(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, _ := ta.app.Store.Meta("prices.published"); v != "" {
		t.Errorf("estimates counted as new prices at %s", v)
	}
	if after := ta.app.Service.Status().PriceSlots; len(after) != len(before) {
		t.Errorf("published slots %d → %d", len(before), len(after))
	}
}

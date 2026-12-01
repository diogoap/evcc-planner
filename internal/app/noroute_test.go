package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/routes"
	"github.com/diogoap/evcc-planner/internal/service"
)

// abroadRouter finds no drive to an address with "abroad" in it, as
// Google Routes answers for an airport across the ocean, and counts those
// lookups. Other drives come from the stub.
type abroadRouter struct {
	routes.Router
	calls int
}

func (a *abroadRouter) Compute(ctx context.Context, points []string, at *time.Time) ([]routes.Route, error) {
	for _, p := range points {
		if strings.Contains(p, "abroad") {
			a.calls++
			return nil, routes.ErrNoRoute
		}
	}
	return a.Router.Compute(ctx, points, at)
}

func TestTripsWithoutARoute(t *testing.T) {
	ta := newTestApp(t, "")
	ta.json("POST", "/api/demo/reset", map[string]any{}, http.StatusNoContent, nil)
	ta.notifications(nil)
	ta.phone().Take()
	router := &abroadRouter{Router: routes.Stub{}}
	ta.app.Service.UseIntegrations(func(i *service.Integrations) {
		i.Routes = &routes.Resolver{Router: router, Cache: ta.app.Store, Clock: i.Routes.Clock, Location: i.Routes.Location, TTL: i.Routes.TTL}
	})
	keys := map[string]string{}
	for _, trip := range []struct{ title, start string }{{"Flight", "10:00"}, {"Ferry", "14:00"}} {
		var out struct{ Key string }
		ta.json("POST", "/api/trips", map[string]any{
			"title": trip.title, "destination": trip.title + " terminal abroad", "date": "2026-11-12", "start": trip.start,
		}, http.StatusCreated, &out)
		keys[trip.title] = out.Key
	}

	// Each trip is asked about once, and left out of the plan.
	ta.check()
	ta.expectSent("Is this a car trip?", "No route found", "No route found")
	n := ta.notification("no_route:" + keys["Flight"])
	if n.Message != `"Flight" on Thu 12 Nov at 10:00, Flight terminal abroad: Google Routes finds no drive there, `+
		`so the trip is left out of the plan. Set a distance or another address in the planner.` ||
		!slices.Equal(n.Verbs, []string{model.VerbNoTrip, model.VerbView}) {
		t.Errorf("notification = %+v", n)
	}
	p := ta.plan()
	if i, _ := p.trip(keys["Flight"]); p.Trips[i].Enabled || p.Trips[i].Disabled != "No route found for this address" {
		t.Errorf("trip = %+v", p.Trips[i])
	}

	// The answer is kept: building the plan again asks Google Routes
	// nothing, and it still counts as working.
	asked := router.calls
	ta.check()
	ta.plan()
	ta.expectSent()
	if router.calls != asked {
		t.Errorf("asked %d more times for drives without a route", router.calls-asked)
	}
	expectHealth(t, ta.health())

	// A distance set by hand puts the trip in the plan: the question goes.
	ta.json("PATCH", "/api/trips/"+keys["Ferry"], map[string]any{"distanceOverrideKm": 30}, http.StatusOK, nil)
	ta.check()
	ta.expectSent("-No route found")
	if n := ta.notification("no_route:" + keys["Ferry"]); n.State != model.NotifyDone || n.Note != "No longer needed" {
		t.Errorf("ferry notification = %+v", n)
	}

	// Not a trip turns the trip off.
	ta.json("POST", "/api/demo/notification-action", map[string]any{"action": "EVCCP_NOTRIP_" + itoa(n.ID)}, http.StatusNoContent, nil)
	ta.expectSent("-No route found")
	id, _ := strconv.ParseInt(strings.TrimPrefix(keys["Flight"], "manual:"), 10, 64)
	if m, err := ta.app.Store.ManualTrip(id); err != nil || m.Enabled {
		t.Errorf("flight after Not a trip = %+v %v", m, err)
	}
	if n := ta.notification(n.Key); n.State != model.NotifyDone || n.Note != "Trip turned off" {
		t.Errorf("flight notification = %+v", n)
	}
	ta.check()
	ta.expectSent()
}

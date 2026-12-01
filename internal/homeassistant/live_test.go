//go:build live

package homeassistant

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/config"
	"github.com/diogoap/evcc-planner/internal/model"
)

// TestLiveHomeAssistant lists the real Home Assistant's battery, range, and
// timestamp sensors (HA_URL, only read by this test, and HA_TOKEN from the
// environment or .env) and reads each battery sensor as the planner
// would. It only reads. The car's sensors are chosen under Settings →
// Connections.
func TestLiveHomeAssistant(t *testing.T) {
	cfg, err := config.Load(config.Options{
		Path: "../../config.yaml", LocalPath: "../../config.local.yaml", EnvFile: "../../.env",
	})
	if err != nil {
		t.Fatal(err)
	}
	ha := cfg.HomeAssistant
	if ha.Mode != config.ModeLive {
		t.Skip("homeassistant.mode is not live")
	}
	if ha.Token == "" {
		t.Skipf("set %s to a long-lived access token, e.g. in .env", ha.TokenEnv)
	}
	conn := model.DefaultConnectionSettings()
	conn.HAURL = liveAddress(t, "HA_URL", "http://192.0.2.20:8123")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := &HTTPClient{BaseURL: conn.HAURL, Token: ha.Token, HTTP: &http.Client{Timeout: conn.HATimeout()}, Location: cfg.Location}

	states, err := c.States(ctx)
	if err != nil {
		t.Fatalf("list %s/api/states: %v", conn.HAURL, err)
	}
	byID := map[string]EntityState{}
	for _, e := range states {
		byID[e.EntityID] = e
	}
	sensors := Candidates(states)
	for _, sn := range sensors {
		e := byID[sn.EntityID]
		line := fmt.Sprintf("%-8s %s = %s %s (%s)", sn.Kind, sn.EntityID, sn.State, sn.Unit, sn.Name)
		switch sn.Kind {
		case KindBattery:
			if r, err := ParseSoC(e); err != nil {
				line += " · not usable: " + err.Error()
			} else {
				line += fmt.Sprintf(" · reading %.1f%% at %s (%s ago)", r.Percent,
					r.ObservedAt.In(cfg.Location).Format(time.DateTime), time.Since(r.ObservedAt).Round(time.Minute))
			}
		case KindTimestamp:
			// A candidate for the reading-time sensor: when the car last
			// reported.
			if ts, err := ParseTimestamp(e, cfg.Location); err == nil {
				line += " · " + ts.In(cfg.Location).Format(time.DateTime)
			}
		case KindEfficiency:
			// A candidate for the consumption sensor.
			if _, err := ParseConsumption(e); err != nil {
				line += " · not usable now: " + err.Error()
			}
		case KindTemperature:
			// A candidate for car climate's outside temperature sensor.
			if v, err := ParseTemperature(e); err != nil {
				line += " · not usable now: " + err.Error()
			} else {
				line += fmt.Sprintf(" · %.1f °C, %s ago", v, time.Since(e.Reported()).Round(time.Minute))
			}
		case KindClimate:
			// A candidate for car climate: what it would send to heat and
			// to cool (read only; the climate is never turned on here).
			c, err := ParseClimate(e)
			if err != nil {
				line += " · not usable now: " + err.Error()
				break
			}
			if mode, ok := c.HeatMode(); ok {
				line += fmt.Sprintf(" · would heat in %s at %g °C", mode, c.Clamp(20))
			} else {
				line += fmt.Sprintf(" · no heating mode in %v", c.Modes)
			}
			if mode, ok := c.CoolMode(); ok {
				line += fmt.Sprintf(" · would cool in %s at %g °C", mode, c.Clamp(21))
			} else {
				line += fmt.Sprintf(" · no cooling mode in %v", c.Modes)
			}
			line += fmt.Sprintf(" (range %g–%g)", c.Min, c.Max)
		}
		t.Log(line)
	}
	if len(sensors) == 0 {
		t.Error("no battery (%), distance, timestamp, or consumption sensors found")
	}

	// Phones for notifications (listing only; nothing is sent).
	phones, err := c.Phones(ctx)
	if err != nil {
		t.Fatalf("list notify services: %v", err)
	}
	for _, p := range phones {
		t.Logf("phone    notify.%s", p)
	}
	if len(phones) == 0 {
		t.Log("no notify.mobile_app_* services: install the Companion app to get notifications")
	}
}

// liveAddress reads an address to check from the environment or .env. The
// app reads addresses from Settings → Connections (its database), which live
// tests do not open.
func liveAddress(t *testing.T, key, example string) string {
	t.Helper()
	if v := os.Getenv(key); v != "" {
		return v
	}
	env, err := config.ReadEnvFile("../../.env")
	if err != nil {
		t.Fatal(err)
	}
	if env[key] == "" {
		t.Skipf("set %s to the address to check, e.g. %s=%s make test-live", key, key, example)
	}
	return env[key]
}

package model

import (
	"strings"
	"testing"
)

func TestClimateSettingsValidate(t *testing.T) {
	d := DefaultClimateSettings()
	if err := d.Validate(); err != nil || d.HeatEnabled || d.BelowC != 3 || d.HeatLeadMin != 15 || d.HeatTargetC != 20 ||
		d.HeatAskPlugged || !d.HeatAskUnplugged || d.CoolEnabled || d.AboveC != 25 || d.CoolLeadMin != 15 || d.CoolTargetC != 21 ||
		d.CoolAskPlugged || !d.CoolAskUnplugged {
		t.Fatalf("defaults = %+v, %v", d, err)
	}
	on := d
	on.HeatEnabled, on.CoolEnabled, on.ClimateEntity, on.OutsideEntity = true, true, "climate.car_climate", "sensor.outside_temperature"
	if err := on.Validate(); err != nil {
		t.Fatalf("valid settings: %v", err)
	}
	for name, c := range map[string]struct {
		edit func(*ClimateSettings)
		want string
	}{
		"too cold":       {func(c *ClimateSettings) { c.BelowC = -21 }, "heat below must be between -20 and 15"},
		"too warm":       {func(c *ClimateSettings) { c.BelowC = 16 }, "heat below must be between -20 and 15"},
		"heat lead":      {func(c *ClimateSettings) { c.HeatLeadMin = 4 }, "heating's minutes before departure must be between 5 and 60"},
		"heat target":    {func(c *ClimateSettings) { c.HeatTargetC = 31 }, "heating's target temperature must be between 10 and 30"},
		"cool too low":   {func(c *ClimateSettings) { c.AboveC = 17 }, "cool above must be between 18 and 40"},
		"cool too high":  {func(c *ClimateSettings) { c.AboveC = 41 }, "cool above must be between 18 and 40"},
		"cool lead":      {func(c *ClimateSettings) { c.CoolLeadMin = 61 }, "cooling's minutes before departure must be between 5 and 60"},
		"cool target":    {func(c *ClimateSettings) { c.CoolTargetC = 9 }, "cooling's target temperature must be between 10 and 30"},
		"climate syntax": {func(c *ClimateSettings) { c.ClimateEntity = "Car climate" }, "must be a climate entity"},
		"climate domain": {func(c *ClimateSettings) { c.ClimateEntity = "switch.car_climate" }, "must be a climate entity"},
		"outside domain": {func(c *ClimateSettings) { c.OutsideEntity = "weather.home" }, "outside temperature must be a sensor"},
		"on, no climate": {func(c *ClimateSettings) { c.ClimateEntity = "" }, "choose the car's climate entity"},
		"cooling only, no climate": {func(c *ClimateSettings) { c.HeatEnabled, c.ClimateEntity = false, "" },
			"choose the car's climate entity"},
		"on, no outside sensor": {func(c *ClimateSettings) { c.OutsideEntity = "" }, "choose the outside temperature sensor"},
		"heating only, no outside sensor": {func(c *ClimateSettings) { c.CoolEnabled, c.OutsideEntity = false, "" },
			"choose the outside temperature sensor"},
	} {
		v := on
		c.edit(&v)
		if err := v.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	// Both off, the entities may be left empty.
	if err := DefaultClimateSettings().Validate(); err != nil {
		t.Errorf("off without entities: %v", err)
	}
}

func TestClimateSettingsPerMode(t *testing.T) {
	c := DefaultClimateSettings()
	c.CoolEnabled, c.HeatLeadMin, c.CoolLeadMin, c.HeatAskPlugged = true, 20, 10, true
	yes, no := true, false
	if c.Enabled(ClimateHeat) || !c.Enabled(ClimateCool) || c.LeadMin(ClimateHeat) != 20 || c.LeadMin(ClimateCool) != 10 ||
		c.TargetC(ClimateHeat) != 20 || c.TargetC(ClimateCool) != 21 {
		t.Errorf("per mode = %+v", c)
	}
	// Unknown (nil) counts as unplugged.
	if !c.Asks(ClimateHeat, &yes) || !c.Asks(ClimateHeat, nil) || c.Asks(ClimateCool, &yes) || !c.Asks(ClimateCool, &no) {
		t.Errorf("asks = %+v", c)
	}
}

func TestClimateRunFinal(t *testing.T) {
	for _, c := range []struct {
		run  ClimateRun
		want bool
	}{
		{ClimateRun{Outcome: ClimateOn}, true},
		{ClimateRun{Outcome: ClimateAsked}, false},
		{ClimateRun{Outcome: ClimateFailed, Retry: true}, false},
		{ClimateRun{Outcome: ClimateFailed}, true},
		{ClimateRun{Outcome: ClimateNotNeeded}, true},
	} {
		if got := c.run.Final(); got != c.want {
			t.Errorf("%+v final = %v", c.run, got)
		}
	}
}

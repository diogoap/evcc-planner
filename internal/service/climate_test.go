package service

import (
	"errors"
	"testing"

	"github.com/diogoap/evcc-planner/internal/homeassistant"
	"github.com/diogoap/evcc-planner/internal/model"
)

func TestDecideHeating(t *testing.T) {
	cold, mild := -1.0, 3.0
	yes, no := true, false
	off := &homeassistant.Climate{EntityID: "climate.car_climate", State: "off", Min: 16, Max: 26, Step: 1, Modes: []string{"heat_cool", "off"}}
	on := &homeassistant.Climate{EntityID: "climate.car_climate", State: "heat_cool", Modes: off.Modes}
	coolOnly := &homeassistant.Climate{EntityID: "climate.car_climate", State: "off", Modes: []string{"cool", "off"}}
	base := func() climateInput {
		return climateInput{settings: model.ClimateSettings{BelowC: 3, HeatTargetC: 30, HeatAskUnplugged: true},
			outside: outsideReading{c: &cold}, climate: off, plugged: &yes}
	}
	heat := func(in *climateInput, r outsideReading) { in.outside = r }
	for _, c := range []struct {
		name string
		edit func(*climateInput)
		want climateDecision
	}{
		{"heats while plugged in", func(in *climateInput) {}, climateDecision{outcome: model.ClimateOn, hvac: "heat_cool", target: 26}},
		{"asks while unplugged", func(in *climateInput) { in.plugged = &no },
			climateDecision{outcome: model.ClimateAsked, hvac: "heat_cool", target: 26}},
		{"asks when EVCC can't tell", func(in *climateInput) { in.plugged = nil },
			climateDecision{outcome: model.ClimateAsked, hvac: "heat_cool", target: 26}},
		{"asks while plugged in when set", func(in *climateInput) { in.settings.HeatAskPlugged = true },
			climateDecision{outcome: model.ClimateAsked, hvac: "heat_cool", target: 26}},
		{"can't ask", func(in *climateInput) { in.plugged, in.noAsk = &no, "notifications are off" },
			climateDecision{outcome: model.ClimateSkipped, reason: "it asks first while unplugged, but notifications are off"}},
		{"at the threshold it is warm enough", func(in *climateInput) { heat(in, outsideReading{c: &mild}) },
			climateDecision{outcome: model.ClimateNotNeeded}},
		{"away", func(in *climateInput) { in.away = "the car isn't home" },
			climateDecision{outcome: model.ClimateSkipped, reason: "the car isn't home"}},
		{"no temperature", func(in *climateInput) { heat(in, outsideReading{why: "no outside temperature"}) },
			climateDecision{outcome: model.ClimateSkipped, reason: "no outside temperature"}},
		{"sensor unreadable", func(in *climateInput) { heat(in, outsideReading{err: errors.New("down")}) },
			climateDecision{outcome: model.ClimateFailed, reason: "couldn't read the outside temperature: down", retry: true}},
		{"away before reading the sensor", func(in *climateInput) {
			in.away = "the car isn't home"
			heat(in, outsideReading{err: errors.New("down")})
		}, climateDecision{outcome: model.ClimateSkipped, reason: "the car isn't home"}},
		{"warm before reading the climate", func(in *climateInput) {
			heat(in, outsideReading{c: &mild})
			in.climate, in.climateErr = nil, errors.New("down")
		}, climateDecision{outcome: model.ClimateNotNeeded}},
		{"climate unreadable", func(in *climateInput) { in.climate, in.climateErr = nil, errors.New("down") },
			climateDecision{outcome: model.ClimateFailed, reason: "couldn't read the car's climate: down", retry: true}},
		{"already on", func(in *climateInput) { in.climate = on },
			climateDecision{outcome: model.ClimateSkipped, reason: "the climate is already on (heat_cool)"}},
		{"no heating mode", func(in *climateInput) { in.climate = coolOnly },
			climateDecision{outcome: model.ClimateFailed, reason: "climate.car_climate has no heating mode (it offers cool, off)"}},
	} {
		in := base()
		c.edit(&in)
		if got := decideClimate(model.ClimateHeat, in); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestDecideCooling(t *testing.T) {
	hot, warm := 29.0, 25.0
	yes, no := true, false
	off := &homeassistant.Climate{EntityID: "climate.car_climate", State: "off", Min: 16, Max: 26, Step: 1,
		Modes: []string{"heat_cool", "cool", "off"}}
	heatOnly := &homeassistant.Climate{EntityID: "climate.car_climate", State: "off", Modes: []string{"heat", "off"}}
	base := func() climateInput {
		return climateInput{settings: model.ClimateSettings{AboveC: 25, CoolTargetC: 20.6, CoolAskUnplugged: true},
			outside: outsideReading{c: &hot}, climate: off, plugged: &yes}
	}
	cool := func(in *climateInput, r outsideReading) { in.outside = r }
	for _, c := range []struct {
		name string
		edit func(*climateInput)
		want climateDecision
	}{
		{"cools while plugged in, in cool mode first", func(in *climateInput) {},
			climateDecision{outcome: model.ClimateOn, hvac: "cool", target: 21}},
		{"asks while unplugged", func(in *climateInput) { in.plugged = &no },
			climateDecision{outcome: model.ClimateAsked, hvac: "cool", target: 21}},
		{"asks while plugged in when set", func(in *climateInput) { in.settings.CoolAskPlugged = true },
			climateDecision{outcome: model.ClimateAsked, hvac: "cool", target: 21}},
		{"heating's ask settings don't apply", func(in *climateInput) { in.settings.HeatAskPlugged = true },
			climateDecision{outcome: model.ClimateOn, hvac: "cool", target: 21}},
		{"at the threshold it is cool enough", func(in *climateInput) { cool(in, outsideReading{c: &warm}) },
			climateDecision{outcome: model.ClimateNotNeeded}},
		{"no sensor reading", func(in *climateInput) {
			cool(in, outsideReading{why: "no outside temperature: sensor.outside is unavailable"})
		}, climateDecision{outcome: model.ClimateSkipped, reason: "no outside temperature: sensor.outside is unavailable"}},
		{"sensor unreadable", func(in *climateInput) { cool(in, outsideReading{err: errors.New("down")}) },
			climateDecision{outcome: model.ClimateFailed, reason: "couldn't read the outside temperature: down", retry: true}},
		{"no cooling mode", func(in *climateInput) { in.climate = heatOnly },
			climateDecision{outcome: model.ClimateFailed, reason: "climate.car_climate has no cooling mode (it offers heat, off)"}},
	} {
		in := base()
		c.edit(&in)
		if got := decideClimate(model.ClimateCool, in); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestTempText(t *testing.T) {
	for v, want := range map[float64]string{2: "2 °C", 2.64: "2.6 °C", -0.04: "0 °C", -4.5: "-4.5 °C"} {
		if got := tempText(v); got != want {
			t.Errorf("%g = %q, want %q", v, got, want)
		}
	}
}

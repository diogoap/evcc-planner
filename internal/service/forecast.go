package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/diogoap/evcc-planner/internal/forecast"
	"github.com/diogoap/evcc-planner/internal/localtime"
	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/rejected"
	"github.com/diogoap/evcc-planner/internal/store"
)

// SourceKNMI is KNMI's forecast record in the store.
const SourceKNMI = "knmi"

// Forecasts are the daily forecast integrations: KNMI's weather, nil when
// it is not configured.
type Forecasts struct {
	Weather forecast.WeatherSource
	// WeatherNote explains a fallback, e.g. a missing API key.
	WeatherNote string
}

// RefreshForecasts fetches KNMI's outlook when it is due (once a day at the
// daily fetch time, retrying failures), or now when forced. A failure keeps
// the last valid payload.
func (s *Service) RefreshForecasts(ctx context.Context, force bool) error {
	s.forecastMu.Lock()
	defer s.forecastMu.Unlock()
	// One set of sources and settings for the whole refresh, even if they
	// are saved meanwhile.
	cs := s.state()
	if cs.Forecasts.Weather == nil {
		return nil
	}
	if err := s.refreshWeather(ctx, cs, force); err != nil {
		return fmt.Errorf("knmi: %w", err)
	}
	return nil
}

// due reports whether a source should be fetched now.
func (s *Service) due(rec *store.ForecastRecord, now time.Time, c model.ConnectionSettings) bool {
	if rec == nil {
		return true
	}
	retry := rec.LastAttemptAt == nil || now.Sub(*rec.LastAttemptAt) >= c.ForecastRetryInterval()
	if rec.LastSuccessAt == nil {
		return retry
	}
	at, _ := time.Parse("15:04", c.ForecastDailyAt)
	today := localtime.StartOfDay(now, s.loc())
	slot := localtime.OnDay(today, at.Hour(), at.Minute())
	if now.Before(slot) {
		slot = localtime.OnDay(localtime.AddDays(today, -1), at.Hour(), at.Minute())
	}
	if !rec.LastSuccessAt.Before(slot) {
		return false
	}
	return rec.LastAttemptAt.Before(slot) || retry
}

func (s *Service) refreshWeather(ctx context.Context, cs *connState, force bool) error {
	rec, err := s.Store.Forecast(SourceKNMI)
	if err != nil {
		return err
	}
	now := s.now()
	if !force && !s.due(rec, now, cs.settings) {
		return nil
	}
	w, err := cs.Forecasts.Weather.Fetch(ctx)
	if err != nil {
		s.Log.Warn("forecast fetch failed", "source", SourceKNMI, "err", err)
		return errors.Join(err, s.Store.SaveForecastFailure(SourceKNMI, now, err.Error()))
	}
	w.FetchedAt = now
	raw, err := json.Marshal(w)
	if err != nil {
		return err
	}
	s.Log.Info("forecast stored", "source", SourceKNMI, "file", w.SourceFile, "days", len(w.Days))
	return s.Store.SaveForecast(SourceKNMI, now, raw, w.SourceFile, w.Source)
}

// weather returns the stored weather outlook and its record.
func (s *Service) weather() (*forecast.Weather, *store.ForecastRecord, error) {
	rec, err := s.Store.Forecast(SourceKNMI)
	if err != nil || rec == nil || rec.Payload == nil {
		return nil, rec, err
	}
	var w forecast.Weather
	if err := json.Unmarshal(rec.Payload, &w); err != nil {
		return nil, rec, fmt.Errorf("decode stored weather: %w", err)
	}
	return &w, rec, nil
}

// ForecastsView is the forecast detail shown in Settings.
type ForecastsView struct {
	Weather *forecast.Weather `json:"weather"`
}

// ForecastDetail returns the stored payload.
func (s *Service) ForecastDetail() (*ForecastsView, error) {
	w, _, err := s.weather()
	if err != nil {
		return nil, err
	}
	return &ForecastsView{Weather: w}, nil
}

// forecastConnections reports the forecast integrations.
func (s *Service) forecastConnections() ([]ConnectionView, error) {
	f := s.Clients().Forecasts
	_, wrec, err := s.weather()
	if err != nil {
		return nil, err
	}
	// env names the source's own key (a refusal is its).
	status := func(c *ConnectionView, rec *store.ForecastRecord, stub bool, env string) {
		c.Actions = []string{ActionRefresh}
		switch {
		case rec != nil && rec.LastError != "":
			c.Status, c.Detail = "error", rec.LastError
			if rec.Payload != nil {
				c.Detail += " (keeping the last valid forecast)"
			}
			c.Fix = fmt.Sprintf("The advice keeps the last forecast; the planner tries again in %d minutes, or now with Refresh.",
				s.Conn().ForecastRetryIntervalMin)
			if env != "" && rejected.In(rec.LastError) {
				renewKey(c, env)
			}
		case rec != nil && rec.LastSuccessAt != nil && s.tooOld(*rec.LastSuccessAt, forecastFetchMaxAge):
			c.Status, c.Detail = "error", c.Detail+" · not fetched since "+dateTimeText(*rec.LastSuccessAt, s.loc())
			c.Fix = "The advice keeps the last forecast; Refresh tries at once."
		case stub:
			c.Status = "stub"
		default:
			c.Status = "ok"
		}
		if rec != nil {
			c.LastSuccessAt = rec.LastSuccessAt
		}
		if rec == nil || (rec.LastSuccessAt == nil && rec.LastError == "") {
			c.Detail += " · not fetched yet"
		}
	}

	knmi := ConnectionView{Name: "KNMI", Mode: s.Cfg.KNMI.Mode, Detail: "Multi-day weather outlook"}
	switch {
	case f.Weather == nil:
		knmi.Status, knmi.Detail = "not_configured", f.WeatherNote
	default:
		if f.Weather.Name() == "stub" {
			knmi.Detail = "Demo weather"
		}
		status(&knmi, wrec, f.Weather.Name() == "stub", s.Cfg.KNMI.APIKeyEnv)
	}
	var out []ConnectionView
	if p, err := s.Settings(); err == nil && p.TripPlans == model.TripPlansAI {
		out = append(out, s.aiConnection())
	}
	return append(out, knmi), nil
}

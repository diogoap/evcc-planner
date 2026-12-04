package forecast

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/clock"
	"github.com/diogoap/evcc-planner/internal/rejected"
)

var ams, _ = time.LoadLocation("Europe/Amsterdam")

func TestParseKNMIOutlook(t *testing.T) {
	data, err := os.ReadFile("testdata/knmi-outlook.xml")
	if err != nil {
		t.Fatal(err)
	}
	w, err := ParseKNMIOutlook(data, ams)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Days) != 7 || w.Days[0].Date != "2026-11-10" || w.Days[6].Date != "2026-11-16" {
		t.Fatalf("days = %+v", w.Days)
	}
	d := w.Days[0]
	if *d.SunshinePct != 20 || *d.PrecipChancePct != 0 || *d.TempMaxHighC != 7 || d.WindDir != "ZO" || *d.WindBft != 2 {
		t.Errorf("day 1 = %+v", d)
	}
	if fri := w.Day("2026-11-13"); *fri.WindBft != 4 || *fri.SunshinePct != 50 {
		t.Errorf("Friday = %+v", fri)
	}
	if !strings.HasPrefix(w.Summary, "Meest droog") || w.IssuedAt == nil || w.IssuedAt.Hour() != 11 {
		t.Errorf("summary %q, issued %v", w.Summary, w.IssuedAt)
	}
	if _, err := ParseKNMIOutlook([]byte("<dataroot/>"), ams); err == nil {
		t.Error("an outlook without days must be rejected")
	}
}

func TestKNMIClientDownloadsTheNewestXML(t *testing.T) {
	data, _ := os.ReadFile("testdata/knmi-outlook.xml")
	var srv *httptest.Server
	var listAuth, downloadAuth string
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/datasets/outlook_weather_forecast/versions/1.0/files":
			listAuth = r.Header.Get("Authorization")
			if r.URL.Query().Get("sorting") != "desc" || r.URL.Query().Get("orderBy") != "created" {
				t.Errorf("list query = %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"files":[{"filename":"mtv_202611101103.html","created":"2026-11-10T11:03:36+00:00"},
				{"filename":"mtv_202611101103.xml","created":"2026-11-10T11:03:37+00:00"}]}`))
		case r.URL.Path == "/datasets/outlook_weather_forecast/versions/1.0/files/mtv_202611101103.xml/url":
			w.Write([]byte(`{"temporaryDownloadUrl":"` + srv.URL + `/download/x.xml"}`))
		case r.URL.Path == "/download/x.xml":
			downloadAuth = r.Header.Get("Authorization")
			w.Write(data)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	k := &KNMI{BaseURL: srv.URL, APIKey: "key", Dataset: "outlook_weather_forecast", Version: "1.0", HTTP: srv.Client(), Location: ams}
	w, err := k.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listAuth != "key" || downloadAuth != "" {
		t.Errorf("auth: list %q, download %q (pre-signed links take no key)", listAuth, downloadAuth)
	}
	if w.SourceFile != "mtv_202611101103.xml" || len(w.Days) != 7 || !w.IssuedAt.Equal(time.Date(2026, 11, 10, 11, 3, 37, 0, time.UTC)) {
		t.Errorf("weather = %s %d %v", w.SourceFile, len(w.Days), w.IssuedAt)
	}
}

func TestStubFollowsTheClock(t *testing.T) {
	c := clock.Fixed{T: time.Date(2026, 11, 9, 19, 0, 0, 0, ams)}
	w, _ := StubKNMI{Clock: c, Location: ams}.Fetch(context.Background())
	if len(w.Days) != 7 || w.Days[0].Date != "2026-11-09" || *w.Day("2026-11-10").WindBft <= *w.Day("2026-11-12").WindBft {
		t.Errorf("demo weather = %+v", w.Days)
	}
}

func TestKNMIKeyErrorsExplainTheFix(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   string
	}{
		"key for another API": {http.StatusForbidden, `{"error": "Access to this API has been disallowed"}`, `request an "Open Data API" key`},
		"invalid key":         {http.StatusForbidden, `{"error": "Key not authorised"}`, "API key rejected (HTTP 403)"},
		"no key":              {http.StatusUnauthorized, `{"error": "Authorization field missing"}`, "API key rejected (HTTP 401)"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			k := &KNMI{BaseURL: srv.URL, APIKey: "k", Dataset: "d", Version: "1", HTTP: srv.Client(), Location: ams}
			if _, err := k.Fetch(context.Background()); !rejected.Is(err) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want %q", err, c.want)
			}
		})
	}
}

//go:build live

package forecast

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/diogoap/evcc-planner/internal/config"
	"github.com/diogoap/evcc-planner/internal/model"
)

// TestLiveForecasts reads KNMI's outlook with a key; read-only.
func TestLiveForecasts(t *testing.T) {
	cfg, err := config.Load(config.Options{
		Path: "../../config.yaml", LocalPath: "../../config.local.yaml", EnvFile: "../../.env",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KNMI.APIKey == "" {
		t.Skip("KNMI_API_KEY not set: KNMI check skipped")
	}
	// The default connection settings (Settings → Connections is not read).
	conn := model.DefaultConnectionSettings()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	k := &KNMI{BaseURL: cfg.KNMI.BaseURL, APIKey: cfg.KNMI.APIKey, Dataset: conn.KNMIDataset, Version: conn.KNMIVersion,
		HTTP: &http.Client{Timeout: 30 * time.Second}, Location: cfg.Location}
	w, err := k.Fetch(ctx)
	if err != nil {
		t.Fatalf("knmi: %v", err)
	}
	t.Logf("KNMI %s: %d days from %s, issued %v: %s", w.SourceFile, len(w.Days), w.Days[0].Date, w.IssuedAt, w.Summary)
}

package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type availabilityDB struct{ err error }

func (d *availabilityDB) Ping(context.Context) error { return d.err }

func TestAvailabilityChecksDependenciesAndRecovers(t *testing.T) {
	configUp := true
	config := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !configUp {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer config.Close()
	db := &availabilityDB{}
	consuming := false
	availability := NewAvailability(db, config.Client(), config.URL, func() bool { return consuming })
	check := func(want string, ready bool) {
		t.Helper()
		status := availability.Check(context.Background())
		if status.Ready != ready || status.Reason != want {
			t.Fatalf("got %+v, want ready=%t reason=%q", status, ready, want)
		}
		availability.refresh(context.Background())
		if got := availability.Current(); got != status {
			t.Fatalf("current status: got %+v, want %+v", got, status)
		}
	}
	check("Result processing is unavailable", false)
	consuming = true
	db.err = errors.New("database down")
	check("Intake database is unavailable", false)
	db.err = nil
	configUp = false
	check("Configuration service is unavailable", false)
	configUp = true
	check("", true)
	db.err = errors.New("one failed probe")
	if status := availability.Check(context.Background()); status.Ready {
		t.Fatal("failed request probe reported ready")
	}
	if !availability.Current().Ready {
		t.Fatal("one failed request probe changed the shared page status")
	}
}

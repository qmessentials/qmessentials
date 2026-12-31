package routers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/qmessentials/qmessentials/intake/services"
)

type availabilityStub struct {
	mu     sync.RWMutex
	status services.AvailabilityStatus
}

func (a *availabilityStub) Check(context.Context) services.AvailabilityStatus { return a.Current() }
func (a *availabilityStub) Current() services.AvailabilityStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status
}
func (a *availabilityStub) setStatus(status services.AvailabilityStatus) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status = status
}

func TestHealthTracksConsumption(t *testing.T) {
	availability := &availabilityStub{}
	router := Setup(nil, nil, "secret", availability)
	check := func(path string, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != want {
			t.Errorf("%s: got %d, want %d", path, response.Code, want)
		}
	}
	check("/health", http.StatusServiceUnavailable)
	check("/live", http.StatusOK)
	availability.setStatus(services.AvailabilityStatus{Ready: true})
	check("/health", http.StatusOK)
}

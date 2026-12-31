package routers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthTracksConsumption(t *testing.T) {
	ready := false
	router := Setup(nil, nil, "secret", func() bool { return ready })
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
	ready = true
	check("/health", http.StatusOK)
}

package routers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
)

type capturePublisher struct{ messages [][]byte }

func (p *capturePublisher) Publish(_ context.Context, _ string, data []byte) error {
	p.messages = append(p.messages, data)
	return nil
}

type outcomeStore struct {
	outcomes []messaging.StoredOutcome
	userID   string
	after    uint64
}

func (s *outcomeStore) Read(_ context.Context, userID string, after uint64) (<-chan messaging.StoredOutcome, error) {
	s.userID, s.after = userID, after
	ch := make(chan messaging.StoredOutcome, len(s.outcomes))
	for _, outcome := range s.outcomes {
		ch <- outcome
	}
	close(ch)
	return ch, nil
}

func serve(t *testing.T, router http.Handler, method, path, body, role string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("X-Internal-Token", "secret")
	request.Header.Set("X-User-Id", "tech")
	request.Header.Set("X-User-Roles", role)
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestSubmitTestResult(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "secret")
	publisher := &capturePublisher{}
	router := Setup(&sampleStore{}, nil, publisher, nil, productLookup{})
	const id = `"submissionId":"0192f0c4-0000-7000-8000-000000000001"`
	valid := `{` + id + `,"serialNumber":"S1","canonicalTestName":"width","testResult":0,"submittedBy":"someone-else"}`

	for name, body := range map[string]string{
		"no value":         `{` + id + `,"serialNumber":"S1","canonicalTestName":"width"}`,
		"null value":       `{` + id + `,"serialNumber":"S1","canonicalTestName":"width","testResult":null}`,
		"non-finite value": `{` + id + `,"serialNumber":"S1","canonicalTestName":"width","testResult":1e400}`,
		"no submission id": `{"serialNumber":"S1","canonicalTestName":"width","testResult":1}`,
		"no test":          `{` + id + `,"serialNumber":"S1","testResult":1}`,
	} {
		if got := serve(t, router, "POST", "/test-results", body, "Technician").Code; got != http.StatusBadRequest {
			t.Errorf("%s: %d", name, got)
		}
	}
	if got := serve(t, router, "POST", "/test-results", valid, "Quality Manager").Code; got != http.StatusForbidden {
		t.Errorf("manager submit: %d", got)
	}
	if len(publisher.messages) != 0 {
		t.Fatalf("rejected requests were queued: %d", len(publisher.messages))
	}

	if got := serve(t, router, "POST", "/test-results", valid, "Technician").Code; got != http.StatusAccepted {
		t.Fatalf("submit: %d", got)
	}
	var queued models.TestResultSubmission
	if err := json.Unmarshal(publisher.messages[0], &queued); err != nil {
		t.Fatal(err)
	}
	if queued.SubmittedBy != "tech" || queued.TestResult == nil || *queued.TestResult != 0 {
		t.Fatalf("unexpected submission: %+v", queued)
	}
}

func TestStreamOutcomes(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "secret")
	store := &outcomeStore{outcomes: []messaging.StoredOutcome{
		{Sequence: 8, Data: []byte(`{"serialNumber":"S1","status":"accepted"}`)},
		{Sequence: 9, Data: []byte(`{"serialNumber":"S2","status":"rejected"}`)},
	}}
	router := Setup(&sampleStore{}, nil, &capturePublisher{}, store, productLookup{})

	response := serve(t, router, "GET", "/test-result-outcomes?serialNumber=S1", "", "Technician", "Last-Event-ID", "7")
	body := response.Body.String()
	if response.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content type: %s", response.Header().Get("Content-Type"))
	}
	if store.userID != "tech" || store.after != 7 {
		t.Fatalf("read user %q after %d", store.userID, store.after)
	}
	if !strings.Contains(body, "id: 8\ndata: {") || strings.Contains(body, "S2") {
		t.Fatalf("unexpected events: %q", body)
	}
	if got := serve(t, router, "GET", "/test-result-outcomes", "", "Quality Manager").Code; got != http.StatusForbidden {
		t.Fatalf("manager stream: %d", got)
	}
}

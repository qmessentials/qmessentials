package routers

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/services"
)

type liveOutcomeStore struct{}

func (liveOutcomeStore) Read(ctx context.Context, _ string, _ messaging.Position) (<-chan messaging.StoredOutcome, error) {
	ch := make(chan messaging.StoredOutcome)
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}

type captureQueue struct{ submissions []models.TestResultSubmission }

func (q *captureQueue) Enqueue(_ context.Context, submission models.TestResultSubmission) error {
	q.submissions = append(q.submissions, submission)
	return nil
}

func newRouter(samples *sampleStore, queue *captureQueue, outcomes *outcomeStore) http.Handler {
	return Setup(services.NewSampleService(samples, productLookup{}),
		services.NewTestResultService(samples, nil, productLookup{}, queue, outcomes, nil, &availabilityStub{status: services.AvailabilityStatus{Ready: true}}),
		"secret", &availabilityStub{status: services.AvailabilityStatus{Ready: true}})
}

type outcomeStore struct {
	outcomes []messaging.StoredOutcome
	userID   string
	after    messaging.Position
}

func (s *outcomeStore) Read(_ context.Context, userID string, after messaging.Position) (<-chan messaging.StoredOutcome, error) {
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
	queue := &captureQueue{}
	router := newRouter(&sampleStore{}, queue, nil)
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
	if len(queue.submissions) != 0 {
		t.Fatalf("rejected requests were queued: %d", len(queue.submissions))
	}

	if got := serve(t, router, "POST", "/test-results", valid, "Technician").Code; got != http.StatusAccepted {
		t.Fatalf("submit: %d", got)
	}
	queued := queue.submissions[0]
	if queued.SubmittedBy != "tech" || queued.TestResult == nil || *queued.TestResult != 0 {
		t.Fatalf("unexpected submission: %+v", queued)
	}
}

func TestSubmitRefusesUnavailableDependenciesWithoutQueueing(t *testing.T) {
	queue := &captureQueue{}
	availability := &availabilityStub{status: services.AvailabilityStatus{
		Reason: "Configuration service is unavailable",
	}}
	samples := &sampleStore{}
	results := services.NewTestResultService(samples, nil, productLookup{}, queue, nil, nil, availability)
	router := Setup(services.NewSampleService(samples, productLookup{}), results, "secret", availability)
	body := `{"submissionId":"0192f0c4-0000-7000-8000-000000000001","serialNumber":"S1","canonicalTestName":"width","testResult":1}`
	response := serve(t, router, "POST", "/test-results", body, "Technician")
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), availability.Current().Reason) {
		t.Fatalf("unavailable response: %d %s", response.Code, response.Body.String())
	}
	if len(queue.submissions) != 0 {
		t.Fatal("submission was queued while unavailable")
	}
	availability.setStatus(services.AvailabilityStatus{Ready: true})
	if got := serve(t, router, "POST", "/test-results", body, "Technician").Code; got != http.StatusAccepted {
		t.Fatalf("after recovery: %d", got)
	}
}

func storedOutcome(sequence uint64, serialNumber, status string) messaging.StoredOutcome {
	return messaging.StoredOutcome{Position: messaging.Position{Stream: 5, Sequence: sequence}, Outcome: models.TestResultOutcome{
		TestResultSubmission: models.TestResultSubmission{SerialNumber: serialNumber}, Status: status,
	}}
}

func TestStreamOutcomes(t *testing.T) {
	store := &outcomeStore{outcomes: []messaging.StoredOutcome{
		storedOutcome(8, "S1", models.OutcomeAccepted),
		storedOutcome(9, "S2", models.OutcomeRejected),
	}}
	router := newRouter(&sampleStore{}, &captureQueue{}, store)

	response := serve(t, router, "GET", "/test-result-outcomes?serialNumber=S1", "", "Technician", "Last-Event-ID", "5-7")
	body := response.Body.String()
	if response.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content type: %s", response.Header().Get("Content-Type"))
	}
	if store.userID != "tech" || store.after != (messaging.Position{Stream: 5, Sequence: 7}) {
		t.Fatalf("read user %q after %v", store.userID, store.after)
	}
	if !strings.Contains(body, "id: 5-8\ndata: {") || strings.Contains(body, "S2") {
		t.Fatalf("unexpected events: %q", body)
	}
	if !strings.Contains(body, "event: intake-status\ndata: {\"ready\":true}") {
		t.Fatalf("missing initial availability: %q", body)
	}
	if got := serve(t, router, "GET", "/test-result-outcomes", "", "Quality Manager").Code; got != http.StatusForbidden {
		t.Fatalf("manager stream: %d", got)
	}
}

func TestStreamOutcomesReportsRecovery(t *testing.T) {
	availability := &availabilityStub{status: services.AvailabilityStatus{Reason: "Intake database is unavailable"}}
	results := services.NewTestResultService(nil, nil, nil, nil, liveOutcomeStore{}, nil, availability)
	server := httptest.NewServer(Setup(nil, results, "secret", availability))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/test-result-outcomes", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Internal-Token", "secret")
	request.Header.Set("X-User-Id", "tech")
	request.Header.Set("X-User-Roles", "Technician")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	readEvent := func() string {
		t.Helper()
		var event string
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			event += line
			if line == "\n" {
				return event
			}
		}
	}
	readEvent() // retry directive
	if event := readEvent(); !strings.Contains(event, "Intake database is unavailable") {
		t.Fatalf("initial status: %q", event)
	}
	availability.setStatus(services.AvailabilityStatus{Ready: true})
	if event := readEvent(); !strings.Contains(event, "event: intake-status") ||
		!strings.Contains(event, `"ready":true`) {
		t.Fatalf("recovery status: %q", event)
	}
}

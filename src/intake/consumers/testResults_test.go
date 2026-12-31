package consumers

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/repositories"
	"github.com/qmessentials/qmessentials/intake/services"
)

// results fails every lookup with err, or reports an already saved submission.
type results struct {
	repositories.TestResultRepository
	err error
}

func (r results) GetBySubmissionID(context.Context, uuid.UUID) (*models.TestResult, error) {
	if r.err != nil {
		return nil, r.err
	}
	result := models.TestResult{SerialNumber: "S1", CanonicalTestName: "width", TestResult: 1}
	var err error
	result.HashValue, err = digest.Keys{}.SignTestResult(result)
	return &result, err
}

type published struct{ outcomes []models.TestResultOutcome }

func (p *published) PublishOutcome(_ context.Context, outcome models.TestResultOutcome) error {
	p.outcomes = append(p.outcomes, outcome)
	return nil
}

const queued = `{"submissionId":"0192f0c4-0000-7000-8000-000000000001","serialNumber":"S1",
	"canonicalTestName":"width","testResult":1,"submittedBy":"tech"}`

func consume(err error, data string, lastAttempt bool) (*published, error) {
	outcomes := &published{}
	service := services.NewTestResultService(nil, results{err: err}, nil, nil, nil, digest.Keys{})
	consumer := NewTestResultConsumer(nil, service, outcomes)
	return outcomes, consumer.handle(context.Background(), []byte(data), lastAttempt)
}

func TestConsumerReportsAcceptance(t *testing.T) {
	outcomes, err := consume(nil, queued, false)
	if err != nil || len(outcomes.outcomes) != 1 || outcomes.outcomes[0].Status != models.OutcomeAccepted ||
		outcomes.outcomes[0].SubmittedBy != "tech" {
		t.Fatalf("outcomes %+v, error %v", outcomes.outcomes, err)
	}
}

func TestConsumerRetriesThenReportsFailure(t *testing.T) {
	down := errors.New("database is down")
	outcomes, err := consume(down, queued, false)
	if err == nil || len(outcomes.outcomes) != 0 {
		t.Fatalf("expected a retry without an outcome, got %v and %+v", err, outcomes.outcomes)
	}
	outcomes, err = consume(down, queued, true)
	if err != nil || len(outcomes.outcomes) != 1 || outcomes.outcomes[0].Status != models.OutcomeFailed {
		t.Fatalf("outcomes %+v, error %v", outcomes.outcomes, err)
	}
}

func TestConsumerDiscardsUnreadableMessages(t *testing.T) {
	for _, data := range []string{`not json`, `{"serialNumber":"S1"}`} {
		if _, err := consume(nil, data, false); !errors.Is(err, messaging.UnmarshalError) {
			t.Errorf("%s: %v", data, err)
		}
	}
}

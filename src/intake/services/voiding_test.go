package services

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

type voidStore struct {
	repositories.SampleRepository
	submitters []*string
	recorded   *repositories.Void
}

func (s *voidStore) Void(_ context.Context, serial string, void repositories.Void,
	permit func([]*string) error) (*models.Sample, error) {
	if err := permit(s.submitters); err != nil {
		return nil, err
	}
	s.recorded = &void
	return &models.Sample{SerialNumber: serial, Status: statusInvalidated}, nil
}

type reasonList struct{ err error }

func (r reasonList) GetVoidReasons(context.Context) ([]string, error) {
	return []string{"ENTRY ERROR", "OTHER"}, r.err
}

func TestVoidRules(t *testing.T) {
	manager := auth.User{UserID: "m", Roles: []string{auth.QualityManagerRole}}
	technician := auth.User{UserID: "t", Roles: []string{auth.TechnicianRole}}
	other, own, blank := "t", "m", ""
	for _, test := range []struct {
		name       string
		user       auth.User
		reason     string
		submitters []*string
		reasons    reasonList
		want       error
	}{
		{name: "no results", user: manager, reason: "OTHER"},
		{name: "another's results", user: manager, reason: "ENTRY ERROR", submitters: []*string{&other}},
		{name: "own result", user: manager, reason: "OTHER", submitters: []*string{&other, &own}, want: ErrNotIndependent},
		{name: "no submitter", user: manager, reason: "OTHER", submitters: []*string{nil}, want: ErrUnattributedResult},
		{name: "blank submitter", user: manager, reason: "OTHER", submitters: []*string{&blank}, want: ErrUnattributedResult},
		{name: "not a manager", user: technician, reason: "OTHER", want: ErrForbidden},
		{name: "no reason", user: manager, want: ErrInvalidVoidReason},
		{name: "unlisted reason", user: manager, reason: "BECAUSE", want: ErrInvalidVoidReason},
		{name: "reasons unavailable", user: manager, reason: "OTHER",
			reasons: reasonList{errors.New("down")}, want: ErrReasonsUnverified},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &voidStore{submitters: test.submitters}
			service := NewSampleService(store, nil, digest.Keys{})
			woken := false
			service.EnableVoiding(test.reasons, func() { woken = true })
			_, err := service.Void(context.Background(), test.user, "S1", test.reason, "  note  ")
			if !errors.Is(err, test.want) {
				t.Fatalf("error: %v, want %v", err, test.want)
			}
			if voided := store.recorded != nil; voided != (test.want == nil) || woken != voided {
				t.Fatalf("voided %v, published %v", voided, woken)
			}
			if store.recorded != nil && (store.recorded.By != "m" || *store.recorded.Comment != "note") {
				t.Fatalf("recorded: %+v", store.recorded)
			}
		})
	}
}

type statusSamples struct{ repositories.SampleRepository }

func (statusSamples) Find(_ context.Context, serial string) (*models.Sample, error) {
	if serial == "VOID" {
		return &models.Sample{Status: statusInvalidated}, nil
	}
	return &models.Sample{Status: "TESTING"}, nil
}

type storedOutcomes []messaging.StoredOutcome

func (o storedOutcomes) Read(context.Context, string, messaging.Position) (<-chan messaging.StoredOutcome, error) {
	stored := make(chan messaging.StoredOutcome, len(o))
	for _, outcome := range o {
		stored <- outcome
	}
	close(stored)
	return stored, nil
}

func TestOutcomesLeaveOutVoidedResults(t *testing.T) {
	outcome := func(serial, status string) messaging.StoredOutcome {
		var stored messaging.StoredOutcome
		stored.Outcome.SerialNumber, stored.Outcome.Status = serial, status
		return stored
	}
	service := NewTestResultService(statusSamples{}, nil, nil, nil, storedOutcomes{
		outcome("VOID", models.OutcomeAccepted), outcome("VOID", models.OutcomeRejected),
		outcome("LIVE", models.OutcomeAccepted),
	}, digest.Keys{})
	outcomes, err := service.Outcomes(context.Background(),
		auth.User{UserID: "t", Roles: []string{auth.TechnicianRole}}, messaging.Position{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for stored := range outcomes {
		got = append(got, stored.Outcome.SerialNumber+" "+stored.Outcome.Status)
	}
	if want := []string{"VOID rejected", "LIVE accepted"}; !slices.Equal(got, want) {
		t.Fatalf("outcomes: %v, want %v", got, want)
	}
}

type pendingStore struct{ pending []models.SampleInvalidation }

func (s *pendingStore) PendingInvalidations(context.Context) ([]models.SampleInvalidation, error) {
	return slices.Clone(s.pending), nil
}

func (s *pendingStore) MarkInvalidationPublished(_ context.Context, id int) error {
	s.pending = slices.DeleteFunc(s.pending, func(i models.SampleInvalidation) bool { return i.SampleID == id })
	return nil
}

func TestInvalidationStaysPendingUntilPublished(t *testing.T) {
	store := &pendingStore{pending: []models.SampleInvalidation{{SampleID: 1}}}
	down := errors.New("down")
	publisher := NewInvalidationPublisher(store, func(context.Context, models.SampleInvalidation) error { return down })
	if err := publisher.PublishPending(context.Background()); !errors.Is(err, down) || len(store.pending) != 1 {
		t.Fatalf("failed publish: %v, pending %d", err, len(store.pending))
	}
	down = nil
	if err := publisher.PublishPending(context.Background()); err != nil || len(store.pending) != 0 {
		t.Fatalf("retry: %v, pending %d", err, len(store.pending))
	}
}

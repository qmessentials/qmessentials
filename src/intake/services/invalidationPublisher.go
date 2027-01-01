package services

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/qmessentials/qmessentials/intake/models"
)

// How often an unpublished invalidation is tried again.
const invalidationRetry = 10 * time.Second

type invalidationStore interface {
	PendingInvalidations(context.Context) ([]models.SampleInvalidation, error)
	MarkInvalidationPublished(context.Context, int) error
}

// InvalidationPublisher announces voided samples, retrying until each
// announcement is published. A consumer may receive one more than once.
type InvalidationPublisher struct {
	store   invalidationStore
	publish func(context.Context, models.SampleInvalidation) error
	wake    chan struct{}
}

// NewInvalidationPublisher returns a publisher of store's pending invalidations.
func NewInvalidationPublisher(store invalidationStore,
	publish func(context.Context, models.SampleInvalidation) error) *InvalidationPublisher {
	return &InvalidationPublisher{store: store, publish: publish, wake: make(chan struct{}, 1)}
}

// Wake asks for pending invalidations to be published without waiting.
func (p *InvalidationPublisher) Wake() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Run publishes pending invalidations until ctx ends.
func (p *InvalidationPublisher) Run(ctx context.Context) {
	ticker := time.NewTicker(invalidationRetry)
	defer ticker.Stop()
	for {
		if err := p.PublishPending(ctx); err != nil && ctx.Err() == nil {
			slog.Error("sample invalidation not published; will retry", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-p.wake:
		}
	}
}

// PublishPending publishes each pending invalidation once, stopping at the
// first failure.
func (p *InvalidationPublisher) PublishPending(ctx context.Context) error {
	pending, err := p.store.PendingInvalidations(ctx)
	if err != nil {
		return fmt.Errorf("read pending invalidations: %w", err)
	}
	for _, invalidation := range pending {
		if err = p.publish(ctx, invalidation); err != nil {
			return fmt.Errorf("publish invalidation of sample %d: %w", invalidation.SampleID, err)
		}
		if err = p.store.MarkInvalidationPublished(ctx, invalidation.SampleID); err != nil {
			return fmt.Errorf("mark invalidation of sample %d published: %w", invalidation.SampleID, err)
		}
	}
	return nil
}

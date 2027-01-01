package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/qmessentials/qmessentials/intake/models"
)

// The stream and subject of sample invalidations.
const (
	SampleEventStream   = "SAMPLE_EVENTS"
	InvalidationSubject = "sample-history-invalidated"
)

// InvalidationPublish returns a function that publishes a sample invalidation,
// first using prepare to recreate a missing stream.
func InvalidationPublish(publisher Publisher,
	prepare func(context.Context) error) func(context.Context, models.SampleInvalidation) error {
	return func(ctx context.Context, invalidation models.SampleInvalidation) error {
		data, err := json.Marshal(invalidation)
		if err != nil {
			return fmt.Errorf("encode invalidation: %w", err)
		}
		err = publisher.Publish(ctx, InvalidationSubject, data)
		if !errors.Is(err, jetstream.ErrNoStreamResponse) {
			return err
		}
		if err = prepare(ctx); err != nil {
			return err
		}
		return publisher.Publish(ctx, InvalidationSubject, data)
	}
}

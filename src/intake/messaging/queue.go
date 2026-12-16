package messaging

import (
	"context"
	"errors"
)

var UnmarshalError = errors.New("failed to unmarshal test result")

func NewUnmarshalError(err error) error {
	return errors.Join(UnmarshalError, err)
}

type Publisher interface {
	Publish(ctx context.Context, subject string, data []byte) error
}

// Handler processes one message. An error other than UnmarshalError causes
// redelivery, except on the last attempt.
type Handler func(ctx context.Context, data []byte, lastAttempt bool) error

type Subscriber interface {
	Subscribe(ctx context.Context, stream string, subject string, handler Handler) error
}

package repository

import "errors"

var (
	ErrUserExists                 = errors.New("user ID already exists")
	ErrUserNotFound               = errors.New("user not found")
	ErrInvalidSession             = errors.New("invalid session")
	ErrInvalidLockScope           = errors.New("invalid auth lock scope")
	ErrUnsupportedSessionCriteria = errors.New("unsupported session criteria and update")
)

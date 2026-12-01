package models

import "time"

type Session struct {
	TokenHash []byte
	UserID    string
	ExpiresAt time.Time
}

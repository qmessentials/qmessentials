package models

// User is the shared authentication record. The password hash is never JSON encoded.
type User struct {
	UserID                 string   `json:"userId"`
	PasswordHash           string   `json:"-"`
	Disabled               bool     `json:"disabled"`
	Roles                  []string `json:"roles"`
	PasswordChangeRequired bool     `json:"passwordChangeRequired"`
}

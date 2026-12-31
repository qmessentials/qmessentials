package auth

import "slices"

// Roles defined by the API gateway that Intake grants permissions to.
const (
	TechnicianRole     = "Technician"
	QualityManagerRole = "Quality Manager"
)

// User mirrors the gateway's entity of the same name, as forwarded with each request.
type User struct {
	UserID string
	Roles  []string
}

// HasRole reports whether an identified user holds the role.
func (u User) HasRole(role string) bool {
	return u.UserID != "" && slices.Contains(u.Roles, role)
}

package services

import (
	"testing"

	"github.com/qmessentials/qmessentials/intake/models/auth"
)

func TestMayTransition(t *testing.T) {
	technician := auth.User{UserID: "t", Roles: []string{auth.TechnicianRole}}
	manager := auth.User{UserID: "m", Roles: []string{auth.QualityManagerRole}}
	anonymous := auth.User{Roles: []string{auth.QualityManagerRole}}
	for _, test := range []struct {
		user     auth.User
		from, to string
		want     bool
	}{
		{technician, "TESTING", "COMPLETED", true},
		{manager, "TESTING", "COMPLETED", true},
		{technician, "COMPLETED", "TESTING", false},
		{manager, "COMPLETED", "TESTING", true},
		{manager, "COMPLETED", "ARCHIVED", true},
		{manager, "TESTING", "ARCHIVED", false},
		{manager, "ARCHIVED", "TESTING", false},
		{manager, "INVALIDATED", "TESTING", false},
		{anonymous, "COMPLETED", "TESTING", false},
	} {
		if got := mayTransition(test.user, test.from, test.to); got != test.want {
			t.Errorf("%s: %s to %s = %v", test.user.UserID, test.from, test.to, got)
		}
	}
}

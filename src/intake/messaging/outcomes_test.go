package messaging

import "testing"

func TestParsePosition(t *testing.T) {
	want := Position{Stream: 1767225600123456789, Sequence: 42}
	if got := ParsePosition(want.String()); got != want {
		t.Fatalf("round trip: %+v", got)
	}
	// A bare sequence is what an earlier version sent.
	for _, value := range []string{"", "42", "5-", "-42", "five-42", "5-42-1"} {
		if got := ParsePosition(value); got != (Position{}) {
			t.Errorf("%q: %+v", value, got)
		}
	}
}

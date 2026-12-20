package handlers

import "testing"

func TestRandomRoomNumber(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		n, err := randomRoomNumber()
		if err != nil {
			t.Fatalf("randomRoomNumber: %v", err)
		}
		if len(n) != 6 {
			t.Fatalf("expected 6 digits, got %q", n)
		}
		if n < "100000" || n > "999999" {
			t.Fatalf("room number out of range: %q", n)
		}
		if seen[n] {
			t.Fatalf("unexpected duplicate room number: %q", n)
		}
		seen[n] = true
	}
}

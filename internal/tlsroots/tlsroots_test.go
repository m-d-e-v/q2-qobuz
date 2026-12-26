package tlsroots

import (
	"testing"
	"time"
)

// Floor is the bundle's own date. A clock never set reads before it, and a Date header can move
// the check forward from it, never back: a forged one can't revive a certificate expired earlier.
func TestFloor(t *testing.T) {
	want := time.Date(2026, time.October, 20, 13, 32, 40, 0, time.UTC)
	if f := Floor(); !f.Equal(want) {
		t.Fatalf("floor %v, want %v (from cacert.pem's header)", f, want)
	}
	unset := time.Date(2021, time.January, 1, 0, 0, 0, 0, time.UTC)
	clockNow = func() time.Time { return unset }
	t.Cleanup(func() {
		clockNow = time.Now
		clock.Lock()
		clock.offset, clock.asked = 0, time.Time{}
		clock.Unlock()
	})
	set := func(header time.Time) {
		clock.Lock()
		clock.offset, clock.asked = header.Sub(unset), unset // heard, so no request is made
		clock.Unlock()
	}
	set(time.Date(2023, time.March, 1, 0, 0, 0, 0, time.UTC)) // forged, before the bundle
	if now := Now(); !now.Equal(Floor()) {
		t.Fatalf("checked at %v with a forged Date, want the floor %v", now, Floor())
	}
	real := time.Date(2026, time.November, 2, 9, 0, 0, 0, time.UTC)
	set(real)
	if now := Now(); !now.Equal(real) {
		t.Fatalf("checked at %v, want the Date header's %v", now, real)
	}
}

package hotkey

import (
	"testing"
	"time"
)

func TestDetectorDoubleTap(t *testing.T) {
	d := NewDetector(350*time.Millisecond, 250*time.Millisecond)
	var now time.Duration
	tap := func(hold time.Duration) bool {
		d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyRightCmd})
		now += hold
		return d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyRightCmd})
	}
	if tap(40 * time.Millisecond) {
		t.Fatal("single tap must not fire")
	}
	now += 80 * time.Millisecond
	if !tap(40 * time.Millisecond) {
		t.Fatal("double tap should fire")
	}
}

func TestDetectorSlowDoubleTap(t *testing.T) {
	d := NewDetector(350*time.Millisecond, 250*time.Millisecond)
	var now time.Duration
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyRightCmd})
	now += 40 * time.Millisecond
	if d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyRightCmd}) {
		t.Fatal("first tap")
	}
	now += 400 * time.Millisecond
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyRightCmd})
	now += 40 * time.Millisecond
	if d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyRightCmd}) {
		t.Fatal("slow double tap must not fire")
	}
}

func TestDetectorChordCmdC(t *testing.T) {
	d := NewDetector(0, 0)
	var now time.Duration
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyRightCmd})
	now += 20 * time.Millisecond
	d.Feed(Event{T: now, OtherKey: true, KeyCode: 8}) // C
	now += 20 * time.Millisecond
	if d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyRightCmd}) {
		t.Fatal("Cmd+C must not fire")
	}
	now += 40 * time.Millisecond
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyRightCmd})
	now += 40 * time.Millisecond
	if d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyRightCmd}) {
		t.Fatal("tap after chord is a single tap")
	}
}

func TestDetectorLeftCmdIgnored(t *testing.T) {
	d := NewDetector(0, 0)
	var now time.Duration
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyLeftCmd})
	now += 40 * time.Millisecond
	if d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyLeftCmd}) {
		t.Fatal("left cmd tap")
	}
	now += 40 * time.Millisecond
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyLeftCmd})
	now += 40 * time.Millisecond
	if d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyLeftCmd}) {
		t.Fatal("left cmd double tap must be ignored")
	}
}

func TestDetectorHeldTooLong(t *testing.T) {
	d := NewDetector(350*time.Millisecond, 250*time.Millisecond)
	var now time.Duration
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyRightCmd})
	now += 40 * time.Millisecond
	d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyRightCmd})
	now += 40 * time.Millisecond
	d.Feed(Event{T: now, KeyDown: true, KeyCode: KeyRightCmd})
	now += 300 * time.Millisecond
	if d.Feed(Event{T: now, KeyDown: false, KeyCode: KeyRightCmd}) {
		t.Fatal("held too long must not fire")
	}
}

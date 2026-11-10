// Package hotkey implements the Right Command double-tap state machine.
// Keep in sync with hotkey/TapDetector.swift.
package hotkey

import "time"

const (
	KeyRightCmd     = 54
	KeyLeftCmd      = 55
	DefaultInterval = 350 * time.Millisecond
	DefaultMaxHold  = 250 * time.Millisecond
	// NX_DEVICERCMDKEYMASK from IOKit/events.h
	MaskRightCmd = 0x00000010
	MaskLeftCmd  = 0x00000008
)

type Event struct {
	T        time.Duration
	KeyDown  bool
	KeyCode  uint16
	Flags    uint64
	OtherKey bool
}

type Detector struct {
	Interval time.Duration
	MaxHold  time.Duration

	holding bool
	downAt  time.Duration
	dirty   bool
	hasTap  bool
	tapAt   time.Duration
}

func NewDetector(interval, maxHold time.Duration) *Detector {
	if interval <= 0 {
		interval = DefaultInterval
	}
	if maxHold <= 0 {
		maxHold = DefaultMaxHold
	}
	return &Detector{Interval: interval, MaxHold: maxHold}
}

func (d *Detector) Feed(e Event) bool {
	if e.OtherKey || isLeftCmd(e) {
		d.hasTap = false
		d.dirty = true
		d.holding = false
		return false
	}
	if !isRightCmd(e) {
		d.hasTap = false
		d.dirty = true
		d.holding = false
		return false
	}
	if e.KeyDown {
		d.holding = true
		d.downAt = e.T
		d.dirty = false
		return false
	}
	if !d.holding {
		return false
	}
	d.holding = false
	if d.dirty || e.T-d.downAt > d.MaxHold {
		d.hasTap = false
		return false
	}
	if d.hasTap && e.T-d.tapAt <= d.Interval {
		d.hasTap = false
		return true
	}
	d.hasTap = true
	d.tapAt = e.T
	return false
}

func isRightCmd(e Event) bool {
	if e.KeyCode == KeyRightCmd {
		return true
	}
	if e.KeyCode == 0 && e.Flags&MaskRightCmd != 0 && e.Flags&MaskLeftCmd == 0 {
		return true
	}
	return false
}

func isLeftCmd(e Event) bool {
	return e.KeyCode == KeyLeftCmd
}

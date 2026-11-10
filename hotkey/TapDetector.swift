// Keep in sync with internal/hotkey/detector.go.
import Foundation

let kVKRightCommand: UInt16 = 54
let kVKLeftCommand: UInt16 = 55
let defaultIntervalMs: UInt64 = 350
let defaultMaxHoldMs: UInt64 = 250

struct TapEvent {
    var tMs: UInt64
    var keyDown: Bool
    var keyCode: UInt16
    var otherKey: Bool
}

final class TapDetector {
    var intervalMs: UInt64
    var maxHoldMs: UInt64
    private var holding = false
    private var downAt: UInt64 = 0
    private var dirty = false
    private var hasTap = false
    private var tapAt: UInt64 = 0

    init(intervalMs: UInt64 = defaultIntervalMs, maxHoldMs: UInt64 = defaultMaxHoldMs) {
        self.intervalMs = intervalMs == 0 ? defaultIntervalMs : intervalMs
        self.maxHoldMs = maxHoldMs == 0 ? defaultMaxHoldMs : maxHoldMs
    }

    func feed(_ e: TapEvent) -> Bool {
        if e.otherKey || e.keyCode == kVKLeftCommand {
            hasTap = false
            dirty = true
            holding = false
            return false
        }
        if e.keyCode != kVKRightCommand {
            hasTap = false
            dirty = true
            holding = false
            return false
        }
        if e.keyDown {
            holding = true
            downAt = e.tMs
            dirty = false
            return false
        }
        if !holding {
            return false
        }
        holding = false
        if dirty || e.tMs &- downAt > maxHoldMs {
            hasTap = false
            return false
        }
        if hasTap && e.tMs &- tapAt <= intervalMs {
            hasTap = false
            return true
        }
        hasTap = true
        tapAt = e.tMs
        return false
    }
}

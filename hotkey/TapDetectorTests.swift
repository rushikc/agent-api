import Foundation

@main
struct TapDetectorTests {
    static func main() {
        var failed = 0
        failed += check("single tap", !singleThen(false))
        failed += check("double tap", doubleTap())
        failed += check("slow double tap", !slowDouble())
        failed += check("cmd+c chord", !chord())
        failed += check("left cmd ignored", !leftCmd())
        failed += check("held too long", !heldTooLong())
        failed += check("sanitize tty client", sanitizeClientName("/dev/ttys001") == "-dev-ttys001")
        failed += check("pid path", panelPidPath(home: "/tmp/h", client: "/dev/ttys001") == "/tmp/h/.devhub/run/panel--dev-ttys001.pid")
        failed += check("parse pipe client", parseMostRecentClient("100|/dev/ttys001\n90|/dev/ttys000\n") == "/dev/ttys001")
        failed += check("parse underscore garbage", parseMostRecentClient("100_/dev/ttys001\n") == nil)
        failed += check("shellQuote slash", shellQuote("/dev/ttys000") == "'/dev/ttys000'")
        failed += check("shellQuote spaces", shellQuote("a b") == "'a b'")
        failed += check("shellQuote quote", shellQuote("a'b") == "'a'\"'\"'b'")
        failed += check("panel cmd quoted", panelPopupCommand(exe: "/Users/rushi/bin/devhub", from: "dh-main:@5", client: "/dev/ttys000") == "'/Users/rushi/bin/devhub' panel --from 'dh-main:@5' --client '/dev/ttys000'")
        if failed > 0 {
            FileHandle.standardError.write(Data("\(failed) Swift tap detector tests failed\n".utf8))
            exit(1)
        }
        print("ok")
    }

    static func check(_ name: String, _ ok: Bool) -> Int {
        if ok { return 0 }
        FileHandle.standardError.write(Data("FAIL \(name)\n".utf8))
        return 1
    }

    static func singleThen(_ wantSecond: Bool) -> Bool {
        let d = TapDetector()
        _ = d.feed(TapEvent(tMs: 0, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        return d.feed(TapEvent(tMs: 40, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
    }

    static func doubleTap() -> Bool {
        let d = TapDetector()
        _ = d.feed(TapEvent(tMs: 0, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 40, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 120, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        return d.feed(TapEvent(tMs: 160, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
    }

    static func slowDouble() -> Bool {
        let d = TapDetector()
        _ = d.feed(TapEvent(tMs: 0, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 40, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 500, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        return d.feed(TapEvent(tMs: 540, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
    }

    static func chord() -> Bool {
        let d = TapDetector()
        _ = d.feed(TapEvent(tMs: 0, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 20, keyDown: true, keyCode: 8, otherKey: true))
        return d.feed(TapEvent(tMs: 40, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
    }

    static func leftCmd() -> Bool {
        let d = TapDetector()
        _ = d.feed(TapEvent(tMs: 0, keyDown: true, keyCode: kVKLeftCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 40, keyDown: false, keyCode: kVKLeftCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 80, keyDown: true, keyCode: kVKLeftCommand, otherKey: false))
        return d.feed(TapEvent(tMs: 120, keyDown: false, keyCode: kVKLeftCommand, otherKey: false))
    }

    static func heldTooLong() -> Bool {
        let d = TapDetector()
        _ = d.feed(TapEvent(tMs: 0, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 40, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
        _ = d.feed(TapEvent(tMs: 80, keyDown: true, keyCode: kVKRightCommand, otherKey: false))
        return d.feed(TapEvent(tMs: 400, keyDown: false, keyCode: kVKRightCommand, otherKey: false))
    }
}

import ApplicationServices
import Cocoa
import Foundation

let label = "devhub-hotkey"

func homeDevhub() -> String {
    let home = FileManager.default.homeDirectoryForCurrentUser.path
    return (home as NSString).appendingPathComponent(".devhub")
}

func logPath() -> String {
    return (homeDevhub() as NSString).appendingPathComponent("logs/hotkey.log")
}

func statePath() -> String {
    return (homeDevhub() as NSString).appendingPathComponent("hotkey-state.json")
}

func configPath() -> String {
    return (homeDevhub() as NSString).appendingPathComponent("config.yaml")
}

func rotateLogIfNeeded(_ path: String) {
    let fm = FileManager.default
    guard let attrs = try? fm.attributesOfItem(atPath: path),
          let size = attrs[.size] as? NSNumber,
          size.int64Value > 1_000_000 else { return }
    let rotated = path + ".1"
    try? fm.removeItem(atPath: rotated)
    try? fm.moveItem(atPath: path, toPath: rotated)
}

func logLine(_ msg: String) {
    let path = logPath()
    let dir = (path as NSString).deletingLastPathComponent
    try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
    rotateLogIfNeeded(path)
    let line = ISO8601DateFormatter().string(from: Date()) + " " + msg + "\n"
    guard let data = line.data(using: .utf8) else { return }
    if !FileManager.default.fileExists(atPath: path) {
        FileManager.default.createFile(atPath: path, contents: data)
        return
    }
    if let h = FileHandle(forWritingAtPath: path) {
        defer { try? h.close() }
        _ = try? h.seekToEnd()
        try? h.write(contentsOf: data)
    }
}

struct HotkeySettings {
    var enabled = true
    var key = "right_cmd"
    var intervalMs: UInt64 = defaultIntervalMs
    var apps: [String] = [
        "com.apple.Terminal",
        "com.googlecode.iterm2",
        "com.mitchellh.ghostty",
        "net.kovidgoyal.kitty",
        "dev.warp.Warp-Stable",
    ]
}

func parseYAMLScalar(_ raw: String) -> String {
    var s = raw.trimmingCharacters(in: .whitespaces)
    if s.hasPrefix("\"") && s.hasSuffix("\"") && s.count >= 2 {
        s = String(s.dropFirst().dropLast())
    }
    if s.hasPrefix("'") && s.hasSuffix("'") && s.count >= 2 {
        s = String(s.dropFirst().dropLast())
    }
    if let i = s.firstIndex(of: "#") {
        s = String(s[..<i]).trimmingCharacters(in: .whitespaces)
    }
    return s
}

func loadSettings() -> HotkeySettings {
    var s = HotkeySettings()
    guard let text = try? String(contentsOfFile: configPath(), encoding: .utf8) else {
        return s
    }
    let lines = text.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
    var inHotkey = false
    var inApps = false
    var apps: [String] = []
    for line in lines {
        let indent = line.prefix { $0 == " " || $0 == "\t" }.count
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        if trimmed.isEmpty || trimmed.hasPrefix("#") {
            continue
        }
        if indent == 0 {
            inHotkey = trimmed == "hotkey:" || trimmed.hasPrefix("hotkey:")
            inApps = false
            continue
        }
        if !inHotkey {
            continue
        }
        if trimmed.hasPrefix("apps:") {
            inApps = true
            let rest = parseYAMLScalar(String(trimmed.dropFirst(5)))
            if rest.hasPrefix("[") && rest.hasSuffix("]") {
                let inner = rest.dropFirst().dropLast()
                apps = inner.split(separator: ",").map { parseYAMLScalar(String($0)) }.filter { !$0.isEmpty }
                inApps = false
            }
            continue
        }
        if inApps && trimmed.hasPrefix("-") {
            let v = parseYAMLScalar(String(trimmed.dropFirst()).trimmingCharacters(in: .whitespaces))
            if !v.isEmpty { apps.append(v) }
            continue
        }
        inApps = false
        if trimmed.hasPrefix("enabled:") {
            let v = parseYAMLScalar(String(trimmed.dropFirst("enabled:".count))).lowercased()
            s.enabled = v != "false" && v != "no" && v != "0"
        } else if trimmed.hasPrefix("key:") {
            s.key = parseYAMLScalar(String(trimmed.dropFirst(4)))
        } else if trimmed.hasPrefix("interval_ms:") {
            if let n = UInt64(parseYAMLScalar(String(trimmed.dropFirst("interval_ms:".count)))) {
                s.intervalMs = n
            }
        }
    }
    if !apps.isEmpty {
        s.apps = apps
    }
    return s
}

func isTrusted(prompt: Bool) -> Bool {
    let opts = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: prompt] as CFDictionary
    return AXIsProcessTrustedWithOptions(opts)
}

func frontBundleID() -> String {
    NSWorkspace.shared.frontmostApplication?.bundleIdentifier ?? ""
}

func devhubBin() -> String {
    let exe = (CommandLine.arguments[0] as NSString).standardizingPath
    let dir = (exe as NSString).deletingLastPathComponent
    let sibling = (dir as NSString).appendingPathComponent("devhub")
    if FileManager.default.isExecutableFile(atPath: sibling) {
        return sibling
    }
    return "devhub"
}

func tmuxSocket() -> String {
    if let v = ProcessInfo.processInfo.environment["DEVHUB_TMUX_SOCKET"], !v.isEmpty {
        return v
    }
    return "devhub"
}

func runTmux(_ args: [String]) -> (Int32, String) {
    let p = Process()
    p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
    p.arguments = ["tmux", "-L", tmuxSocket()] + args
    let out = Pipe()
    let err = Pipe()
    p.standardOutput = out
    p.standardError = err
    do {
        try p.run()
        p.waitUntilExit()
    } catch {
        return (1, "\(error)")
    }
    let data = out.fileHandleForReading.readDataToEndOfFile()
    let text = String(data: data, encoding: .utf8) ?? ""
    return (p.terminationStatus, text)
}

func mostRecentClient() -> String? {
    let (st, out) = runTmux(["list-clients", "-F", "#{client_activity}\t#{client_name}"])
    if st != 0 {
        return nil
    }
    var bestName: String?
    var bestAct: Int64 = -1
    for line in out.split(separator: "\n") {
        let parts = line.split(separator: "\t", maxSplits: 1).map(String.init)
        guard parts.count == 2, let act = Int64(parts[0]) else { continue }
        if act >= bestAct {
            bestAct = act
            bestName = parts[1]
        }
    }
    return bestName
}

func writeTriggerTime() {
    let path = statePath()
    let body = "{\"last_trigger\":\(Int(Date().timeIntervalSince1970))}\n"
    try? body.write(toFile: path, atomically: true, encoding: .utf8)
}

func openPanel() {
    guard let client = mostRecentClient() else {
        logLine("skip: no attached tmux client on -L \(tmuxSocket())")
        return
    }
    let exe = devhubBin()
    let cmd = "'\(exe)' panel"
    let (st, out) = runTmux([
        "display-popup", "-E", "-c", client, "-w", "90%", "-h", "80%", cmd,
    ])
    if st != 0 {
        logLine("display-popup failed (\(st)): \(out)")
        return
    }
    writeTriggerTime()
    logLine("opened panel on client \(client)")
}

final class App: NSObject {
    let settings: HotkeySettings
    let detector: TapDetector
    let testMode: Bool
    var tap: CFMachPort?
    var startMs: UInt64 = 0

    init(settings: HotkeySettings, testMode: Bool) {
        self.settings = settings
        self.detector = TapDetector(intervalMs: settings.intervalMs)
        self.testMode = testMode
        self.startMs = UInt64(Date().timeIntervalSince1970 * 1000)
    }

    func nowMs() -> UInt64 {
        return UInt64(Date().timeIntervalSince1970 * 1000)
    }

    func handle(type: CGEventType, event: CGEvent) {
        if type == .keyDown || type == .keyUp {
            let code = UInt16(event.getIntegerValueField(.keyboardEventKeycode))
            if code != kVKRightCommand && code != kVKLeftCommand {
                if testMode {
                    print("other-key code=\(code)")
                }
                _ = detector.feed(TapEvent(tMs: nowMs(), keyDown: type == .keyDown, keyCode: code, otherKey: true))
            }
            return
        }
        if type != .flagsChanged {
            return
        }
        let code = UInt16(event.getIntegerValueField(.keyboardEventKeycode))
        let flags = event.flags
        let down: Bool
        if code == kVKRightCommand {
            down = flags.contains(.maskCommand)
        } else if code == kVKLeftCommand {
            down = flags.contains(.maskCommand)
        } else {
            return
        }
        if testMode {
            let side = code == kVKRightCommand ? "right-cmd" : "left-cmd"
            print("\(side) \(down ? "down" : "up")")
        }
        let fired = detector.feed(TapEvent(tMs: nowMs(), keyDown: down, keyCode: code, otherKey: false))
        if fired {
            if testMode {
                print("DOUBLE TAP")
            }
            logLine("double-tap right command")
            let bid = frontBundleID()
            if !settings.apps.contains(bid) {
                logLine("skip: frontmost app \(bid) not allowlisted")
                if testMode {
                    print("skip app \(bid)")
                }
                return
            }
            openPanel()
        }
    }

    func run() -> Int32 {
        if settings.key != "right_cmd" {
            logLine("only right_cmd is supported (got \(settings.key))")
        }
        if !settings.enabled {
            logLine("hotkey.enabled=false; exiting")
            return 0
        }
        if !isTrusted(prompt: true) {
            fputs("\(label): Accessibility is off. Enable it in System Settings → Privacy & Security → Accessibility, then retry. Input Monitoring may also be required for the event tap.\n", stderr)
            logLine("not trusted; exit")
            return 1
        }
        let mask = (1 << CGEventType.flagsChanged.rawValue)
            | (1 << CGEventType.keyDown.rawValue)
            | (1 << CGEventType.keyUp.rawValue)
        let unmanaged = Unmanaged.passUnretained(self)
        guard let tap = CGEvent.tapCreate(
            tap: .cgSessionEventTap,
            place: .headInsertEventTap,
            options: .listenOnly,
            eventsOfInterest: CGEventMask(mask),
            callback: { _, type, event, refcon in
                guard let refcon else { return Unmanaged.passUnretained(event) }
                let app = Unmanaged<App>.fromOpaque(refcon).takeUnretainedValue()
                if type == .tapDisabledByTimeout || type == .tapDisabledByUserInput {
                    if let t = app.tap {
                        CGEvent.tapEnable(tap: t, enable: true)
                    }
                    return Unmanaged.passUnretained(event)
                }
                app.handle(type: type, event: event)
                return Unmanaged.passUnretained(event)
            },
            userInfo: unmanaged.toOpaque()
        ) else {
            fputs("\(label): could not create event tap. Grant Input Monitoring in System Settings → Privacy & Security → Input Monitoring.\n", stderr)
            logLine("event tap create failed")
            return 1
        }
        self.tap = tap
        let src = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0)
        CFRunLoopAddSource(CFRunLoopGetCurrent(), src, .commonModes)
        CGEvent.tapEnable(tap: tap, enable: true)
        logLine("listening for right command double-tap")
        if testMode {
            print("devhub-hotkey test: double-tap Right Command (Ctrl-C to quit)")
        }
        CFRunLoopRun()
        return 0
    }
}

func printStatus() {
    let trusted = isTrusted(prompt: false)
    var last = 0
    if let data = try? Data(contentsOf: URL(fileURLWithPath: statePath())),
       let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
       let n = obj["last_trigger"] as? Int {
        last = n
    }
    print("trusted=\(trusted) last_trigger=\(last)")
}

let args = CommandLine.arguments
if args.contains("--check-trust") {
    exit(isTrusted(prompt: false) ? 0 : 1)
}
if args.contains("--status") {
    printStatus()
    exit(isTrusted(prompt: false) ? 0 : 1)
}
let testMode = args.contains("--test") || args.contains("test")
let settings = loadSettings()
exit(App(settings: settings, testMode: testMode).run())

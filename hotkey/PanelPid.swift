import Darwin
import Foundation

// Keep in sync with internal/config/panelpid.go.

func sanitizeClientName(_ name: String) -> String {
    var out = ""
    out.reserveCapacity(name.count)
    for ch in name.unicodeScalars {
        if CharacterSet.alphanumerics.contains(ch) || ch == "." || ch == "_" || ch == "-" {
            out.append(Character(ch))
        } else {
            out.append("-")
        }
    }
    return out
}

func panelPidPath(home: String, client: String) -> String {
    let run = (home as NSString).appendingPathComponent(".devhub/run")
    return (run as NSString).appendingPathComponent("panel-\(sanitizeClientName(client)).pid")
}

func readPidFile(_ path: String) -> pid_t? {
    guard let text = try? String(contentsOfFile: path, encoding: .utf8) else {
        return nil
    }
    let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
    guard let n = Int32(trimmed), n > 0 else {
        return nil
    }
    return n
}

func pidIsAlive(_ pid: pid_t) -> Bool {
    if pid <= 0 {
        return false
    }
    if kill(pid, 0) == 0 {
        return true
    }
    return errno == EPERM
}

func sendPanelBack(_ pid: pid_t) -> Bool {
    return kill(pid, SIGUSR1) == 0
}

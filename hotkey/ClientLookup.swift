import Foundation

// Keep in sync with internal/hotkey.ParseMostRecentClient.

func parseMostRecentClient(_ out: String) -> String? {
    var bestName: String?
    var bestAct: Int64 = -1
    for line in out.split(separator: "\n", omittingEmptySubsequences: false) {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        if trimmed.isEmpty { continue }
        let parts = trimmed.split(separator: "|", maxSplits: 1, omittingEmptySubsequences: false).map(String.init)
        guard parts.count == 2, let act = Int64(parts[0]), !parts[1].isEmpty else { continue }
        if act >= bestAct {
            bestAct = act
            bestName = parts[1]
        }
    }
    return bestName
}

func clipLog(_ s: String, _ n: Int = 200) -> String {
    let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.count <= n { return t }
    return String(t.prefix(n))
}

func shellQuote(_ s: String) -> String {
    return "'" + s.replacingOccurrences(of: "'", with: "'\"'\"'") + "'"
}

func parseSessionWindowClient(_ out: String) -> (String, String, String)? {
    let t = out.trimmingCharacters(in: .whitespacesAndNewlines)
    let parts = t.split(separator: "|", maxSplits: 2, omittingEmptySubsequences: false).map(String.init)
    guard parts.count == 3, !parts[0].isEmpty, !parts[1].isEmpty, !parts[2].isEmpty else {
        return nil
    }
    return (parts[0], parts[1], parts[2])
}

func panelPopupCommand(exe: String, from: String?, client: String?) -> String {
    var parts = [shellQuote(exe), "panel"]
    if let from, !from.isEmpty {
        parts += ["--from", shellQuote(from)]
    }
    if let client, !client.isEmpty {
        parts += ["--client", shellQuote(client)]
    }
    return parts.joined(separator: " ")
}

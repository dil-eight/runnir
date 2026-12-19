import Foundation

/// A summary of a crash report (.ips) of Runnir for a bug report: new text
/// built from a fixed list of fields, never a path, register, address,
/// message or another app's module. The report is read once and not kept.
struct CrashSummary: Equatable {
    enum Failure: Error, Equatable {
        case tooLarge, unreadable, notACrash, anotherApp, unsafeText

        var message: String {
            switch self {
            case .tooLarge: "This file is too large to be a crash report."
            case .unreadable: "Runnir cannot read this crash report."
            case .notACrash: "This file is not a crash report."
            case .anotherApp: "This crash report is from another app."
            case .unsafeText: "This crash report holds text Runnir will not share."
            }
        }
    }

    static let maximumSize = 2 * 1024 * 1024
    static let maximumFrames = 20
    static let bundleIDs: Set<String> = ["com.runnir.app", "com.runnir.app.dev", "com.runnir.app.local"]
    static let processes: Set<String> = ["runnir-core", "RunnirKeychain"]
    static let imageNames: Set<String> = ["Runnir", "Runnir Dev", "Runnir Local", "runnir-core", "RunnirKeychain"]
    private static let forbidden = ["/Users/", "/private/", "/Volumes/", "~/", "://", "ghp_", "gho_", "ghs_", "github_pat_"]

    let lines: [String]
    var text: String { lines.joined(separator: "\n") }

    /// Reads at most one byte more than the bound, so a larger file is refused without reading it all.
    static func make(contentsOf url: URL) throws(Failure) -> CrashSummary {
        guard let handle = try? FileHandle(forReadingFrom: url) else { throw .unreadable }
        defer { try? handle.close() }
        guard let data = try? handle.read(upToCount: maximumSize + 1) else { throw .unreadable }
        return try make(from: data)
    }

    /// An .ips file: a line of JSON (the header), then the report as one JSON object.
    static func make(from data: Data) throws(Failure) -> CrashSummary {
        guard data.count <= maximumSize else { throw .tooLarge }
        guard let newline = data.firstIndex(of: 0x0A),
              let header = (try? JSONSerialization.jsonObject(with: Data(data[..<newline]))) as? [String: Any]
        else { throw .unreadable }
        guard header["bug_type"] as? String == "309" else { throw .notACrash }
        guard let report = (try? JSONSerialization.jsonObject(with: Data(data[data.index(after: newline)...]))) as? [String: Any]
        else { throw .unreadable }

        let bundleInfo = report["bundleInfo"] as? [String: Any] ?? [:]
        let process: String
        if let id = (header["bundleID"] as? String) ?? (bundleInfo["CFBundleIdentifier"] as? String), bundleIDs.contains(id) {
            process = id
        } else if let name = report["procName"] as? String, processes.contains(name) {
            process = name
        } else {
            throw .anotherApp
        }

        guard let faulting = report["faultingThread"] as? Int,
              let threads = report["threads"] as? [[String: Any]], threads.indices.contains(faulting),
              let frames = threads[faulting]["frames"] as? [[String: Any]],
              let images = report["usedImages"] as? [[String: Any]]
        else { throw .unreadable }

        var lines = ["Process: \(process)", "Version: \(version(bundleInfo: bundleInfo, header: header))",
                     "macOS: \(macOS(report: report, header: header)) \(architecture(report["cpuType"]))",
                     "Exception: \(exception(report["exception"] as? [String: Any] ?? [:]))",
                     "Frames of the crashed thread:"]
        var used: [Int] = []
        var others = 0
        func fold() {
            if others == 1 { lines.append("  (other module)") }
            if others > 1 { lines.append("  (\(others) frames in other modules)") }
            others = 0
        }
        for frame in frames.prefix(maximumFrames) {
            guard let index = frame["imageIndex"] as? Int, images.indices.contains(index), isRunnir(images[index]),
                  let name = images[index]["name"] as? String, let offset = frame["imageOffset"] as? Int
            else {
                others += 1
                continue
            }
            fold()
            var line = "  \(name) + 0x\(String(offset, radix: 16))"
            if let symbol = frame["symbol"] as? String { line += " " + symbol.prefix(200) }
            lines.append(line)
            if !used.contains(index) { used.append(index) }
        }
        fold()
        let imageLines = used.compactMap { index -> String? in
            guard let name = images[index]["name"] as? String, let uuid = images[index]["uuid"] as? String,
                  matches(uuid, #"^[0-9A-Fa-f-]{32,36}$"#) else { return nil }
            return "  \(name) \(uuid)"
        }
        lines.append(imageLines.isEmpty ? "Images: none" : "Images:")
        lines += imageLines

        let summary = CrashSummary(lines: lines)
        guard isSafe(summary.text) else { throw .unsafeText }
        return summary
    }

    /// False for text that looks like a path, a link, an email address, a
    /// GitHub token or holds a control character other than a newline.
    static func isSafe(_ text: String) -> Bool {
        if forbidden.contains(where: text.contains) { return false }
        if matches(text, #"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}"#) { return false }
        return !text.unicodeScalars.contains { $0 != "\n" && CharacterSet.controlCharacters.contains($0) }
    }

    private static func isRunnir(_ image: [String: Any]) -> Bool {
        if let name = image["name"] as? String, imageNames.contains(name) { return true }
        return (image["CFBundleIdentifier"] as? String)?.hasPrefix("com.runnir.") == true
    }

    private static func version(bundleInfo: [String: Any], header: [String: Any]) -> String {
        let short = [bundleInfo["CFBundleShortVersionString"], header["app_version"]].lazy
            .compactMap { $0 as? String }.first { matches($0, #"^[0-9A-Za-z.+-]{1,40}$"#) }
        let build = [bundleInfo["CFBundleVersion"], header["build_version"]].lazy
            .compactMap { $0 as? String }.first { matches($0, #"^[0-9A-Za-z.+-]{1,40}$"#) }
        guard let short else { return "unknown" }
        return build.map { "\(short) (\($0))" } ?? short
    }

    private static func macOS(report: [String: Any], header: [String: Any]) -> String {
        let source = ((report["osVersion"] as? [String: Any])?["train"] as? String) ?? (header["os_version"] as? String) ?? ""
        guard let range = source.range(of: #"\d+(\.\d+)?"#, options: .regularExpression) else { return "unknown" }
        return String(source[range])
    }

    private static func architecture(_ cpuType: Any?) -> String {
        switch cpuType as? String {
        case "ARM-64": "arm64"
        case "X86-64": "x86_64"
        default: "unknown"
        }
    }

    private static func exception(_ exception: [String: Any]) -> String {
        let pattern = #"^[A-Z][A-Z0-9_]{1,40}$"#
        let type = (exception["type"] as? String).flatMap { matches($0, pattern) ? $0 : nil }
        let signal = (exception["signal"] as? String).flatMap { matches($0, pattern) ? $0 : nil }
        switch (type, signal) {
        case let (type?, signal?): return "\(type) (\(signal))"
        case let (type?, nil): return type
        case let (nil, signal?): return signal
        case (nil, nil): return "unknown"
        }
    }

    private static func matches(_ text: String, _ pattern: String) -> Bool {
        text.range(of: pattern, options: .regularExpression) != nil
    }
}

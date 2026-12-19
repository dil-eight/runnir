# A Crash Report Attached To A Bug Report Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Report a Bug can carry a summary of a Runnir crash report the user chooses, and every link to GitHub has a fallback when the browser does not open it (B18–B20).

**Architecture:** A pure parser `CrashSummary` turns one `.ips` file into new text from a fixed list of fields; `BugReportDraft` puts it into the issue body; the Report a Bug sheet attaches, previews and removes it and handles links the browser refuses. Swift only, no Core change.

**Tech Stack:** Swift 6, SwiftUI, Foundation (`JSONSerialization`, `FileHandle`), AppKit (`NSOpenPanel`, `NSPasteboard`), Swift Testing.

Spec: [2026-12-16-crash-report-import-design.md](../specs/2026-12-16-crash-report-import-design.md).

## Global Constraints

- Swift 6, SwiftUI, Foundation and AppKit only; no new dependency; no Core, proto or analytics change.
- Alerts are Runnir's own `.dialog` with `DialogPanel`, never `.alert`, `.confirmationDialog` or `NSAlert` (`DropdownTests`).
- Every clickable control shows the hand pointer: buttons use `DesignButtonStyle()` or `.hit` (`PointerCoverageTests`).
- Accepted processes: bundle IDs `com.runnir.app`, `com.runnir.app.dev`, `com.runnir.app.local`; processes `runnir-core`, `RunnirKeychain`.
- Runnir images: `name` in `Runnir`, `Runnir Dev`, `Runnir Local`, `runnir-core`, `RunnirKeychain`, or `CFBundleIdentifier` starting with `com.runnir.`. Never read a path.
- Bounds: 2 MiB per file, 20 frames, 8,000 characters per address.
- Refusal texts, exactly: "This file is too large to be a crash report.", "Runnir cannot read this crash report.", "This file is not a crash report.", "This crash report is from another app.", "This crash report holds text Runnir will not share."
- The summary check fails on `/Users/`, `/private/`, `/Volumes/`, `~/`, `://`, an email address, `ghp_`, `gho_`, `ghs_`, `github_pat_`, or a control character other than a newline.
- New files are listed in `apps/macos/Runnir.xcodeproj/project.pbxproj` by hand (file reference, build file, the group `B00000000000000000000021`, the app's or tests' Sources phase).
- Build and test with `-derivedDataPath build/crash` (never the DerivedData of a running Runnir Dev); sign a build with `scripts/sign-dev-build.sh` before launching it.
- Commits signed (`git commit -S`), no AI attribution anywhere.

---

### Task 1: The Crash Summary

**Files:**
- Create: `apps/macos/Runnir/Features/Desktop/CrashSummary.swift`
- Create: `apps/macos/RunnirTests/CrashSummaryTests.swift`
- Modify: `apps/macos/Runnir.xcodeproj/project.pbxproj`

**Interfaces:**
- Produces: `struct CrashSummary: Equatable { let lines: [String]; var text: String; static func make(from: Data) throws(CrashSummary.Failure) -> CrashSummary; static func make(contentsOf: URL) throws(CrashSummary.Failure) -> CrashSummary; static func isSafe(_: String) -> Bool }`, `enum CrashSummary.Failure: Error, Equatable { case tooLarge, unreadable, notACrash, anotherApp, unsafeText; var message: String }`, `CrashSummary.maximumSize` (2 MiB).

- [ ] **Step 1: Add the files to the project.** Create both files empty (`import Foundation`), then in `project.pbxproj`:

```
		BB2000000000000000001001 = {isa = PBXBuildFile; fileRef = BB2000000000000000000001; };
		BB2000000000000000001002 = {isa = PBXBuildFile; fileRef = BB2000000000000000000002; };
```
after the line of `BB6100000000000000001002` (PBXBuildFile section);

```
		BB2000000000000000000001 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = Runnir/Features/Desktop/CrashSummary.swift; sourceTree = SOURCE_ROOT; };
		BB2000000000000000000002 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = RunnirTests/CrashSummaryTests.swift; sourceTree = SOURCE_ROOT; };
```
after the line of `BB6100000000000000000002` (PBXFileReference section); `BB2000000000000000000001, BB2000000000000000000002, ` at the start of the `children` of group `B00000000000000000000021`; `BB2000000000000000001001, ` at the start of `files` of `A00000000000000000070001 /* Sources */` (the app) and `BB2000000000000000001002, ` at the start of `files` of `A00000000000000000070002 /* Sources */` (the tests). Check: `grep -c BB20 apps/macos/Runnir.xcodeproj/project.pbxproj` prints `8`.

- [ ] **Step 2: Write the failing tests** in `apps/macos/RunnirTests/CrashSummaryTests.swift`:

```swift
import Foundation
import Testing
@testable import Runnir

@Suite struct CrashSummaryTests {
    private static var header: [String: Any] { [
        "bug_type": "309", "bundleID": "com.runnir.app", "app_name": "Runnir", "app_version": "0.1.0",
        "build_version": "42", "os_version": "macOS 27.2.1 (26B131)", "incident_id": "SYNTHETIC-INCIDENT",
    ] }

    /// A report of the app with synthetic secrets everywhere the summary must not look.
    private static func report(frames: [[String: Any]]? = nil, images: [[String: Any]]? = nil) -> [String: Any] {
        [
            "procName": "Runnir",
            "procPath": "/Users/jane/Secret Project/Runnir.app/Contents/MacOS/Runnir",
            "cpuType": "ARM-64",
            "osVersion": ["train": "macOS 27.2.1", "build": "26B131"],
            "bundleInfo": ["CFBundleShortVersionString": "0.1.0", "CFBundleVersion": "42", "CFBundleIdentifier": "com.runnir.app"],
            "exception": ["type": "EXC_BAD_ACCESS", "signal": "SIGSEGV", "codes": "0x0000000000000001, 0x000000000000dead",
                          "subtype": "KERN_INVALID_ADDRESS at 0x000000000000dead"],
            "asi": ["libsystem_c.dylib": ["token ghp_SYNTHETIC0123456789 for jane@example.com in /Users/jane/secret"]],
            "termination": ["indicator": "Segmentation fault: 11", "byProc": "exc handler"],
            "crashReporterKey": "SYNTHETIC-KEY",
            "faultingThread": 0,
            "threads": [["triggered": true, "frames": frames ?? [
                ["imageIndex": 1, "imageOffset": 100, "symbol": "swift_retain"],
                ["imageIndex": 2, "imageOffset": 200, "symbol": "-[SecretVendor leak:]"],
                ["imageIndex": 0, "imageOffset": 0x1a2b, "symbol": "DesktopState.open()"],
                ["imageIndex": 1, "imageOffset": 300],
            ]]],
            "usedImages": images ?? [
                ["name": "Runnir", "uuid": "11111111-2222-3333-4444-555555555555", "CFBundleIdentifier": "com.runnir.app",
                 "path": "/Users/jane/Secret Project/Runnir.app/Contents/MacOS/Runnir"],
                ["name": "libswiftCore.dylib", "uuid": "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE", "path": "/usr/lib/swift/libswiftCore.dylib"],
                ["name": "SecretVendorKit", "uuid": "99999999-8888-7777-6666-555555555555", "path": "/Users/jane/Frameworks/SecretVendorKit"],
            ],
        ]
    }

    private func ips(header: [String: Any] = Self.header, report: [String: Any]? = Self.report()) throws -> Data {
        var data = try JSONSerialization.data(withJSONObject: header)
        data.append(0x0A)
        if let report { data.append(try JSONSerialization.data(withJSONObject: report)) }
        return data
    }

    @Test func theAppsReportBecomesASummaryOfListedFieldsOnly() throws {
        let summary = try CrashSummary.make(from: ips())
        #expect(summary.text == """
        Process: com.runnir.app
        Version: 0.1.0 (42)
        macOS: 27.2 arm64
        Exception: EXC_BAD_ACCESS (SIGSEGV)
        Frames of the crashed thread:
          (2 frames in other modules)
          Runnir + 0x1a2b DesktopState.open()
          (other module)
        Images:
          Runnir 11111111-2222-3333-4444-555555555555
        """)
    }

    @Test func nothingOutsideTheListReachesTheText() throws {
        let text = try CrashSummary.make(from: ips()).text
        for secret in ["ghp_", "jane", "example.com", "/Users/", "Secret", "dead", "Segmentation", "SYNTHETIC", "swift_retain",
                       "libswiftCore", "26B131", "AAAAAAAA"] {
            #expect(!text.contains(secret), "\(secret) leaked into the summary")
        }
    }

    @Test func theDevBuildAndTheCoreAreAccepted() throws {
        var dev = Self.header
        dev["bundleID"] = "com.runnir.app.dev"
        #expect(try CrashSummary.make(from: ips(header: dev)).lines.first == "Process: com.runnir.app.dev")

        var core = Self.header
        core.removeValue(forKey: "bundleID")
        core["app_version"] = ""
        var report = Self.report(frames: [["imageIndex": 0, "imageOffset": 16, "symbol": "runtime.sigpanic"]],
                                 images: [["name": "runnir-core", "uuid": "12345678-1234-1234-1234-123456789ABC", "path": "/Applications/x"]])
        report["procName"] = "runnir-core"
        report.removeValue(forKey: "bundleInfo")
        let summary = try CrashSummary.make(from: ips(header: core, report: report))
        #expect(summary.lines.first == "Process: runnir-core")
        #expect(summary.lines.contains("Version: unknown"))
        #expect(summary.lines.contains("  runnir-core + 0x10 runtime.sigpanic"))
        #expect(summary.lines.contains("  runnir-core 12345678-1234-1234-1234-123456789ABC"))
    }

    @Test func refusals() throws {
        var other = Self.header
        other["bundleID"] = "com.example.Other"
        var otherReport = Self.report()
        otherReport["procName"] = "Other"
        #expect(throws: CrashSummary.Failure.anotherApp) { try CrashSummary.make(from: ips(header: other, report: otherReport)) }

        var hang = Self.header
        hang["bug_type"] = "288"
        #expect(throws: CrashSummary.Failure.notACrash) { try CrashSummary.make(from: ips(header: hang)) }

        #expect(throws: CrashSummary.Failure.unreadable) { try CrashSummary.make(from: Data("not json\n{}".utf8)) }
        #expect(throws: CrashSummary.Failure.unreadable) { try CrashSummary.make(from: ips(report: nil)) }
        var noThreads = Self.report()
        noThreads.removeValue(forKey: "threads")
        #expect(throws: CrashSummary.Failure.unreadable) { try CrashSummary.make(from: ips(report: noThreads)) }
        #expect(throws: CrashSummary.Failure.tooLarge) { try CrashSummary.make(from: Data(count: CrashSummary.maximumSize + 1)) }
    }

    @Test func aFileLargerThanTheBoundIsRefusedWithoutReadingItAll() throws {
        let url = FileManager.default.temporaryDirectory.appending(path: "crash-\(UUID().uuidString).ips")
        try Data(count: CrashSummary.maximumSize + 1).write(to: url)
        defer { try? FileManager.default.removeItem(at: url) }
        #expect(throws: CrashSummary.Failure.tooLarge) { try CrashSummary.make(contentsOf: url) }

        try ips().write(to: url)
        #expect(try CrashSummary.make(contentsOf: url).lines.first == "Process: com.runnir.app")
    }

    @Test func aSymbolHoldingAPathRefusesTheSummary() throws {
        let report = Self.report(frames: [["imageIndex": 0, "imageOffset": 1, "symbol": "closure in /Users/jane/x.swift"]])
        #expect(throws: CrashSummary.Failure.unsafeText) { try CrashSummary.make(from: ips(report: report)) }
    }

    @Test func atMostTwentyFrames() throws {
        let frames = (0..<30).map { ["imageIndex": 0, "imageOffset": $0, "symbol": "f\($0)"] as [String: Any] }
        let lines = try CrashSummary.make(from: ips(report: Self.report(frames: frames))).lines
        #expect(lines.filter { $0.hasPrefix("  Runnir + ") }.count == 20)
        #expect(lines.contains("  Runnir + 0x13 f19"))
        #expect(!lines.contains("  Runnir + 0x14 f20"))
    }

    @Test func theCheck() {
        #expect(CrashSummary.isSafe("Runnir + 0x1 @objc thunk for Foo.bar()\nnext"))
        for unsafe in ["/Users/x", "/private/var", "/Volumes/X", "~/x", "https://x", "a@b.io", "ghp_x", "gho_x", "ghs_x", "github_pat_x", "a\tb", "a\u{7}b"] {
            #expect(!CrashSummary.isSafe(unsafe), "\(unsafe) passed the check")
        }
    }
}
```

- [ ] **Step 3: Run them to see them fail.**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/CrashSummaryTests 2>&1 | tail -20`
Expected: build fails, `cannot find 'CrashSummary' in scope`.

- [ ] **Step 4: Write `apps/macos/Runnir/Features/Desktop/CrashSummary.swift`:**

```swift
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
```

- [ ] **Step 5: Run the tests to see them pass.**

Run: the command of Step 3.
Expected: `Test run with 8 tests in 1 suite passed`.

- [ ] **Step 6: Commit** — `git add apps/macos/Runnir/Features/Desktop/CrashSummary.swift apps/macos/RunnirTests/CrashSummaryTests.swift apps/macos/Runnir.xcodeproj/project.pbxproj && git commit -S -m "App: a summary of a Runnir crash report"`.

### Task 2: The Summary In The Bug Report

**Files:**
- Modify: `apps/macos/Runnir/Features/Desktop/BugReport.swift` (`BugReportDraft`)
- Create: `apps/macos/RunnirTests/BugReportDraftTests.swift`
- Modify: `apps/macos/Runnir.xcodeproj/project.pbxproj`

**Interfaces:**
- Consumes: `CrashSummary(lines:)`, `CrashSummary.text` from Task 1.
- Produces: `BugReportDraft.crashSummary: CrashSummary?` (a `var`, default `nil`), `BugReportDraft.copyText: String`, `BugReportDraft.urlIsTooLong: Bool`, `BugReportDraft.emptyIssueURL: URL`, `BugReportDraft.maximumURLLength` (8,000).

- [ ] **Step 1: Add the test file to the project** as in Task 1 Step 1, with `BB2000000000000000000003` (file reference, path `RunnirTests/BugReportDraftTests.swift`) and `BB2000000000000000001003` (build file), added to the group and to the tests' Sources phase `A00000000000000000070002`. Check: `grep -c BB20 apps/macos/Runnir.xcodeproj/project.pbxproj` prints `12`.

- [ ] **Step 2: Write the failing tests** in `apps/macos/RunnirTests/BugReportDraftTests.swift`:

```swift
import Foundation
import Testing
@testable import Runnir

@Suite struct BugReportDraftTests {
    private let draft = BugReportDraft(appVersion: "0.1.0 (42)", coreVersion: "0.1.0", macOSVersion: "27.2", architecture: "arm64")

    private func query(_ url: URL) -> [String: String] {
        let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        return Dictionary(uniqueKeysWithValues: items.map { ($0.name, $0.value ?? "") })
    }

    @Test func withoutASummaryTheBodyHasNoDiagnosticSection() {
        #expect(!draft.body.contains("Diagnostic Summary"))
        #expect(draft.body.contains("## Environment\n\n- Runnir version/build: 0.1.0 (42)"))
    }

    @Test func theSummaryGoesBeforeThePrivacyCheck() throws {
        var withSummary = draft
        withSummary.crashSummary = CrashSummary(lines: ["Process: com.runnir.app", "Version: 0.1.0 (42)"])
        let body = withSummary.body
        let section = try #require(body.range(of: "## Optional Sanitized Diagnostic Summary\n\n```text\nProcess: com.runnir.app\nVersion: 0.1.0 (42)\n```\n\n## Privacy Check"))
        #expect(body[..<section.lowerBound].hasSuffix("- Architecture (arm64/amd64): arm64\n\n"))
    }

    @Test func theAddressCarriesTheBodyUnchanged() {
        var withSummary = draft
        withSummary.crashSummary = CrashSummary(lines: ["Runnir + 0x1 Größe & #frag +plus ?q=1 %20 😀"])
        let items = query(withSummary.url)
        #expect(items["title"] == "[Bug] ")
        #expect(items["body"] == withSummary.body)
        // GitHub reads a bare "+" in a query as a space.
        #expect(!withSummary.url.absoluteString.contains("+"))
        #expect(withSummary.copyText == "[Bug] \n\n" + withSummary.body)
    }

    @Test func aLongReportIsTooLongForALink() {
        #expect(!draft.urlIsTooLong)
        var long = draft
        long.crashSummary = CrashSummary(lines: Array(repeating: "Runnir + 0x1a2b DesktopState.open()", count: 300))
        #expect(long.urlIsTooLong)
        #expect(query(long.emptyIssueURL) == ["title": "[Bug] "])
        #expect(long.emptyIssueURL.absoluteString.hasPrefix("https://github.com/dil-eight/runnir/issues/new?"))
    }
}
```

- [ ] **Step 3: Run them to see them fail.**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/BugReportDraftTests 2>&1 | tail -20`
Expected: build fails, `value of type 'BugReportDraft' has no member 'crashSummary'`.

- [ ] **Step 4: Change `BugReportDraft`** in `BugReport.swift`. After `let architecture: String` add:

```swift
    /// A crash report's summary the user attached, for the template's optional section.
    var crashSummary: CrashSummary? = nil

    /// Longer addresses are not opened: GitHub and browsers refuse them.
    static let maximumURLLength = 8_000
```

In `body`, replace the line `## Privacy Check` with `\(diagnosticSection)## Privacy Check` (the blank line after the environment lines stays before it). After `body` add:

```swift
    /// The template's optional section with the summary, or nothing.
    private var diagnosticSection: String {
        guard let crashSummary else { return "" }
        return "## Optional Sanitized Diagnostic Summary\n\n```text\n\(crashSummary.text)\n```\n\n"
    }

    /// The title and body, to paste into an issue by hand.
    var copyText: String { "\(title)\n\n\(body)" }

    var urlIsTooLong: Bool { url.absoluteString.count > Self.maximumURLLength }

    /// The new-issue page with the title only, for a report pasted by hand.
    var emptyIssueURL: URL { Self.issueURL([URLQueryItem(name: "title", value: title)]) }

    /// `URLComponents` leaves "+" as it is in a query, which GitHub reads as a space.
    private static func issueURL(_ items: [URLQueryItem]) -> URL {
        var components = URLComponents(url: newIssue, resolvingAgainstBaseURL: false)!
        components.queryItems = items
        components.percentEncodedQuery = components.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B")
        return components.url!
    }
```

Replace the body of `url` with `Self.issueURL([URLQueryItem(name: "title", value: title), URLQueryItem(name: "body", value: body)])`.

- [ ] **Step 5: Run the tests to see them pass** — the command of Step 3, then the same with `-only-testing:RunnirTests/CrashSummaryTests`. Expected: both pass.

- [ ] **Step 6: Commit** — `git add apps/macos/Runnir/Features/Desktop/BugReport.swift apps/macos/RunnirTests/BugReportDraftTests.swift apps/macos/Runnir.xcodeproj/project.pbxproj && git commit -S -m "App: a crash summary in the bug report's body"`.

### Task 3: The Sheet And The Links

**Files:**
- Modify: `apps/macos/Runnir/Features/Desktop/BugReport.swift` (`BugReportSheet`)
- Modify: `apps/macos/Runnir/Features/Desktop/DesktopViews.swift:85-105` (`ProjectLink`)

**Interfaces:**
- Consumes: `CrashSummary.make(contentsOf:)`, `CrashSummary.Failure.message`, `BugReportDraft.crashSummary`, `.copyText`, `.urlIsTooLong`, `.emptyIssueURL`.
- Produces: no new API; the call `BugReportSheet(draft:)` in `DesktopViews.swift` stays as it is.

- [ ] **Step 1: Replace `BugReportSheet`** in `BugReport.swift` (add `import UniformTypeIdentifiers` at the top):

```swift
/// Shows what a bug report will contain before it opens on GitHub, and
/// attaches the summary of a crash report the user chooses.
struct BugReportSheet: View {
    @State var draft: BugReportDraft
    /// Why the chosen file was not attached.
    @State private var refusal: String?
    /// The browser did not open the draft.
    @State private var browserFailed = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Report a Bug").font(.system(size: 15, weight: .semibold))
            Text("Runnir opens a draft of a new issue in its public GitHub repository in your browser, with these details filled in. They travel in the page's address, so GitHub receives them when the page opens and your browser history keeps them, even if you never submit. Once you submit, the issue and your GitHub name are public.")
                .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground).fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 4) {
                ForEach(draft.environment, id: \.self) { line in
                    Text(line).font(.system(size: 12, design: .monospaced)).textSelection(.enabled)
                }
            }
            .padding(10).frame(maxWidth: .infinity, alignment: .leading)
            .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 6))
            if let summary = draft.crashSummary {
                VStack(alignment: .leading, spacing: 6) {
                    HStack {
                        Text("Crash report summary").font(.system(size: 12, weight: .semibold))
                        Spacer()
                        Button("Remove") { draft.crashSummary = nil }.buttonStyle(DesignButtonStyle())
                    }
                    ScrollView {
                        Text(summary.text).font(.system(size: 11, design: .monospaced)).textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 160).padding(10)
                    .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 6))
                }
            }
            if let refusal { note(refusal) }
            if draft.urlIsTooLong {
                note("This report is too long for a link. Copy it, open an empty issue and paste it there.")
            } else if browserFailed {
                note("Runnir could not open your browser. Copy the report and paste it into a new issue on GitHub.")
            }
            Text("Describe the problem there without repository names, code, logs or secrets. Security problems go through SECURITY.md, not a public issue.")
                .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground).fixedSize(horizontal: false, vertical: true)
            HStack {
                Button("Copy Details") { copy(draft.environment.joined(separator: "\n")) }
                Button("Attach a Crash Report...") { attachCrashReport() }
                    .help("Choose a crash report of Runnir in Library › Logs › DiagnosticReports")
                Spacer()
            }
            .buttonStyle(DesignButtonStyle())
            HStack {
                if draft.urlIsTooLong || browserFailed {
                    Button("Copy Report") { copy(draft.copyText) }
                }
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                if draft.urlIsTooLong {
                    Button("Open Empty Issue") { open(draft.emptyIssueURL) }
                }
                Button("Open Draft on GitHub") { open(draft.url) }
                    .keyboardShortcut(.defaultAction)
                    .buttonStyle(DesignButtonStyle(primary: true))
                    .disabled(draft.urlIsTooLong)
            }
            .buttonStyle(DesignButtonStyle())
        }
        .padding(20).frame(width: 520)
        .countsUsage(.overlayAppBugReport)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.system(size: 12)).foregroundStyle(RunnirTheme.warning).fixedSize(horizontal: false, vertical: true)
    }

    private func copy(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    /// Opens the page; the sheet stays with Copy Report when the browser does not take it.
    private func open(_ url: URL) {
        openURL(url) { accepted in
            if accepted { dismiss() } else { browserFailed = true }
        }
    }

    private func attachCrashReport() {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        panel.allowedContentTypes = [UTType(filenameExtension: "ips") ?? .data]
        panel.directoryURL = FileManager.default.homeDirectoryForCurrentUser.appending(path: "Library/Logs/DiagnosticReports")
        panel.message = "Choose a crash report of Runnir. Only a summary of listed fields is added to the report."
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            draft.crashSummary = try CrashSummary.make(contentsOf: url)
            refusal = nil
        } catch {
            draft.crashSummary = nil
            refusal = error.message
        }
    }
}
```

- [ ] **Step 2: `ProjectLink` with a fallback.** In `DesktopViews.swift`, give `ProjectLink` `@State private var browserFailed = false`, open with `openURL(Self.url) { accepted in if !accepted { browserFailed = true } }`, and after `.accessibilityLabel("Open Runnir on GitHub")` add:

```swift
        .dialog(isPresented: $browserFailed) {
            DialogPanel(title: "Runnir could not open your browser.",
                        message: "Copy the link and open it in a browser: \(Self.url.absoluteString)") {
                DialogButton(choice: DialogChoice(title: "Close")) { browserFailed = false }
                DialogButton(choice: DialogChoice(title: "Copy Link", kind: .action)) {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(Self.url.absoluteString, forType: .string)
                    browserFailed = false
                }
            }
        }
```

`ProjectLink` sits in the Manager's toolbar and the workspace window's sidebar header, both inside a root with `.dropdownHost()`; if `DesktopViews.swift` needs `import AppKit` for `NSPasteboard`, add it.

- [ ] **Step 3: Build and run the unit tests.**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests 2>&1 | tail -5`
Expected: `** TEST SUCCEEDED **` (with `DropdownTests` and `PointerCoverageTests`).

- [ ] **Step 4: Try it in a running build.** Build into `build/crash`, sign with `scripts/sign-dev-build.sh` and open it. In Report a Bug:
  - Attach a Crash Report… with a synthetic `.ips` of Runnir written from the test fixture (save `ips()` of `CrashSummaryTests` to the scratchpad with a small Swift or Python script): the summary shows; Remove takes it away.
  - Another app's report from `~/Library/Logs/DiagnosticReports` (any `.ips` that exists): "This crash report is from another app." and nothing attached. Do not copy that file anywhere.
  - Open Draft on GitHub opens the browser with the section in the body; close the tab without submitting.
  - A screenshot of the sheet with a summary, in light and dark.

- [ ] **Step 5: Commit** — `git add apps/macos/Runnir/Features/Desktop/BugReport.swift apps/macos/Runnir/Features/Desktop/DesktopViews.swift && git commit -S -m "App: attach a crash report to a bug report, and fallbacks for links"`.

### Task 4: The Documents

**Files:**
- Modify: `docs/product/analytics-and-crash-reporting.md`
- Modify: `docs/product/mvp-implementation-checklist.md`
- Modify: `docs/product/implementation-status.md`
- Modify: `docs/superpowers/specs/2026-12-16-crash-report-import-design.md`

- [ ] **Step 1: `analytics-and-crash-reporting.md`.** The status line: crash import built on the date (user-chosen `.ips`, a summary of listed fields, nothing kept), the Copy Link and Copy Report fallbacks and the 8,000-character bound built; automatic acquisition and Go Core panics not built. In "Local Diagnostics And Crash Sources" replace "Proposed app-managed retention…" with: no records are kept; the summary lives in the open sheet.
- [ ] **Step 2: Checklist.** Tick B18, B19 and B20 in "Feedback And Diagnostics Track" with a link to the spec; add a row B20 to the built table at the top (what is built, covered by `CrashSummaryTests` and `BugReportDraftTests`; not tried: a real crash report of a signed build). In the lifecycle track, tick B23, B25, B26, B27, B28 and B29, which the built table already lists; leave B22 and B24. Update the "Not started" line.
- [ ] **Step 3: `implementation-status.md`.** One line under the app's features: what Task 1–3 built, how it was checked, and "not yet tried: a crash report from a real crash of a signed build".
- [ ] **Step 4: The spec's status** — "built on <date>".
- [ ] **Step 5: Commit** — `git commit -S -am "Docs: crash reports in bug reports are built"`.

### Task 5: Pull Request, CI And Review

- [ ] **Step 1:** `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash build`, and the unit tests of Task 3 Step 3.
- [ ] **Step 2:** Push `dilbarov/crash-import` (force with lease: the branch was reset to `main`), open the pull request (no AI attribution), read CI, request `@codex review` and fix until it passes.
- [ ] **Step 3:** Merge only on the user's word (rebase, `--admin`).

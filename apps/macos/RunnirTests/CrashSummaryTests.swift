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

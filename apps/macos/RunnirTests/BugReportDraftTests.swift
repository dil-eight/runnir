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

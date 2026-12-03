import Foundation
import Testing
@testable import Runnir

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct LocalRunIntroTests {
    private func defaults() -> UserDefaults {
        let name = "LocalRunIntroTests-\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        return defaults
    }

    @Test func theCardShowsOncePerWorkspaceAndStaysClosed() {
        let store = defaults()
        let first = UUID(), second = UUID()
        let intro = LocalRunIntro(defaults: store)
        #expect(intro.isShown(for: first) && intro.isShown(for: second))
        intro.dismiss(first)
        #expect(!intro.isShown(for: first) && intro.isShown(for: second))
        // A later launch reads what was closed.
        let relaunched = LocalRunIntro(defaults: store)
        #expect(!relaunched.isShown(for: first) && relaunched.isShown(for: second))
        // Closing twice changes nothing; a removed workspace is forgotten.
        relaunched.dismiss(first)
        relaunched.forget(first)
        #expect(relaunched.isShown(for: first))
    }

    @Test func theFirstWorkspaceIsCountedOnceAndOnlyAtUsageAnalytics() {
        let mark = FirstWorkspaceMark(defaults: defaults())
        for level: CoreAnalyticsLevel? in [nil, .off, .basic] { #expect(!mark.shouldCount(level: level)) }
        #expect(mark.shouldCount(level: .full))
        mark.counted()
        #expect(!mark.shouldCount(level: .full))
    }
}

import Foundation
import Testing
@testable import Runnir

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct LaunchAtLoginTests {
    private final class FakeItem: LoginItemControlling {
        var status: LoginItemStatus
        var failure: Error?
        private(set) var registrations = 0
        private(set) var removals = 0

        init(_ status: LoginItemStatus = .disabled) { self.status = status }

        func register() throws {
            if let failure { throw failure }
            registrations += 1
            status = .enabled
        }

        func unregister() throws {
            if let failure { throw failure }
            removals += 1
            status = .disabled
        }
    }

    private struct Refused: LocalizedError { var errorDescription: String? { "Refused." } }

    private func defaults() -> UserDefaults {
        let suite = "LaunchAtLoginTests-\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        return defaults
    }

    @Test func theFirstLaunchTurnsItOn() {
        let item = FakeItem()
        let launch = LaunchAtLogin(item: item, defaults: defaults())
        launch.applyDefaultAtLaunch(build: .release)
        #expect(item.registrations == 1)
        #expect(launch.isOn)
    }

    @Test func aSwitchTurnedOffStaysOffAtTheNextLaunch() {
        let store = defaults()
        let item = FakeItem()
        LaunchAtLogin(item: item, defaults: store).applyDefaultAtLaunch(build: .release)
        let launch = LaunchAtLogin(item: item, defaults: store)
        launch.setOn(false)
        #expect(!launch.isOn)

        let next = LaunchAtLogin(item: item, defaults: store)
        next.applyDefaultAtLaunch(build: .release)
        #expect(item.registrations == 1, "the default is applied once")
        #expect(!next.isOn)
    }

    @Test func aChoiceMadeBeforeTheDefaultWasAppliedIsKept() {
        let store = defaults()
        let item = FakeItem()
        LaunchAtLogin(item: item, defaults: store).setOn(false)
        let launch = LaunchAtLogin(item: item, defaults: store)
        launch.applyDefaultAtLaunch(build: .release)
        #expect(item.registrations == 0)
        #expect(!launch.isOn)
    }

    @Test func aLoginItemMacOSAlreadyHasIsNotRegisteredAgain() {
        for status in [LoginItemStatus.enabled, .needsApproval] {
            let item = FakeItem(status)
            let launch = LaunchAtLogin(item: item, defaults: defaults())
            launch.applyDefaultAtLaunch(build: .release)
            #expect(item.registrations == 0)
            #expect(launch.isOn)
        }
    }

    @Test func aFailedRegistrationIsTriedAgainAtTheNextLaunch() {
        let store = defaults()
        let item = FakeItem()
        item.failure = Refused()
        let launch = LaunchAtLogin(item: item, defaults: store)
        launch.applyDefaultAtLaunch(build: .release)
        #expect(!launch.isOn)
        #expect(launch.error?.contains("Refused.") == true)

        item.failure = nil
        let next = LaunchAtLogin(item: item, defaults: store)
        next.applyDefaultAtLaunch(build: .release)
        #expect(next.isOn)
        #expect(item.registrations == 1)
    }

    @Test func devBuildsDoNotStartAtLogin() {
        let item = FakeItem()
        let launch = LaunchAtLogin(item: item, defaults: defaults())
        launch.applyDefaultAtLaunch(build: .dev)
        #expect(item.registrations == 0)
        for build in RunnirBuild.allCases where build != .dev {
            #expect(LaunchAtLogin.appliesDefault(to: build))
        }
    }

    @Test func theSwitchRegistersAndRemovesAndSaysWhyItFailed() {
        let item = FakeItem()
        let launch = LaunchAtLogin(item: item, defaults: defaults())
        launch.setOn(true)
        #expect(launch.isOn && item.registrations == 1)
        launch.setOn(false)
        #expect(!launch.isOn && item.removals == 1)

        item.failure = Refused()
        launch.setOn(true)
        #expect(!launch.isOn)
        #expect(launch.error?.contains("Refused.") == true)
    }
}

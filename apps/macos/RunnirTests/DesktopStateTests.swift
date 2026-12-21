import Foundation
import AppKit
import Testing
@testable import Runnir

@MainActor
struct YAMLHighlightingTests {
    @Test func highlightingMaximumSizeScalarIsBounded() {
        let source = "value: " + String(repeating: "a", count: 512 * 1024 - 7)
        let start = Date()
        let styled = YAMLSyntaxHighlighting.highlight(source)
        #expect(Date().timeIntervalSince(start) < 2)
        #expect(String(styled.characters) == source)
        #expect(styled.runs.contains { $0.foregroundColor == RunnirTheme.syntaxKey })
    }

    @Test func anchoredHighlightingPreservesTokensAfterPlainText() {
        let source = "value: plain # comment"
        let styled = YAMLSyntaxHighlighting.highlight(source)
        #expect(String(styled.characters) == source)
        #expect(styled.runs.contains { $0.foregroundColor == RunnirTheme.mutedForeground })
        let numeric = YAMLSyntaxHighlighting.highlight("timeout: 30")
        #expect(numeric.runs.contains { $0.foregroundColor == RunnirTheme.syntaxLiteral })
    }

    @Test func highlightsTokensWithoutChangingSourceOrConfusingQuotedComments() {
        let source = "  name: \"CI # not a comment\" # comment"
        let styled = YAMLSyntaxHighlighting.highlight(source)
        #expect(String(styled.characters) == source)
        #expect(styled.runs.contains { $0.foregroundColor == RunnirTheme.syntaxKey })
        #expect(styled.runs.contains { $0.foregroundColor == RunnirTheme.syntaxString })
        #expect(styled.runs.contains { $0.foregroundColor == RunnirTheme.mutedForeground })
        let literal = YAMLSyntaxHighlighting.highlight("enabled: true\n")
        #expect(literal.runs.contains { $0.foregroundColor == RunnirTheme.syntaxLiteral })
        #expect(String(YAMLSyntaxHighlighting.highlight("title: 'Привет 👋'").characters) == "title: 'Привет 👋'")
    }

}

@MainActor
struct ThemeTokenTests {
    @Test func everyTokenResolvesForBothAppearances() throws {
        for name in [NSAppearance.Name.aqua, .darkAqua] {
            let appearance = try #require(NSAppearance(named: name))
            for token in RunnirColorToken.allCases {
                let expected = (name == .darkAqua ? token.palette.dark : token.palette.light).nsColor
                #expect(token.resolved(for: appearance) == expected)
            }
        }
    }

    @Test func keepsPenPaletteAndUsesDistinctButtonForegrounds() {
        #expect(RunnirColorToken.background.palette.dark.rawValue == 0x181B20)
        #expect(RunnirColorToken.primary.palette.dark.rawValue == 0x7C9CFF)
        #expect(RunnirColorToken.primaryForeground.palette.light == .white)
        #expect(RunnirColorToken.primaryForeground.palette.dark == .neutral950)
    }

    @Test func bodyButtonsAndStatusTokensHaveReadableContrast() {
        for dark in [false, true] {
            func value(_ token: RunnirColorToken) -> RunnirPalette {
                dark ? token.palette.dark : token.palette.light
            }
            for token in [RunnirColorToken.foreground, .secondaryForeground, .success, .warning, .destructive, .info] {
                #expect(contrast(value(token), value(.background)) >= 4.5)
            }
            #expect(contrast(value(.primaryForeground), value(.primary)) >= 4.5)
            // A primary button is the accent at 20% (32% under the pointer)
            // over the window, as on runnir.com.
            for alpha in [0.2, 0.32] {
                let fill = blend(value(.primary), over: value(.background), alpha: alpha)
                #expect(contrast(value(.primaryButtonText), fill) >= 4.5, "primary button text at \(alpha), dark: \(dark)")
            }
            #expect(contrast(value(.secondaryContent), value(.secondary)) >= 4.5)
        }
    }

    @Test func pullRequestColorsReadInLightAndDark() {
        for dark in [false, true] {
            func pick(_ pair: (light: UInt32, dark: UInt32)) -> UInt32 { dark ? pair.dark : pair.light }
            func token(_ token: RunnirColorToken) -> UInt32 { (dark ? token.palette.dark : token.palette.light).rawValue }
            // Chip text on its tint.
            #expect(contrast(pick(PullRequestColors.runningValues), pick(PullRequestColors.runningSoftValues)) >= 4.5, "dark: \(dark)")
            #expect(contrast(token(.success), pick(PullRequestColors.passedSoftValues)) >= 4.5, "dark: \(dark)")
            #expect(contrast(token(.destructive), pick(PullRequestColors.failedSoftValues)) >= 4.5, "dark: \(dark)")
            // Icons on the popup's background.
            #expect(contrast(pick(PullRequestColors.runningValues), token(.background)) >= 3, "dark: \(dark)")
            #expect(contrast(pick(PullRequestColors.mergedValues), token(.background)) >= 3, "dark: \(dark)")
        }
    }

    private func blend(_ top: RunnirPalette, over bottom: RunnirPalette, alpha: Double) -> UInt32 {
        [16, 8, 0].reduce(UInt32(0)) { color, shift in
            let a = Double((top.rawValue >> shift) & 255), b = Double((bottom.rawValue >> shift) & 255)
            return color | (UInt32((a * alpha + b * (1 - alpha)).rounded()) << shift)
        }
    }

    private func contrast(_ first: RunnirPalette, _ second: UInt32) -> Double {
        contrast(first.rawValue, second)
    }

    private func contrast(_ first: RunnirPalette, _ second: RunnirPalette) -> Double {
        contrast(first.rawValue, second.rawValue)
    }

    private func contrast(_ first: UInt32, _ second: UInt32) -> Double {
        func luminance(_ color: UInt32) -> Double {
            let channels = [16, 8, 0].map { shift -> Double in
                let value = Double((color >> shift) & 255) / 255
                return value <= 0.04045 ? value / 12.92 : pow((value + 0.055) / 1.055, 2.4)
            }
            return channels[0] * 0.2126 + channels[1] * 0.7152 + channels[2] * 0.0722
        }
        let a = luminance(first), b = luminance(second)
        return (max(a, b) + 0.05) / (min(a, b) + 0.05)
    }
}

struct DesktopStateTests {
    @Test func sidebarMatchesPenWithoutRemovingLegacyDestinations() {
        #expect(AppSection.sidebarSections == [.dashboard, .workflows, .runs, .deployments, .secrets, .workspace])
        #expect(AppSection.dashboard.title == "Overview")
        #expect(AppSection.secrets.title == "Secrets and Variables")
        #expect(AppSection.allCases.contains(.repositories))
        #expect(AppSection.allCases.contains(.artifacts))
    }

    @Test func aWindowSavedOnARetiredSectionOpensOnOverview() {
        #expect(AppSection.repositories.restored == .dashboard)
        #expect(AppSection.artifacts.restored == .dashboard)
        for section in AppSection.allCases where !AppSection.retired.contains(section) {
            #expect(section.restored == section)
        }
    }

    @Test func manualClosePersistsWithoutResurrectingOnReload() throws {
        let directory = temporaryFolder()
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = FileDesktopStateStore(directory: directory)
        let workspace = WorkspaceRecord(id: UUID(), path: "/test/repo", name: "repo", bookmark: Data(), lastOpenedAt: Date())
        let first = WorkspaceWindowRecord(id: UUID(), workspaceID: workspace.id)
        let second = WorkspaceWindowRecord(id: UUID(), workspaceID: workspace.id, section: .workspace)
        var state = DesktopSnapshot(workspaces: [workspace], windows: [first, second])
        try store.save(state)
        state.closeWindow(first.id)
        try store.save(state)
        let reloaded = try store.load()
        #expect(reloaded.windows == [second])
        #expect(reloaded.workspaces == [workspace])
        state.closeWindow(second.id)
        try store.save(state)
        #expect(try store.load().windows.isEmpty)
        #expect(try store.load().workspaces.count == 1)
    }

    @Test func reassociationDoesNotChangeOtherWindow() throws {
        let a = WorkspaceRecord(id: UUID(), path: "/a", name: "a", bookmark: Data(), lastOpenedAt: Date())
        let b = WorkspaceRecord(id: UUID(), path: "/b", name: "b", bookmark: Data(), lastOpenedAt: Date())
        let first = WorkspaceWindowRecord(id: UUID(), workspaceID: a.id, section: .workspace)
        let second = WorkspaceWindowRecord(id: UUID(), workspaceID: a.id, section: .runs)
        var state = DesktopSnapshot(workspaces: [a, b], windows: [first, second])
        state.associate(windowID: first.id, workspaceID: b.id)
        #expect(state.windows[0].id == first.id)
        #expect(state.windows[0].workspaceID == b.id)
        #expect(state.windows[0].section == .dashboard)
        #expect(state.windows[1] == second)
        try state.validate()
    }

    @Test func invalidUpdateDoesNotReplaceCommittedState() throws {
        let directory = temporaryFolder()
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = FileDesktopStateStore(directory: directory)
        try store.save(DesktopSnapshot())
        let invalid = DesktopSnapshot(windows: [WorkspaceWindowRecord(id: UUID(), workspaceID: UUID())])
        #expect(throws: (any Error).self) { try store.save(invalid) }
        #expect(try store.load() == DesktopSnapshot())
    }

    @Test func unknownSchemaAndCorruptStateAreNotSilentlyReset() throws {
        let directory = temporaryFolder()
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = FileDesktopStateStore(directory: directory)
        var invalid = DesktopSnapshot()
        invalid.version = 99
        #expect(throws: (any Error).self) { try store.save(invalid) }
        try store.save(DesktopSnapshot())
        let corrupt = Data("not json".utf8)
        try corrupt.write(to: store.stateURL)
        #expect(throws: (any Error).self) { try store.load() }
        #expect(try Data(contentsOf: store.stateURL) == corrupt)
    }

    @Test func detectsDuplicateIdentitiesAndInvalidGeometry() {
        let workspace = WorkspaceRecord(id: UUID(), path: "/a", name: "a", bookmark: Data(), lastOpenedAt: Date())
        #expect(throws: (any Error).self) { try DesktopSnapshot(workspaces: [workspace, workspace]).validate() }
        let window = WorkspaceWindowRecord(id: UUID(), workspaceID: workspace.id,
            frame: WindowGeometry(x: 0, y: 0, width: -1, height: 800))
        #expect(throws: (any Error).self) { try DesktopSnapshot(workspaces: [workspace], windows: [window]).validate() }
    }
}

struct SessionRecoveryTests {
    private func makeStore() -> (FileDesktopStateStore, URL) {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        return (FileDesktopStateStore(directory: directory), directory)
    }

    private func unreadableCopies(in directory: URL) -> [URL] {
        ((try? FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)) ?? [])
            .filter { $0.lastPathComponent.hasPrefix("desktop-state-unreadable-") }
    }

    private func snapshotWithWindows() -> DesktopSnapshot {
        let workspace = WorkspaceRecord(id: UUID(), path: "/test/repo", name: "repo", bookmark: Data([1, 2]), lastOpenedAt: Date())
        return DesktopSnapshot(workspaces: [workspace],
                               windows: [WorkspaceWindowRecord(id: UUID(), workspaceID: workspace.id, section: .runs)])
    }

    @Test func aSaveWritesTheSameSnapshotToTheBackup() throws {
        let (store, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        try store.save(snapshotWithWindows())
        #expect(try Data(contentsOf: store.backupURL) == Data(contentsOf: store.stateURL))
    }

    @Test func anUnreadableSessionRecoversItsWorkspacesWithoutWindows() throws {
        let (store, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        let saved = snapshotWithWindows()
        try store.save(saved)
        let corrupt = Data("not json".utf8)
        try corrupt.write(to: store.stateURL)

        let launch = try store.loadForLaunch()
        #expect(launch.restoredFromBackup)
        #expect(launch.snapshot.workspaces == saved.workspaces)
        #expect(launch.snapshot.windows.isEmpty)
        let kept = unreadableCopies(in: directory)
        #expect(kept.count == 1)
        #expect(try kept.first.map { try Data(contentsOf: $0) } == corrupt)
        #expect(try store.load() == launch.snapshot)
        #expect(try Data(contentsOf: store.backupURL) == Data(contentsOf: store.stateURL))
    }

    @Test func aSessionThatFailsValidationRecoversTheSameWay() throws {
        let (store, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        let saved = snapshotWithWindows()
        try store.save(saved)
        let duplicated = DesktopSnapshot(workspaces: saved.workspaces + saved.workspaces)
        try JSONEncoder().encode(duplicated).write(to: store.stateURL)

        let launch = try store.loadForLaunch()
        #expect(launch.restoredFromBackup)
        #expect(launch.snapshot == DesktopSnapshot(workspaces: saved.workspaces))
        #expect(unreadableCopies(in: directory).count == 1)
    }

    @Test func aMissingSessionStartsEmptyAndLeavesTheBackup() throws {
        let (store, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        try store.save(snapshotWithWindows())
        let backup = try Data(contentsOf: store.backupURL)
        try FileManager.default.removeItem(at: store.stateURL)

        let launch = try store.loadForLaunch()
        #expect(!launch.restoredFromBackup)
        #expect(launch.snapshot == DesktopSnapshot())
        #expect(try Data(contentsOf: store.backupURL) == backup)
    }

    @Test func twoUnreadableFilesChangeNothing() throws {
        let (store, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        try store.save(snapshotWithWindows())
        let corrupt = Data("not json".utf8)
        let corruptBackup = Data("{\"version\":1".utf8)
        try corrupt.write(to: store.stateURL)
        try corruptBackup.write(to: store.backupURL)

        #expect(throws: (any Error).self) { try store.loadForLaunch() }
        #expect(try Data(contentsOf: store.stateURL) == corrupt)
        #expect(try Data(contentsOf: store.backupURL) == corruptBackup)
        #expect(unreadableCopies(in: directory).isEmpty)
    }

    @Test func anUnreadableSessionWithoutABackupStaysBlocked() throws {
        let (store, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let corrupt = Data("not json".utf8)
        try corrupt.write(to: store.stateURL)

        #expect(throws: (any Error).self) { try store.loadForLaunch() }
        #expect(try Data(contentsOf: store.stateURL) == corrupt)
        #expect(!FileManager.default.fileExists(atPath: store.backupURL.path))
    }

    /// The files a save leaves when the process stops at each step of
    /// `AtomicFile.write`, for the main file and then the backup: nothing
    /// renamed yet (a temporary file, maybe cut short), the main file
    /// renamed, the backup's temporary file, both renamed; and a power loss
    /// that tore a renamed file the disk had not written.
    private enum Crash: CaseIterable {
        case beforeMainRename, afterMainRename, beforeBackupRename, afterBackupRename, tornMain, tornMainAndBackup
    }

    private func bytes(of snapshot: DesktopSnapshot) throws -> Data {
        let (scratch, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        try scratch.save(snapshot)
        return try Data(contentsOf: scratch.stateURL)
    }

    private func leave(_ crash: Crash, new: Data, in store: FileDesktopStateStore) throws {
        let half = new.prefix(new.count / 2)
        func temporary(for url: URL) -> URL {
            store.directory.appendingPathComponent(".\(url.lastPathComponent)-\(UUID().uuidString).tmp")
        }
        switch crash {
        case .beforeMainRename:
            try half.write(to: temporary(for: store.stateURL))
        case .afterMainRename:
            try new.write(to: store.stateURL)
        case .beforeBackupRename:
            try new.write(to: store.stateURL)
            try half.write(to: temporary(for: store.backupURL))
        case .afterBackupRename:
            try new.write(to: store.stateURL)
            try new.write(to: store.backupURL)
        case .tornMain:
            try half.write(to: store.stateURL)
        case .tornMainAndBackup:
            try half.write(to: store.stateURL)
            try Data().write(to: store.backupURL)
        }
    }

    @Test func aCrashAtAnyStepOfAManualCloseNeverBringsTheWindowBack() throws {
        var before = snapshotWithWindows()
        let other = WorkspaceWindowRecord(id: UUID(), workspaceID: before.workspaces[0].id, section: .workspace)
        before.windows.append(other)
        var after = before
        let closed = before.windows[0].id
        after.closeWindow(closed)
        let new = try bytes(of: after)

        for crash in Crash.allCases {
            let (store, directory) = makeStore()
            defer { try? FileManager.default.removeItem(at: directory) }
            try store.save(before)
            try leave(crash, new: new, in: store)

            let launch = try? store.loadForLaunch()
            switch crash {
            case .beforeMainRename:
                // The close was not committed, so its window was still open.
                #expect(launch?.snapshot == before, "\(crash)")
            case .afterMainRename, .beforeBackupRename, .afterBackupRename:
                #expect(launch?.snapshot == after, "\(crash)")
            case .tornMain:
                #expect(launch?.restoredFromBackup == true, "\(crash)")
                #expect(launch?.snapshot.windows.isEmpty == true, "\(crash)")
            case .tornMainAndBackup:
                #expect(launch == nil, "\(crash): both unreadable stays blocked")
            }
            #expect(launch?.snapshot.windows.contains { $0.id == closed } != true || crash == .beforeMainRename, "\(crash)")
            #expect(launch?.snapshot.workspaces ?? before.workspaces == before.workspaces, "\(crash)")
            // Nothing a crash left behind stays once the launch is done.
            if launch != nil {
                let leftovers = try FileManager.default.contentsOfDirectory(atPath: directory.path).filter { $0.hasSuffix(".tmp") }
                #expect(leftovers.isEmpty, "\(crash): \(leftovers)")
            }
        }
    }

    @Test func aWindowClosedBeforeTheDamageNeverComesBack() throws {
        let (store, directory) = makeStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        var state = snapshotWithWindows()
        let kept = WorkspaceWindowRecord(id: UUID(), workspaceID: state.workspaces[0].id)
        state.windows.append(kept)
        try store.save(state)
        state.closeWindow(state.windows[0].id)
        try store.save(state)
        try Data("not json".utf8).write(to: store.stateURL)

        let launch = try store.loadForLaunch()
        #expect(launch.snapshot.windows.isEmpty)
        #expect(try store.load().windows.isEmpty)
    }
}

@MainActor
struct DesktopCoordinatorTests {
    @Test func anUnreadableSessionOpensWithItsWorkspacesAndSaysSo() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        try Data("not json".utf8).write(to: fixture.store.stateURL)
        let coordinator = DesktopCoordinator(store: fixture.store)
        await coordinator.loadSession()
        #expect(!coordinator.persistenceBlocked)
        #expect(coordinator.snapshot.workspaces == [fixture.original])
        #expect(coordinator.snapshot.windows.isEmpty)
        #expect(coordinator.message == DesktopCoordinator.restoredFromBackupMessage)
    }

    @Test func twoUnreadableFilesKeepTheSessionBlocked() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        try Data("not json".utf8).write(to: fixture.store.stateURL)
        try Data("not json".utf8).write(to: fixture.store.backupURL)
        let coordinator = DesktopCoordinator(store: fixture.store)
        await coordinator.loadSession()
        #expect(coordinator.persistenceBlocked)
        #expect(coordinator.snapshot.workspaces.isEmpty)
    }

    @Test func quittingBeforeLoadDoesNotOverwritePersistedSession() throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let coordinator = DesktopCoordinator(store: fixture.store)
        #expect(coordinator.isLoading)
        #expect(coordinator.prepareToQuit())
        #expect(try fixture.store.load().workspaces == [fixture.original])
    }

    @Test func quittingDuringLoadDoesNotSaveOrRestoreLateResult() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let delayed = ControlledDesktopStore(backing: fixture.store, delayLoad: true)
        defer { delayed.releaseLoad.signal() }
        let coordinator = DesktopCoordinator(store: delayed)
        let loading = Task { await coordinator.loadSession() }
        let started = await Task.detached { delayed.waitUntilLoadStarted() }.value
        #expect(started)
        #expect(coordinator.prepareToQuit())
        delayed.releaseLoad.signal()
        await loading.value
        #expect(coordinator.snapshot.workspaces.isEmpty)
        #expect(try fixture.store.load().workspaces == [fixture.original])
    }

    @Test func loadedSessionSurvivesNormalQuitAndBlocksEarlyMutations() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let coordinator = DesktopCoordinator(store: fixture.store)
        #expect(throws: (any Error).self) { try coordinator.relinkWorkspace(fixture.relocated) }
        await coordinator.loadSession()
        #expect(!coordinator.isLoading)
        #expect(coordinator.prepareToQuit())
        #expect(try fixture.store.load().workspaces == [fixture.original])
    }

    /// L01, L03: after the splash, saved windows open and the Manager does
    /// not; with none saved the Manager opens. The splash is gone either way.
    @Test func startupRoutesToSavedWindowsOrToTheManager() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let saved = WorkspaceWindowRecord(id: UUID(), workspaceID: fixture.original.id)
        try fixture.store.save(DesktopSnapshot(workspaces: [fixture.original], windows: [saved]))
        let factory = TestWindowFactory()
        let withWindows = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        withWindows.start()
        #expect(withWindows.splashWindow != nil)
        #expect(await eventually { !withWindows.isLoading && withWindows.splashWindow == nil })
        #expect(factory.windows.map(\.record.id) == [saved.id])
        #expect(withWindows.managerWindow == nil)

        try fixture.store.save(DesktopSnapshot(workspaces: [fixture.original]))
        let empty = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        empty.start()
        #expect(await eventually { !empty.isLoading && empty.splashWindow == nil })
        let manager = try #require(empty.managerWindow)
        #expect(manager.isVisible)
        manager.close()
    }

    /// L04: Dock clicks with no window open one Workspace Manager, however
    /// many; with a window on screen, or while Runnir loads, nothing opens.
    @Test func dockClicksWithoutWindowsOpenOneManager() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let coordinator = DesktopCoordinator(store: fixture.store)
        coordinator.handleReopen(hasVisibleWindows: false)
        #expect(coordinator.managerWindow == nil, "nothing opens before the session is loaded")
        await coordinator.loadSession()
        coordinator.handleReopen(hasVisibleWindows: true)
        #expect(coordinator.managerWindow == nil)

        coordinator.handleReopen(hasVisibleWindows: false)
        let manager = try #require(coordinator.managerWindow)
        #expect(manager.isVisible)
        manager.close()
        #expect(!manager.isVisible)
        coordinator.handleReopen(hasVisibleWindows: false)
        coordinator.handleReopen(hasVisibleWindows: false)
        #expect(coordinator.managerWindow === manager, "the same Manager comes forward")
        #expect(manager.isVisible)
        manager.close()
    }

    /// AppKit's own flag counts the menu bar item's window, so a Dock click
    /// looks only at windows that can be main and are on screen.
    @Test func onlyAWindowOnScreenThatCanBeMainCounts() {
        func window(_ style: NSWindow.StyleMask) -> NSWindow {
            let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 200, height: 120), styleMask: style, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            return window
        }
        let titled = window([.titled, .closable, .miniaturizable])
        let borderless = window([.borderless])
        defer { titled.close(); borderless.close() }
        #expect(!DesktopCoordinator.hasWindowOnScreen([titled, borderless]), "nothing is on screen yet")
        borderless.orderFront(nil)
        #expect(!DesktopCoordinator.hasWindowOnScreen([titled, borderless]), "a window that cannot be main does not count")
        titled.orderFront(nil)
        #expect(DesktopCoordinator.hasWindowOnScreen([titled, borderless]))
    }

    /// L09: a Dock click brings back the workspace window minimized last,
    /// then the one before it; only with none left does the Manager open.
    @Test func aDockClickBringsBackTheWindowMinimizedLast() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        coordinator.openRegistered(fixture.original)
        #expect(factory.windows.count == 2)
        let first = factory.windows[0], second = factory.windows[1]
        for window in [second, first] {
            window.minimized = true
            coordinator.didMinimize(window.record.id)
        }

        coordinator.handleReopen(hasVisibleWindows: false)
        #expect(!first.minimized && second.minimized)
        coordinator.handleReopen(hasVisibleWindows: false)
        #expect(!second.minimized)
        #expect(coordinator.managerWindow == nil)

        // A window closed while minimized is not brought back.
        second.minimized = true
        coordinator.didMinimize(second.record.id)
        coordinator.didClose(second.record.id)
        coordinator.handleReopen(hasVisibleWindows: false)
        let manager = try #require(coordinator.managerWindow)
        #expect(second.restores == 1)
        manager.close()
    }

    @Test func switchingAWindowAwayFromARunningWorkspaceAsksFirst() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let other = WorkspaceRecord(id: UUID(), path: fixture.relocated.path, name: "other", bookmark: Data(), lastOpenedAt: Date())
        try fixture.store.save(DesktopSnapshot(workspaces: [fixture.original, other]))
        let provider = FakeProvider()
        let plan = CoreLocalRunPlan.oneLane(".github/workflows/probe.yml", jobs: [CoreLocalRunJob(id: "probe", support: .supported, selected: true)])
        provider.core.preparedLocalRun = CorePreparedLocalRun(readiness: FakeCore.readyTools, plan: plan, confirmationID: "local_1", expiresAt: Date())
        provider.core.localOutputs = [CoreLocalRunOutput(
            executionID: "exec_1", repositoryID: "repo", state: .running, phase: .running, lines: [], discarded: false,
            lastSequence: 0, jobs: [], plan: plan, startedAt: Date(), finishedAt: nil, exitCode: nil, message: nil, cleanupProblem: nil)]
        let hub = CoreHub(provider: provider)
        hub.startMonitoring()
        provider.ready()
        _ = await eventually { hub.status == .ready(version: "fake") }

        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, core: hub, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        let window = try #require(factory.windows.first)
        _ = await eventually { hub.session(for: fixture.original.id)?.phase == .ready }
        let review = LocalRunReviewModel(workspaceID: fixture.original.id, hub: hub)
        await review.prepare()
        review.trusted = true
        let run = try #require(await review.run())

        var asked: [LocalRunStopPrompt.Action] = []
        coordinator.confirmStoppingLocalRuns = { _, prompt, _ in asked.append(prompt.action); return false }
        coordinator.openRegistered(other, reuseWindowID: window.record.id)
        _ = await eventually { !asked.isEmpty }
        #expect(asked == [.switchWorkspace])
        #expect(window.record.workspaceID == fixture.original.id)
        #expect(hub.session(for: fixture.original.id)?.localRun === run)
        #expect(factory.grants.count == 2 && factory.grants[1].stopped, "the other workspace's folder access is released")
        #expect(coordinator.snapshot.windows.first?.workspaceID == fixture.original.id)
        run.stopFollowing()
    }

    @Test func removingARegistrationDeletesItsSavedData() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let (hub, provider) = await makeReadyHub()
        let coordinator = DesktopCoordinator(store: fixture.store, core: hub)
        await coordinator.loadSession()
        coordinator.removeRegistration(fixture.original)
        #expect(coordinator.snapshot.workspaces.isEmpty)
        #expect(await eventually { provider.core.deletedData == [fixture.original.id] })
    }

    @Test func aWindowWhoseMonitorIsGoneOpensOnTheFirstScreen() {
        let main = NSRect(x: 0, y: 0, width: 1440, height: 875)
        let external = NSRect(x: 1440, y: 0, width: 2560, height: 1415)
        let saved = WindowGeometry(x: 2000, y: 300, width: 1600, height: 900)
        // Both monitors: it stays where it was.
        #expect(WorkspaceWindowController.restoredFrame(saved, screens: [main, external]) == NSRect(x: 2000, y: 300, width: 1600, height: 900))
        // The external one unplugged: on the main screen, no larger than it.
        let moved = WorkspaceWindowController.restoredFrame(saved, screens: [main])
        #expect(main.contains(moved))
        #expect(moved.size == NSSize(width: 1440, height: 875))
    }

    @Test func aRestoredWindowPicksTheScreenItOverlapsMostAndKeepsItsMinimumSize() {
        let left = NSRect(x: -1920, y: 0, width: 1920, height: 1055)
        let main = NSRect(x: 0, y: 0, width: 1440, height: 875)
        let mostlyLeft = WindowGeometry(x: -1500, y: 100, width: 1200, height: 700)
        #expect(WorkspaceWindowController.restoredFrame(mostlyLeft, screens: [main, left]) == NSRect(x: -1500, y: 100, width: 1200, height: 700))
        let tiny = WindowGeometry(x: 1300, y: 800, width: 200, height: 150)
        let grown = WorkspaceWindowController.restoredFrame(tiny, screens: [main])
        #expect(grown.size == NSSize(width: 980, height: 640))
        #expect(main.contains(grown))
        #expect(WorkspaceWindowController.restoredFrame(tiny, screens: []).width == 980)
    }

    @Test func aNewWindowOpensDownAndRightOfTheOneInFront() {
        let screen = NSRect(x: 0, y: 0, width: 2560, height: 1415)
        let size = NSSize(width: 1280, height: 800)
        let front = NSRect(x: 600, y: 400, width: 1280, height: 800)
        #expect(DesktopCoordinator.cascadedFrame(size: size, after: front, in: screen) == NSRect(x: 626, y: 374, width: 1280, height: 800))
        // At the bottom right edge it starts again at the screen's top left.
        let corner = NSRect(x: 1270, y: 10, width: 1280, height: 800)
        #expect(DesktopCoordinator.cascadedFrame(size: size, after: corner, in: screen) == NSRect(x: 26, y: 589, width: 1280, height: 800))
    }

    @Test func removingARegistrationForgetsItsLocalRunValues() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let workspaceID = fixture.original.id
        let values = InMemoryLocalRunValueStore(values: [workspaceID: [LocalRunValueKey(kind: .secret, name: "A"): "x"]])
        let coordinator = DesktopCoordinator(store: fixture.store, localRunValues: values)
        await coordinator.loadSession()
        coordinator.removeRegistration(fixture.original)
        #expect(await eventuallyAsync { (try? await values.keys(workspaceID: workspaceID))?.isEmpty == true })
    }

    @Test func closingAWindowWithUnsavedEditsAsksFirst() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        let window = try #require(factory.windows.first)
        window.unsaved = "ci.yml"
        var asked: [[String]] = []
        var answer = UnsavedChoice.cancel
        coordinator.confirmUnsavedChanges = { _, files, _ in asked.append(files); return answer }

        #expect(!(await coordinator.confirmLeaving(window.record.id, action: .closeWindow)))
        #expect(coordinator.snapshot.windows.count == 1)

        answer = .save
        #expect(await coordinator.confirmLeaving(window.record.id, action: .closeWindow), "the window closes once the file is saved")
        #expect(window.saveCalls == 1)

        // Closing waits for the answer, then closes with it.
        window.unsaved = "ci.yml"
        answer = .discard
        #expect(!coordinator.shouldClose(window.record.id))
        _ = await eventually { asked.count == 3 }
        #expect(coordinator.snapshot.windows.count == 1)
        #expect(coordinator.shouldClose(window.record.id), "the answer lets it close without asking again")
        #expect(coordinator.snapshot.windows.isEmpty)
        #expect(asked == [["ci.yml"], ["ci.yml"], ["ci.yml"]])
    }

    /// A window stays while its question is open; one that closes anyway
    /// answers Cancel, so a quit waiting for it never hangs.
    @Test func aQuestionInAWindowThatClosesIsCancelled() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        let id = try #require(factory.windows.first).record.id
        let question = DialogAsker.Question(title: "Quit?", message: "", choices: [DialogChoice(title: "Cancel"), DialogChoice(title: "Quit")], cancel: 0)
        let answer = Task { await coordinator.ask(question, in: id) }
        #expect(await eventually { coordinator.asker(for: id).question != nil })
        #expect(!coordinator.shouldClose(id), "the window stays while it asks")
        coordinator.didClose(id)
        #expect(await answer.value == 0)
    }

    @Test func aSearchResultOpensItsWorkspaceAndGoesThere() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        let workspaceID = fixture.original.id

        // Not open yet: opened, then taken to the result.
        coordinator.open(.workflow(path: ".github/workflows/ci.yml"), workspaceID: workspaceID, from: UUID())
        let window = try #require(factory.windows.first)
        #expect(window.destinations == [.workflow(path: ".github/workflows/ci.yml")])

        // Open: the same window, no second one.
        coordinator.open(.run(id: 7, number: 12), workspaceID: workspaceID, from: window.record.id)
        #expect(factory.windows.count == 1 && window.destinations.last == .run(id: 7, number: 12))

        // Settings open over the window and a pull request is no window's business.
        coordinator.open(.setting(.storage, item: "clear-cache"), workspaceID: nil, from: window.record.id)
        #expect(coordinator.settings == SettingsPresentation(windowID: window.record.id, section: .storage, item: "clear-cache"))
        coordinator.open(.pullRequest(nil), workspaceID: workspaceID, from: window.record.id)
        #expect(window.destinations.count == 2)

        // A workspace that is not registered leads nowhere.
        coordinator.open(.localRuns, workspaceID: UUID(), from: window.record.id)
        #expect(window.destinations.count == 2 && factory.windows.count == 1)
    }

    @Test func quittingWithUnsavedEditsAsksOnceForAllWindows() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        coordinator.openRegistered(fixture.original)
        var asked: [[String]] = []
        coordinator.confirmUnsavedChanges = { _, files, _ in asked.append(files); return .save }
        #expect(await coordinator.unsavedEditsQuitDecision() == .proceed)
        #expect(asked.isEmpty)
        #expect(!coordinator.quitAsks)

        factory.windows[0].unsaved = "ci.yml"
        factory.windows[1].unsaved = "release.yml"
        #expect(coordinator.quitAsks)
        #expect(await coordinator.unsavedEditsQuitDecision() == .saveFirst)
        #expect(asked == [["ci.yml", "release.yml"]])
        factory.windows[1].saveSucceeds = false
        #expect(await coordinator.saveAllUnsavedWorkflows() == false)
        #expect(factory.windows[0].saveCalls == 1 && factory.windows[1].saveCalls == 1)

        coordinator.confirmUnsavedChanges = { _, _, _ in .discard }
        #expect(await coordinator.unsavedEditsQuitDecision() == .proceed)
        coordinator.confirmUnsavedChanges = { _, _, _ in .cancel }
        #expect(await coordinator.unsavedEditsQuitDecision() == .cancel)
        #expect(!(await coordinator.confirmQuitting()), "Cancel keeps Runnir open")
    }

    @Test func switchingAWindowWithUnsavedEditsAsksFirst() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let other = WorkspaceRecord(id: UUID(), path: fixture.relocated.path, name: "other", bookmark: Data(), lastOpenedAt: Date())
        try fixture.store.save(DesktopSnapshot(workspaces: [fixture.original, other]))
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        let window = try #require(factory.windows.first)
        window.unsaved = "ci.yml"
        var asked = 0
        coordinator.confirmUnsavedChanges = { _, _, _ in asked += 1; return .cancel }
        coordinator.openRegistered(other, reuseWindowID: window.record.id)
        _ = await eventually { asked == 1 }
        #expect(window.record.workspaceID == fixture.original.id)
        #expect(factory.grants.last?.stopped == true)

        coordinator.confirmUnsavedChanges = { _, _, _ in .save }
        coordinator.openRegistered(other, reuseWindowID: window.record.id)
        _ = await eventually { window.record.workspaceID == other.id }
        #expect(window.saveCalls == 1)
        #expect(window.record.workspaceID == other.id)
    }

    @Test func theWindowLimitSaysSoInsteadOfBlamingTheFolder() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let full = (0..<DesktopSnapshot.maxWindows).map { _ in WorkspaceWindowRecord(id: UUID(), workspaceID: fixture.original.id) }
        try fixture.store.save(DesktopSnapshot(workspaces: [fixture.original], windows: full))
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        var revealed = 0
        coordinator.revealNotice = { _ in revealed += 1 }
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        #expect(coordinator.message == DesktopCoordinator.tooManyWindowsMessage)
        #expect(revealed == 1, "the Manager comes forward, so the message is seen from any window")
        #expect(factory.windows.isEmpty && factory.calls == 0, "no window and no folder access is attempted")
        #expect(try fixture.store.load().windows.count == DesktopSnapshot.maxWindows)
    }

    @Test func aFolderWithoutAccessNamesTheWorkspaceAndOffersLocate() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        factory.failGrantOnCall = 1
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow, codeReplacedOnDisk: { false })
        var revealed = 0
        coordinator.revealNotice = { _ in revealed += 1 }
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        #expect(factory.windows.isEmpty)
        #expect(revealed == 1, "switching from another workspace's window shows the Manager with the message")
        let notice = try #require(coordinator.notice)
        #expect(notice.locate == fixture.original.id)
        #expect(notice.text.contains("fixture"), "the message names the workspace")
        #expect(notice.text.contains(WorkspaceSwitcher.abbreviate(fixture.original.path)), "and its folder")

        coordinator.message = "Window positions could not be saved."
        #expect(coordinator.notice?.locate == nil, "another message drops the Locate button")
    }

    /// A folder `register` accepts: the fixture's unregistered folder with a `.git` marker.
    private func gitFolder(_ fixture: CoordinatorFixture, path: String? = nil) throws -> URL {
        let folder = URL(fileURLWithPath: path ?? fixture.relocated.path, isDirectory: true)
        try FileManager.default.createDirectory(at: folder.appendingPathComponent(".git"), withIntermediateDirectories: true)
        return folder
    }

    @Test func aNewWorkspaceTakesTheIdTheFolderIndexHas() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let folder = try gitFolder(fixture)
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow,
                                             makeBookmark: { _ in Data() }, codeReplacedOnDisk: { false })
        await coordinator.loadSession()
        let indexed = UUID()
        coordinator.register(selected: folder, indexedID: indexed)
        let registered = try fixture.store.load().workspaces.filter { $0.id != fixture.original.id }
        #expect(registered.map(\.id) == [indexed], "the workspace the CLI used first keeps its id, and with it its database")
    }

    @Test func aRegisteredFolderKeepsItsIdWhateverTheIndexSays() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let folder = try gitFolder(fixture)
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow,
                                             makeBookmark: { _ in Data() }, codeReplacedOnDisk: { false })
        await coordinator.loadSession()
        coordinator.register(selected: folder)
        let first = try #require(try fixture.store.load().workspaces.first { $0.id != fixture.original.id })
        coordinator.register(selected: folder, indexedID: UUID())
        let after = try fixture.store.load().workspaces.filter { $0.id != fixture.original.id }
        #expect(after.map(\.id) == [first.id])
    }

    @Test func importWhenRunnirWasReplacedOnDiskSaysSoAndOffersQuitAndReopen() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let folder = try gitFolder(fixture)
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow,
                                             makeBookmark: { _ in throw CocoaError(.fileReadNoPermission) },
                                             codeReplacedOnDisk: { true })
        var revealed = 0
        coordinator.revealNotice = { _ in revealed += 1 }
        await coordinator.loadSession()
        coordinator.register(selected: folder)
        #expect(coordinator.notice == DesktopCoordinator.Notice(text: DesktopCoordinator.replacedOnDiskMessage, reopens: true))
        #expect(revealed == 1, "the Manager comes forward, so Locate in a workspace window shows the message too")
        #expect(factory.windows.isEmpty)
        #expect(try fixture.store.load().workspaces == [fixture.original], "nothing is registered")
    }

    @Test func aRefusedBookmarkIsToldApartFromAFolderWithoutAccess() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let folder = try gitFolder(fixture)
        let refusal = CocoaError(.fileReadNoPermission)
        let coordinator = DesktopCoordinator(store: fixture.store, makeBookmark: { _ in throw refusal },
                                             codeReplacedOnDisk: { false })
        var revealed = 0
        coordinator.revealNotice = { _ in revealed += 1 }
        await coordinator.loadSession()
        coordinator.register(selected: folder)
        #expect(coordinator.message == DesktopCoordinator.bookmarkRefusedMessage(refusal.localizedDescription))
        #expect(coordinator.notice?.reopens == false)
        #expect(revealed == 1)
    }

    @Test func aFolderRunnirCannotReadKeepsTheFolderAccessText() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let missing = URL(fileURLWithPath: fixture.relocated.path, isDirectory: true).appendingPathComponent("missing")
        let coordinator = DesktopCoordinator(store: fixture.store, codeReplacedOnDisk: { false })
        coordinator.revealNotice = { _ in }
        await coordinator.loadSession()
        coordinator.register(selected: missing)
        #expect(coordinator.message == DesktopCoordinator.folderAccessMessage)
    }

    @Test func locateWhenRunnirWasReplacedKeepsTheSavedBookmark() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let folder = try gitFolder(fixture, path: fixture.original.path)
        let coordinator = DesktopCoordinator(store: fixture.store, makeBookmark: { _ in throw CocoaError(.fileReadNoPermission) },
                                             codeReplacedOnDisk: { true })
        coordinator.revealNotice = { _ in }
        await coordinator.loadSession()
        coordinator.register(selected: folder, relinkID: fixture.original.id)
        #expect(coordinator.notice?.reopens == true)
        #expect(coordinator.notice?.locate == nil)
        #expect(try fixture.store.load().workspaces == [fixture.original], "the saved bookmark stays")
    }

    @Test func aFolderWithoutGitSaysSoEvenWhenRunnirWasReplaced() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let coordinator = DesktopCoordinator(store: fixture.store, codeReplacedOnDisk: { true })
        var revealed = 0
        coordinator.revealNotice = { _ in revealed += 1 }
        await coordinator.loadSession()
        coordinator.register(selected: URL(fileURLWithPath: fixture.relocated.path, isDirectory: true))
        #expect(coordinator.message == DesktopCoordinator.notRepositoryMessage)
        #expect(revealed == 1)
    }

    @Test func openingAWorkspaceWhenRunnirWasReplacedOffersQuitAndReopenNotLocate() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        factory.failGrantOnCall = 1
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow,
                                             codeReplacedOnDisk: { true })
        var revealed = 0
        coordinator.revealNotice = { _ in revealed += 1 }
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        #expect(coordinator.notice == DesktopCoordinator.Notice(text: DesktopCoordinator.replacedOnDiskMessage, reopens: true))
        #expect(revealed == 1)
        #expect(factory.windows.isEmpty)
    }

    @Test func anMcpClientIsToldToReopenAReplacedRunnir() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let provider = FakeProvider()
        let hub = CoreHub(provider: provider)
        hub.startMonitoring()
        provider.ready()
        _ = await eventually { hub.status == .ready(version: "fake") }
        let factory = TestWindowFactory()
        factory.failGrantOnCall = 1
        let coordinator = DesktopCoordinator(store: fixture.store, core: hub, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow, codeReplacedOnDisk: { true })
        coordinator.revealNotice = { _ in }
        await coordinator.loadSession()
        let result = await coordinator.mcpContext(for: fixture.original, front: false)
        if case .failure(let refusal) = result {
            #expect(refusal == McpRefusal(DesktopCoordinator.replacedOnDiskRefusal))
        } else {
            Issue.record("a replaced Runnir opened the workspace")
        }
    }

    @Test func quitAndReopenOpensRunnirAgainOnlyOnceQuittingGoesAhead() {
        let coordinator = DesktopCoordinator()
        var quits = 0
        var relaunches = 0
        coordinator.quitApp = { quits += 1 }
        coordinator.relaunchAfterExit = { relaunches += 1 }

        coordinator.reopenAfterQuitIfAsked()
        #expect(relaunches == 0, "a plain quit does not reopen")

        coordinator.quitAndReopen()
        #expect(quits == 1)
        coordinator.quitWasCancelled()
        coordinator.reopenAfterQuitIfAsked()
        #expect(relaunches == 0, "a cancelled quit does not reopen at a later quit")

        coordinator.quitAndReopen()
        coordinator.reopenAfterQuitIfAsked()
        #expect(quits == 2 && relaunches == 1)
        coordinator.reopenAfterQuitIfAsked()
        #expect(relaunches == 1, "it reopens once")
    }

    @Test func theRunsModeIsKeptPerWindow() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        coordinator.openRegistered(fixture.original)
        let first = try #require(factory.windows.first)
        let second = try #require(factory.windows.last)
        coordinator.selectRunsMode(.byChange, windowID: first.record.id)
        let saved = try fixture.store.load().windows
        #expect(saved.first { $0.id == first.record.id }?.runsMode == .byChange)
        #expect(saved.first { $0.id == second.record.id }?.runsMode == nil, "a window that never switched shows the list")
    }

    @Test func relinkRebindsEveryOpenWindowAndPreservesIdentityAndNavigation() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        coordinator.openRegistered(fixture.original)
        #expect(factory.windows.count == 2)
        let first = try #require(factory.windows.first)
        let second = try #require(factory.windows.last)
        coordinator.selectSection(.workspace, windowID: first.record.id)
        coordinator.selectSection(.runs, windowID: second.record.id)
        let records = coordinator.snapshot.windows
        let oldGrants = factory.grants
        try coordinator.relinkWorkspace(fixture.relocated)
        #expect(coordinator.snapshot.windows == records)
        #expect(coordinator.openCount(fixture.original.id) == 2)
        #expect(oldGrants.allSatisfy { $0.stopped })
        for window in factory.windows {
            #expect(window.workspace.path == fixture.relocated.path)
            let reader = try #require(window.grant?.reader)
            #expect(try reader.source(for: LocalWorkflowFile(relativePath: ".github/workflows/probe.yml")) == "new")
        }
        #expect(try fixture.store.load().workspaces == [fixture.relocated])
    }

    @Test func aStaleBookmarkOrMovedFolderUpdatesTheSavedWorkspace() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        factory.resolvedPath = fixture.relocated.path
        factory.refreshedBookmark = Data([1, 2, 3])
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        let window = try #require(factory.windows.first)
        #expect(window.workspace.path == fixture.relocated.path)
        let saved = try #require(try fixture.store.load().workspaces.first)
        #expect(saved.id == fixture.original.id)
        #expect(saved.path == fixture.relocated.path)
        #expect(saved.bookmark == Data([1, 2, 3]))
        #expect(saved.name == "fixture", "a name that is not the folder name is kept")
        #expect(coordinator.message == nil)
    }

    @Test func aRenamedFolderRenamesAWorkspaceNamedAfterIt() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        var named = fixture.original
        named.name = URL(fileURLWithPath: fixture.original.path).lastPathComponent
        try fixture.store.save(DesktopSnapshot(workspaces: [named]))
        let factory = TestWindowFactory()
        factory.resolvedPath = fixture.relocated.path
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(named)
        let saved = try #require(try fixture.store.load().workspaces.first)
        #expect(saved.name == URL(fileURLWithPath: fixture.relocated.path).lastPathComponent)
        #expect(factory.windows.first?.workspace.name == saved.name)
    }

    @Test func failedGrantPreparationRollsBackAllWindowsAndRegistry() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        coordinator.openRegistered(fixture.original)
        let before = coordinator.snapshot
        factory.failGrantOnCall = 4
        #expect(throws: (any Error).self) { try coordinator.relinkWorkspace(fixture.relocated) }
        #expect(coordinator.snapshot == before)
        #expect(try fixture.store.load() == before)
        #expect(factory.windows.allSatisfy { $0.workspace.path == fixture.original.path })
        #expect(factory.grants.prefix(2).allSatisfy { !$0.stopped })
        #expect(factory.grants.last?.stopped == true)
    }

    @Test func failedRelinkCommitReleasesPreparedGrantsWithoutSwitchingWindows() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let controlled = ControlledDesktopStore(backing: fixture.store)
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: controlled, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        coordinator.openRegistered(fixture.original)
        let before = coordinator.snapshot
        controlled.failWrites = true
        #expect(throws: (any Error).self) { try coordinator.relinkWorkspace(fixture.relocated) }
        #expect(coordinator.snapshot == before)
        #expect(try fixture.store.load() == before)
        #expect(factory.windows.first?.workspace.path == fixture.original.path)
        #expect(factory.grants.first?.stopped == false)
        #expect(factory.grants.last?.stopped == true)
    }
}

/// The workspace registry (B24, W01): one folder is one workspace whatever
/// path names it, clones are never merged by their GitHub repository, and
/// removing or relinking never touches a working tree.
@MainActor
struct WorkspaceRegistryTests {
    private func coordinator(_ fixture: CoordinatorFixture) async -> (DesktopCoordinator, TestWindowFactory) {
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant, makeWorkspaceWindow: factory.makeWindow,
                                             makeBookmark: { _ in Data() }, codeReplacedOnDisk: { false })
        await coordinator.loadSession()
        return (coordinator, factory)
    }

    private func clone(_ fixture: CoordinatorFixture, _ name: String) throws -> URL {
        let folder = fixture.directory.appendingPathComponent(name, isDirectory: true)
        try FileManager.default.createDirectory(at: folder.appendingPathComponent(".git"), withIntermediateDirectories: true)
        return folder
    }

    private func added(_ coordinator: DesktopCoordinator, _ fixture: CoordinatorFixture) -> [WorkspaceRecord] {
        coordinator.snapshot.workspaces.filter { $0.id != fixture.original.id }
    }

    @Test func aFolderNamedAnotherWayIsTheSameWorkspace() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let folder = try clone(fixture, "project")
        let link = fixture.directory.appendingPathComponent("link")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: folder)
        let (coordinator, _) = await coordinator(fixture)

        coordinator.register(selected: folder)
        let first = try #require(added(coordinator, fixture).first)
        // The temporary folder is on a volume that ignores case, as a Mac's is by default.
        coordinator.register(selected: fixture.directory.appendingPathComponent("PROJECT", isDirectory: true))
        coordinator.register(selected: link)
        coordinator.register(selected: URL(fileURLWithPath: folder.path + "/./"))
        #expect(added(coordinator, fixture).map(\.id) == [first.id])
        #expect(added(coordinator, fixture).first?.path == folder.path)
    }

    @Test func twoClonesOfOneRepositoryStayTwoWorkspaces() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let (coordinator, _) = await coordinator(fixture)
        coordinator.register(selected: try clone(fixture, "runnir"))
        coordinator.register(selected: try clone(fixture, "runnir-review"))
        let clones = added(coordinator, fixture)
        #expect(clones.count == 2)
        for clone in clones { coordinator.noteGitHubRepository("dil-eight/runnir", workspaceID: clone.id) }

        #expect(added(coordinator, fixture).map(\.id) == clones.map(\.id), "one repository on GitHub does not merge its clones")
        #expect(added(coordinator, fixture).allSatisfy { $0.githubRepository == "dil-eight/runnir" })
        let latest = try #require(clones.max { $0.lastOpenedAt < $1.lastOpenedAt })
        #expect(coordinator.workspace(forGitHubRepository: "DIL-EIGHT/runnir")?.id == latest.id)
    }

    @Test func anotherOriginKeepsTheWorkspace() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let (coordinator, _) = await coordinator(fixture)
        coordinator.register(selected: try clone(fixture, "project"))
        let workspace = try #require(added(coordinator, fixture).first)
        coordinator.noteGitHubRepository("dil-eight/old-name", workspaceID: workspace.id)
        coordinator.noteGitHubRepository("dil-eight/new-name", workspaceID: workspace.id)

        let after = added(coordinator, fixture)
        #expect(after.map(\.id) == [workspace.id])
        #expect(after.first?.githubRepository == "dil-eight/new-name")
        #expect(try fixture.store.load().workspaces.first { $0.id == workspace.id }?.githubRepository == "dil-eight/new-name")
        #expect(coordinator.workspace(forGitHubRepository: "dil-eight/old-name") == nil)
    }

    @Test func removingARegistrationLeavesTheWorkingTree() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let folder = try clone(fixture, "project")
        let file = folder.appendingPathComponent("README.md")
        try Data("kept".utf8).write(to: file)
        let workspace = WorkspaceRecord(id: UUID(), path: folder.path, name: "project", bookmark: Data(), lastOpenedAt: Date())
        try fixture.store.save(DesktopSnapshot(workspaces: [fixture.original, workspace]))
        let (coordinator, _) = await coordinator(fixture)

        coordinator.removeRegistration(workspace)
        #expect(!coordinator.snapshot.workspaces.contains { $0.id == workspace.id })
        #expect(try String(contentsOf: file, encoding: .utf8) == "kept")
        var isDirectory: ObjCBool = false
        #expect(FileManager.default.fileExists(atPath: folder.appendingPathComponent(".git").path, isDirectory: &isDirectory) && isDirectory.boolValue)
    }

    @Test func relinkingOntoAnotherWorkspacesFolderIsRefused() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let taken = try clone(fixture, "taken")
        let other = WorkspaceRecord(id: UUID(), path: taken.path, name: "taken", bookmark: Data(), lastOpenedAt: Date())
        try fixture.store.save(DesktopSnapshot(workspaces: [fixture.original, other]))
        let (coordinator, factory) = await coordinator(fixture)
        let before = coordinator.snapshot

        coordinator.register(selected: taken, relinkID: fixture.original.id)
        #expect(coordinator.message == "This folder is already registered as another workspace. Open that workspace instead.")
        #expect(coordinator.snapshot == before)
        #expect(try fixture.store.load() == before)
        #expect(factory.windows.isEmpty)
    }
}

private struct CoordinatorFixture {
    let directory: URL
    let store: FileDesktopStateStore
    let original: WorkspaceRecord
    let relocated: WorkspaceRecord

    init() throws {
        directory = FileManager.default.temporaryDirectory.resolvingSymlinksInPath().appendingPathComponent(UUID().uuidString)
        let a = directory.appendingPathComponent("old")
        let b = directory.appendingPathComponent("new")
        for (root, contents) in [(a, "old"), (b, "new")] {
            try FileManager.default.createDirectory(at: root.appendingPathComponent(".github/workflows"), withIntermediateDirectories: true)
            try Data(contents.utf8).write(to: root.appendingPathComponent(".github/workflows/probe.yml"))
        }
        original = WorkspaceRecord(id: UUID(), path: a.path, name: "fixture", bookmark: Data(), lastOpenedAt: Date())
        var updated = original
        updated.path = b.path
        relocated = updated
        store = FileDesktopStateStore(directory: directory.appendingPathComponent("state"))
        try store.save(DesktopSnapshot(workspaces: [original]))
    }

    func remove() { try? FileManager.default.removeItem(at: directory) }
}

private final class ControlledDesktopStore: DesktopStateStoring, @unchecked Sendable {
    let backing: FileDesktopStateStore
    let delayLoad: Bool
    let loadStarted = DispatchSemaphore(value: 0)
    let releaseLoad = DispatchSemaphore(value: 0)
    private let lock = NSLock()
    private var shouldFailWrites = false
    var failWrites: Bool {
        get { lock.withLock { shouldFailWrites } }
        set { lock.withLock { shouldFailWrites = newValue } }
    }

    init(backing: FileDesktopStateStore, delayLoad: Bool = false) {
        self.backing = backing
        self.delayLoad = delayLoad
    }

    func load() throws -> DesktopSnapshot {
        loadStarted.signal()
        if delayLoad { releaseLoad.wait() }
        return try backing.load()
    }

    func waitUntilLoadStarted() -> Bool { loadStarted.wait(timeout: .now() + 5) == .success }

    func save(_ snapshot: DesktopSnapshot) throws {
        if failWrites { throw DesktopStoreError.ioFailure }
        try backing.save(snapshot)
    }
}

@MainActor
private final class TestRepositoryGrant: RepositoryGranting {
    let url: URL
    let reader: RepositoryReader
    let refreshedBookmark: Data?
    var stopped = false
    /// `resolvedPath` stands for a bookmark that now points at a moved folder.
    init(_ workspace: WorkspaceRecord, resolvedPath: String? = nil, refreshedBookmark: Data? = nil) throws {
        url = URL(fileURLWithPath: resolvedPath ?? workspace.path)
        reader = try RepositoryReader(root: url)
        self.refreshedBookmark = refreshedBookmark
    }
    func stop() { stopped = true }
}

@MainActor
private final class TestWorkspaceWindow: WorkspaceWindowManaging {
    var record: WorkspaceWindowRecord
    var workspace: WorkspaceRecord
    var grant: (any RepositoryGranting)?
    var window: NSWindow? { nil }
    init(_ record: WorkspaceWindowRecord, _ workspace: WorkspaceRecord, _ grant: (any RepositoryGranting)?) {
        self.record = record
        self.workspace = workspace
        self.grant = grant
    }
    func attach(record: WorkspaceWindowRecord, workspace: WorkspaceRecord, grant: any RepositoryGranting) {
        self.grant?.stop()
        self.record = record
        self.workspace = workspace
        self.grant = grant
    }
    func showWindow(_ sender: Any?) {}
    var minimized = false
    var restores = 0
    var isMinimized: Bool { minimized }
    func restoreFromDock() {
        minimized = false
        restores += 1
    }
    var destinations: [SearchDestination] = []
    func navigate(to destination: SearchDestination) { destinations.append(destination) }
    var unsaved: String?
    var saveSucceeds = true
    var saveCalls = 0
    var unsavedNames: [String] { unsaved.map { [$0] } ?? [] }
    func saveUnsavedChanges() async -> Bool {
        saveCalls += 1
        if saveSucceeds { unsaved = nil }
        return saveSucceeds
    }
}

@MainActor
private final class TestWindowFactory {
    var windows: [TestWorkspaceWindow] = []
    var grants: [TestRepositoryGrant] = []
    var calls = 0
    var failGrantOnCall: Int?
    var resolvedPath: String?
    var refreshedBookmark: Data?
    func makeGrant(_ workspace: WorkspaceRecord) throws -> any RepositoryGranting {
        calls += 1
        if calls == failGrantOnCall { throw RepositoryAccessError.unavailable }
        let grant = try TestRepositoryGrant(workspace, resolvedPath: resolvedPath, refreshedBookmark: refreshedBookmark)
        grants.append(grant)
        return grant
    }
    func makeWindow(_ record: WorkspaceWindowRecord, _ workspace: WorkspaceRecord,
                    _ grant: (any RepositoryGranting)?, _ desktop: DesktopCoordinator) -> any WorkspaceWindowManaging {
        let window = TestWorkspaceWindow(record, workspace, grant)
        windows.append(window)
        return window
    }
}

struct RepositoryReaderTests {
    @Test func missingWorkflowDirectoryIsEmpty() throws {
        let root = try fixture()
        defer { try? FileManager.default.removeItem(at: root) }
        let reader = try RepositoryReader(root: root)
        try FileManager.default.removeItem(at: root.appendingPathComponent(".github"))
        #expect(try reader.workflows().isEmpty)
    }

    @Test func theRunningTestHostMatchesItsAppOnDisk() {
        #expect(!RunningCode.replacedOnDisk(), "nothing replaced the test host while it runs")
    }

    @Test func pinsRootWhenSelectedPathIsReplacedWithSymlink() throws {
        let root = try fixture()
        let external = try fixture()
        let moved = root.appendingPathExtension("moved")
        defer {
            try? FileManager.default.removeItem(at: root)
            try? FileManager.default.removeItem(at: moved)
            try? FileManager.default.removeItem(at: external)
        }
        let file = LocalWorkflowFile(relativePath: ".github/workflows/probe.yml")
        try Data("original".utf8).write(to: root.appendingPathComponent(file.relativePath))
        try Data("outside".utf8).write(to: external.appendingPathComponent(file.relativePath))
        let reader = try RepositoryReader(root: root)
        try FileManager.default.moveItem(at: root, to: moved)
        try FileManager.default.createSymbolicLink(at: root, withDestinationURL: external)
        #expect(try reader.source(for: file) == "original")
        #expect(throws: (any Error).self) { try RepositoryReader(root: root) }
    }

    @Test func rejectsIntermediateAndFinalSymlinks() throws {
        let root = try fixture()
        let external = try fixture()
        defer { try? FileManager.default.removeItem(at: root); try? FileManager.default.removeItem(at: external) }
        let file = LocalWorkflowFile(relativePath: ".github/workflows/probe.yml")
        try Data("outside".utf8).write(to: external.appendingPathComponent(file.relativePath))
        let reader = try RepositoryReader(root: root)
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent(file.relativePath),
                                                  withDestinationURL: external.appendingPathComponent(file.relativePath))
        #expect(throws: (any Error).self) { try reader.source(for: file) }
        try FileManager.default.removeItem(at: root.appendingPathComponent(".github/workflows"))
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent(".github/workflows"),
                                                  withDestinationURL: external.appendingPathComponent(".github/workflows"))
        #expect(throws: (any Error).self) { try reader.source(for: file) }
        #expect(throws: (any Error).self) { try reader.workflows() }
    }

    @Test func rejectsNulAndNonRegularFiles() throws {
        let root = try fixture()
        defer { try? FileManager.default.removeItem(at: root) }
        let reader = try RepositoryReader(root: root)
        #expect(throws: (any Error).self) { try reader.source(for: LocalWorkflowFile(relativePath: ".github/workflows/a\0.yml")) }
        #expect(throws: (any Error).self) { try reader.source(for: LocalWorkflowFile(relativePath: ".github/workflows")) }
    }

    @Test func readsOnlyWorkflowFilesWithoutCreatingConfig() throws {
        let root = try fixture()
        defer { try? FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent(".github/workflows")
        try Data("name: Build\non: push\n".utf8).write(to: directory.appendingPathComponent("build.yml"))
        try Data("ignored".utf8).write(to: directory.appendingPathComponent("notes.txt"))
        let reader = try RepositoryReader(root: root)
        #expect(try RepositoryReader.canonicalRepository(root).path == root.path)
        let files = try reader.workflows()
        #expect(files.map(\.name) == ["build.yml"])
        #expect(try reader.source(for: files[0]).contains("Build"))
        #expect(!FileManager.default.fileExists(atPath: root.appendingPathComponent(".runnir").path))
    }

    @Test func rejectsTraversalAndSymlinkEscape() throws {
        let root = try fixture()
        defer { try? FileManager.default.removeItem(at: root) }
        let reader = try RepositoryReader(root: root)
        #expect(throws: (any Error).self) { try reader.source(for: LocalWorkflowFile(relativePath: "../private.txt")) }
        #expect(throws: (any Error).self) { try reader.source(for: LocalWorkflowFile(relativePath: "/etc/passwd")) }
        try FileManager.default.createSymbolicLink(atPath: root.appendingPathComponent(".github/workflows/escape.yml").path,
                                                   withDestinationPath: "/etc/passwd")
        #expect(throws: (any Error).self) { try reader.workflows() }
    }

    @Test func boundsSourceSize() throws {
        let root = try fixture()
        defer { try? FileManager.default.removeItem(at: root) }
        let file = LocalWorkflowFile(relativePath: ".github/workflows/large.yaml")
        try Data(repeating: 65, count: 512 * 1024 + 1).write(to: root.appendingPathComponent(file.relativePath))
        #expect(throws: (any Error).self) { try RepositoryReader(root: root).source(for: file) }
    }

    private func fixture() throws -> URL {
        let root = FileManager.default.temporaryDirectory.resolvingSymlinksInPath().appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root.appendingPathComponent(".github/workflows"), withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: root.appendingPathComponent(".git"), withIntermediateDirectories: false)
        return root
    }
}

@MainActor
struct DesktopCoreIntegrationTests {
    /// The fixture's session on a ready hub, with test windows.
    private func rig(_ fixture: CoordinatorFixture) async -> (DesktopCoordinator, CoreHub, FakeProvider, TestWindowFactory) {
        let (hub, provider) = await makeReadyHub()
        let factory = TestWindowFactory()
        let coordinator = DesktopCoordinator(store: fixture.store, core: hub, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow)
        await coordinator.loadSession()
        return (coordinator, hub, provider, factory)
    }

    @Test func windowsShareOneCoreRepositoryAndTheLastCloseReleasesIt() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let (coordinator, hub, provider, factory) = await rig(fixture)
        coordinator.openRegistered(fixture.original)
        coordinator.openRegistered(fixture.original)
        #expect(await eventually { hub.session(for: fixture.original.id)?.phase == .ready })
        #expect(provider.core.openCalls == [fixture.original.path])

        let first = try #require(factory.windows.first)
        let second = try #require(factory.windows.last)
        coordinator.didClose(first.record.id)
        #expect(hub.session(for: fixture.original.id) != nil)
        coordinator.didClose(second.record.id)
        #expect(hub.session(for: fixture.original.id) == nil)
        #expect(await eventually { provider.core.closeCalls == [FakeCore.id(for: fixture.original.path)] })
    }

    @Test func relinkingMovesTheRepositoryInTheCore() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let (coordinator, hub, provider, _) = await rig(fixture)
        coordinator.openRegistered(fixture.original)
        #expect(await eventually { hub.session(for: fixture.original.id)?.phase == .ready })

        try coordinator.relinkWorkspace(fixture.relocated)
        #expect(await eventually { hub.session(for: fixture.original.id)?.coreID == FakeCore.id(for: fixture.relocated.path) })
        #expect(await eventually { provider.core.closeCalls == [FakeCore.id(for: fixture.original.path)] })
    }

    @Test func quittingDoesNotTouchTheCore() async throws {
        let fixture = try CoordinatorFixture()
        defer { fixture.remove() }
        let (coordinator, hub, provider, factory) = await rig(fixture)
        coordinator.openRegistered(fixture.original)
        #expect(await eventually { hub.session(for: fixture.original.id)?.phase == .ready })
        #expect(coordinator.prepareToQuit())
        coordinator.didClose(try #require(factory.windows.first).record.id) // teardown during quit
        #expect(provider.core.closeCalls.isEmpty)
    }
}

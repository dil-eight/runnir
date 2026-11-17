# Runnir Replaced On Disk (B51) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** When the app on disk was replaced while Runnir runs, Import, Locate, opening a workspace and MCP say so and offer Quit and Reopen instead of sending the user to Locate.

**Architecture:** A check of the running process against the app on disk (`SecCodeCheckValidity` on `SecCodeCopySelf`, true only for `errSecCSStaticCodeChanged`) runs only after a failure. `DesktopCoordinator` takes the bookmark maker and the check as injected closures, shows a Workspace Manager notice with a Quit and Reopen button, and reopens the app after a quit that went ahead through the waiting process Update already uses.

**Tech Stack:** Swift 6, SwiftUI, AppKit, Security framework, Swift Testing, xcodebuild.

**Spec:** [2026-11-17-replaced-app-design.md](../specs/2026-11-17-replaced-app-design.md)

## Global Constraints

- No new source files: the Xcode project lists its sources by hand. Code goes into existing files only.
- Replaced message, verbatim: "Runnir was replaced on disk while it was running, and macOS no longer lets this copy open folders. Quit Runnir and open it again."
- MCP refusal, verbatim: "Runnir was replaced on disk while it was running and cannot open folders until it is opened again. Quit and open Runnir, then try again."
- Refused bookmark message: "macOS did not let Runnir keep access to this folder: <reason>", the reason being the error's `localizedDescription`.
- Button title: "Quit and Reopen".
- Only `errSecCSStaticCodeChanged` counts as replaced; every other result counts as not replaced.
- Use Runnir's own dialogs and dropdowns (AGENTS.md); this plan adds only a plain button.
- Build and test with a separate DerivedData folder: `-derivedDataPath build/b51` from the repository root. Never rebuild into the folder of a Runnir Dev that is running.
- Commits: signed (`commit.gpgsign` is on), subject prefixes `App:` and `Docs:`, no AI attribution lines anywhere.

Test command used below, from the repository root:

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/b51 test -only-testing:RunnirTests/DesktopCoordinatorTests -only-testing:RunnirTests/RepositoryReaderTests 2>&1 | tail -25
```

---

### Task 1: Tell when the app on disk was replaced

**Files:**
- Modify: `apps/macos/Runnir/App/Desktop/RepositoryAccess.swift` (imports at the top; new enum after `RepositoryAccessError`)
- Test: `apps/macos/RunnirTests/DesktopStateTests.swift` (`RepositoryReaderTests`)

**Interfaces:**
- Produces: `enum RunningCode { static func replacedOnDisk() -> Bool }`

- [ ] **Step 1: Write the failing test**

In `RepositoryReaderTests`, after `missingWorkflowDirectoryIsEmpty()`:

```swift
    @Test func theRunningTestHostMatchesItsAppOnDisk() {
        #expect(!RunningCode.replacedOnDisk(), "nothing replaced the test host while it runs")
    }
```

- [ ] **Step 2: Run the tests to see them fail**

Run the test command. Expected: `** TEST FAILED **` with `cannot find 'RunningCode' in scope`.

- [ ] **Step 3: Implement**

In `RepositoryAccess.swift`, add `import Security` after `import Darwin`, and after `enum RepositoryAccessError`:

```swift
/// Whether this process still runs the app on disk (B51). macOS refuses
/// folder bookmarks to a process whose app was replaced while it runs: a
/// rebuild into the folder Runnir Dev runs from, or a new copy in
/// Applications.
enum RunningCode {
    /// True when the app on disk is no longer the code this process runs.
    /// A deleted app, an unsigned build or any other failure counts as not
    /// replaced.
    static func replacedOnDisk() -> Bool {
        var code: SecCode?
        guard SecCodeCopySelf([], &code) == errSecSuccess, let code else { return false }
        return SecCodeCheckValidity(code, [], nil) == errSecCSStaticCodeChanged
    }
}
```

- [ ] **Step 4: Run the tests to see them pass**

Run the test command. Expected: `** TEST SUCCEEDED **`.

- [ ] **Step 5: Commit**

```bash
git add apps/macos/Runnir/App/Desktop/RepositoryAccess.swift apps/macos/RunnirTests/DesktopStateTests.swift
git commit -m "App: tell when the app on disk is no longer the code that runs (B51)"
```

---

### Task 2: Import and Locate tell a replaced Runnir and a refused bookmark apart

**Files:**
- Modify: `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift` (`Notice`, stored properties, `init`, message constants, `register(selected:relinkID:reuseWindowID:)`)
- Test: `apps/macos/RunnirTests/DesktopStateTests.swift` (`DesktopCoordinatorTests`)

**Interfaces:**
- Consumes: `RunningCode.replacedOnDisk()` from Task 1.
- Produces:
  - `DesktopCoordinator.Notice(text: String, locate: UUID? = nil, reopens: Bool = false)`
  - `init(..., makeWorkspaceWindow: ..., makeBookmark: @escaping (URL) throws -> Data = <security-scoped read-only bookmark>, codeReplacedOnDisk: @escaping () -> Bool = RunningCode.replacedOnDisk)`
  - `static let notRepositoryMessage`, `folderAccessMessage`, `replacedOnDiskMessage`, `replacedOnDiskRefusal: String`; `static func bookmarkRefusedMessage(_ reason: String) -> String`
  - `func register(selected: URL, relinkID: UUID? = nil, reuseWindowID: UUID? = nil)` (no longer private)
  - `private func showReplacedOnDisk()`, used again in Task 3

- [ ] **Step 1: Write the failing tests**

In `DesktopCoordinatorTests`, after `aFolderWithoutAccessNamesTheWorkspaceAndOffersLocate()`:

```swift
    /// A folder `register` accepts: the fixture's unregistered folder with a `.git` marker.
    private func gitFolder(_ fixture: CoordinatorFixture, path: String? = nil) throws -> URL {
        let folder = URL(fileURLWithPath: path ?? fixture.relocated.path, isDirectory: true)
        try FileManager.default.createDirectory(at: folder.appendingPathComponent(".git"), withIntermediateDirectories: true)
        return folder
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
```

- [ ] **Step 2: Run the tests to see them fail**

Run the test command. Expected: `** TEST FAILED **` with compile errors such as `extra arguments at positions` (the new `init` parameters) and `type 'DesktopCoordinator' has no member 'replacedOnDiskMessage'`.

- [ ] **Step 3: Implement**

In `DesktopCoordinator.swift`:

1. Replace the `Notice` struct and its comment:

```swift
    /// What the Workspace Manager says, the workspace whose folder it offers
    /// to locate again, and whether it offers Quit and Reopen (B51).
    struct Notice: Equatable {
        let text: String
        var locate: UUID?
        var reopens = false
    }
```

2. After `@ObservationIgnored private let makeWorkspaceWindow: ...`, add:

```swift
    /// The folder bookmark Import and Locate save; tests replace it.
    @ObservationIgnored private let makeBookmark: (URL) throws -> Data
    /// Whether the app on disk is no longer the code that runs (B51); tests
    /// replace it.
    @ObservationIgnored private let codeReplacedOnDisk: () -> Bool
```

3. In `init`, replace the last parameter and the opening brace:

```swift
         makeWorkspaceWindow: @escaping (WorkspaceWindowRecord, WorkspaceRecord, (any RepositoryGranting)?, DesktopCoordinator) -> any WorkspaceWindowManaging = {
             WorkspaceWindowController(record: $0, workspace: $1, grant: $2, desktop: $3)
         },
         makeBookmark: @escaping (URL) throws -> Data = {
             try $0.bookmarkData(options: [.withSecurityScope, .securityScopeAllowOnlyReadAccess],
                                 includingResourceValuesForKeys: nil, relativeTo: nil)
         },
         codeReplacedOnDisk: @escaping () -> Bool = RunningCode.replacedOnDisk) {
```

and after `self.makeWorkspaceWindow = makeWorkspaceWindow` add:

```swift
        self.makeBookmark = makeBookmark
        self.codeReplacedOnDisk = codeReplacedOnDisk
```

4. After `static let tooManyWindowsMessage = ...`, add:

```swift
    static let notRepositoryMessage = "This folder is not a Git working tree. Choose a folder containing a .git marker."
    static let folderAccessMessage = "The repository could not be opened. Check folder access or choose Locate to grant access again."
    static let replacedOnDiskMessage = "Runnir was replaced on disk while it was running, and macOS no longer lets this copy open folders. Quit Runnir and open it again."
    static let replacedOnDiskRefusal = "Runnir was replaced on disk while it was running and cannot open folders until it is opened again. Quit and open Runnir, then try again."
    static func bookmarkRefusedMessage(_ reason: String) -> String { "macOS did not let Runnir keep access to this folder: \(reason)" }

    /// Runnir was replaced on disk while it runs (B51): the Manager says so
    /// and offers Quit and Reopen instead of Locate.
    private func showReplacedOnDisk() {
        notice = Notice(text: Self.replacedOnDiskMessage, reopens: true)
        revealNotice(self)
    }
```

5. Above `@MainActor @Observable final class DesktopCoordinator`, add:

```swift
/// macOS refused a folder's bookmark, told apart from a folder Runnir
/// cannot read (B51).
private struct FolderBookmarkRefused: Error {
    let reason: String
}
```

6. Replace `register(selected:relinkID:reuseWindowID:)` with:

```swift
    /// Registers a chosen folder and opens it in a window. The open panel, the
    /// debug import hook and tests end here. A failure brings the Workspace
    /// Manager forward with its message.
    func register(selected: URL, relinkID: UUID? = nil, reuseWindowID: UUID? = nil) {
        // A new window would not fit: say so before saving a registration.
        if relinkID == nil, reuseWindowID == nil, snapshot.windows.count >= DesktopSnapshot.maxWindows {
            message = Self.tooManyWindowsMessage
            revealNotice(self)
            return
        }
        let accessing = selected.startAccessingSecurityScopedResource()
        defer { if accessing { selected.stopAccessingSecurityScopedResource() } }
        do {
            let root = try RepositoryReader.canonicalRepository(selected)
            let bookmark: Data
            do { bookmark = try makeBookmark(selected) } catch { throw FolderBookmarkRefused(reason: error.localizedDescription) }
            var candidate = snapshot
            if let conflicting = candidate.workspaces.first(where: { $0.path == root.path }),
               let relinkID, conflicting.id != relinkID {
                message = "This folder is already registered as another workspace. Open that workspace instead."
                revealNotice(self)
                return
            }
            let identity = relinkID ?? candidate.workspaces.first(where: { $0.path == root.path })?.id ?? UUID()
            let record = WorkspaceRecord(id: identity, path: root.path, name: root.lastPathComponent,
                                         bookmark: bookmark, lastOpenedAt: Date())
            if relinkID != nil {
                try relinkWorkspace(record)
                if openCount(identity) > 0 { focus(identity) }
                else { try open(record, reuseWindowID: reuseWindowID) }
            } else {
                candidate.workspaces.removeAll { $0.id == identity }
                candidate.workspaces.append(record)
                try commit(candidate)
                try open(record, reuseWindowID: reuseWindowID)
            }
        } catch RepositoryAccessError.notRepository {
            message = Self.notRepositoryMessage
            revealNotice(self)
        } catch DesktopStoreError.tooManyWindows {
            message = Self.tooManyWindowsMessage
            revealNotice(self)
        } catch {
            if codeReplacedOnDisk() {
                showReplacedOnDisk()
                return
            }
            if let refused = error as? FolderBookmarkRefused {
                message = Self.bookmarkRefusedMessage(refused.reason)
            } else {
                message = Self.folderAccessMessage
            }
            revealNotice(self)
        }
    }
```

- [ ] **Step 4: Run the tests to see them pass**

Run the test command. Expected: `** TEST SUCCEEDED **`, the existing `DesktopCoordinatorTests` included.

- [ ] **Step 5: Commit**

```bash
git add apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift apps/macos/RunnirTests/DesktopStateTests.swift
git commit -m "App: Import and Locate tell a Runnir replaced on disk and a refused bookmark apart (B51)"
```

---

### Task 3: Opening a workspace and MCP clients say so too

**Files:**
- Modify: `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift` (`openRegistered(_:reuseWindowID:)`, `mcpContext(for:front:)`)
- Test: `apps/macos/RunnirTests/DesktopStateTests.swift` (`DesktopCoordinatorTests`)

**Interfaces:**
- Consumes: `showReplacedOnDisk()`, `Notice.reopens`, `replacedOnDiskMessage`, `replacedOnDiskRefusal`, the `codeReplacedOnDisk` init parameter from Task 2.

- [ ] **Step 1: Write the failing tests**

In `DesktopCoordinatorTests`, after the Task 2 tests:

```swift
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
```

In the existing `aFolderWithoutAccessNamesTheWorkspaceAndOffersLocate()`, make the check explicit so it never depends on the test host:

```swift
        let coordinator = DesktopCoordinator(store: fixture.store, makeGrant: factory.makeGrant,
                                             makeWorkspaceWindow: factory.makeWindow, codeReplacedOnDisk: { false })
```

- [ ] **Step 2: Run the tests to see them fail**

Run the test command. Expected: `** TEST FAILED **`: the notice offers Locate instead of Quit and Reopen, and the MCP refusal names Locate.

- [ ] **Step 3: Implement**

Replace `openRegistered(_:reuseWindowID:)`:

```swift
    func openRegistered(_ workspace: WorkspaceRecord, reuseWindowID: UUID? = nil) {
        do { try open(workspace, reuseWindowID: reuseWindowID) }
        catch DesktopStoreError.tooManyWindows {
            message = Self.tooManyWindowsMessage
            revealNotice(self)
        } catch {
            if codeReplacedOnDisk() {
                showReplacedOnDisk()
                return
            }
            notice = Notice(text: "Runnir can't open \(workspace.name): it has no access to \(WorkspaceSwitcher.abbreviate(workspace.path)) anymore. Locate the folder to give access again; open windows stay as they are.",
                            locate: workspace.id)
            revealNotice(self)
        }
    }
```

In `mcpContext(for:front:)`, replace the refusal after a failed open:

```swift
            guard openCount(workspace.id) > 0 else {
                if notice?.reopens == true { return .failure(McpRefusal(Self.replacedOnDiskRefusal)) }
                return .failure(McpRefusal("Runnir could not open \(workspace.name): its folder needs access again. Choose Locate in Runnir, then try again."))
            }
```

- [ ] **Step 4: Run the tests to see them pass**

Run the test command. Expected: `** TEST SUCCEEDED **`.

- [ ] **Step 5: Commit**

```bash
git add apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift apps/macos/RunnirTests/DesktopStateTests.swift
git commit -m "App: opening a workspace and MCP clients say Runnir was replaced on disk (B51)"
```

---

### Task 4: Quit and Reopen

**Files:**
- Modify: `apps/macos/Runnir/Features/Updates/UpdateInstaller.swift` (new `AppRelaunch`, `BundleUpdateInstaller.relaunchAfterExit()`)
- Modify: `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift` (stored closures after `revealNotice`, methods after `prepareToQuit()`, the app delegate's `applicationWillTerminate` and `quitCancelled()`)
- Modify: `apps/macos/Runnir/Features/Desktop/DesktopViews.swift` (the Workspace Manager's notice)
- Test: `apps/macos/RunnirTests/DesktopStateTests.swift` (`DesktopCoordinatorTests`)

**Interfaces:**
- Consumes: `Notice.reopens` from Task 2.
- Produces: `enum AppRelaunch { static func afterExit(bundleURL: URL) throws }`; on `DesktopCoordinator`: `var quitApp: @MainActor () -> Void`, `var relaunchAfterExit: @MainActor () -> Void`, `private(set) var reopensAfterQuit: Bool`, `func quitAndReopen()`, `func quitWasCancelled()`, `func reopenAfterQuitIfAsked()`.

- [ ] **Step 1: Write the failing test**

In `DesktopCoordinatorTests`:

```swift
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
```

- [ ] **Step 2: Run the test to see it fail**

Run the test command. Expected: `** TEST FAILED **` with `value of type 'DesktopCoordinator' has no member 'quitApp'`.

- [ ] **Step 3: Implement**

In `UpdateInstaller.swift`, before `struct BundleUpdateInstaller`:

```swift
/// Opens the app again once this process has ended: after Update (B50) and
/// after Quit and Reopen (B51).
enum AppRelaunch {
    static func afterExit(bundleURL: URL) throws {
        let wait = Process()
        wait.executableURL = URL(fileURLWithPath: "/bin/sh")
        // Waits for this process to end, then opens the app at the same path.
        wait.arguments = ["-c", "while /bin/kill -0 \"$1\" 2>/dev/null; do /bin/sleep 0.2; done; /usr/bin/open \"$2\"",
                          "runnir-relaunch", String(ProcessInfo.processInfo.processIdentifier), bundleURL.path]
        try wait.run()
    }
}
```

and replace the body of `BundleUpdateInstaller.relaunchAfterExit()`:

```swift
    func relaunchAfterExit() throws {
        try AppRelaunch.afterExit(bundleURL: bundleURL)
    }
```

In `DesktopCoordinator.swift`, after `@ObservationIgnored var revealNotice ...`:

```swift
    /// Quits Runnir as ⌘Q does; tests replace it.
    @ObservationIgnored var quitApp: @MainActor () -> Void = { NSApp.terminate(nil) }
    /// Opens Runnir again once this process has ended; tests replace it.
    @ObservationIgnored var relaunchAfterExit: @MainActor () -> Void = { _ = try? AppRelaunch.afterExit(bundleURL: Bundle.main.bundleURL) }
    /// Quit and Reopen was chosen and quitting was not cancelled.
    @ObservationIgnored private(set) var reopensAfterQuit = false
```

After `prepareToQuit()`:

```swift
    /// Quit and Reopen (B51): quits as ⌘Q does, asking first about unsaved
    /// edits and local runs, and opens Runnir again once quitting goes ahead.
    func quitAndReopen() {
        reopensAfterQuit = true
        quitApp()
    }

    /// Quitting was cancelled: Runnir stays open and a later quit does not
    /// reopen it.
    func quitWasCancelled() {
        reopensAfterQuit = false
    }

    /// Runnir is quitting: after Quit and Reopen, the app at the same path
    /// opens once this process has ended.
    func reopenAfterQuitIfAsked() {
        guard reopensAfterQuit else { return }
        reopensAfterQuit = false
        relaunchAfterExit()
    }
```

In the app delegate, `applicationWillTerminate`:

```swift
    func applicationWillTerminate(_ notification: Notification) {
        core.terminateImmediately()
        desktop.updates?.finishOnQuit()
        desktop.reopenAfterQuitIfAsked()
    }
```

and `quitCancelled()`:

```swift
    private func quitCancelled() -> NSApplication.TerminateReply {
        desktop.updates?.quitCancelled()
        desktop.quitWasCancelled()
        return .terminateCancel
    }
```

In `DesktopViews.swift`, in the Workspace Manager's notice, before `if let workspaceID = notice.locate {`:

```swift
                        if notice.reopens {
                            Button("Quit and Reopen") { desktop.quitAndReopen() }
                                .help("Quit Runnir and open the copy now on disk")
                        }
```

- [ ] **Step 4: Run the tests to see them pass**

Run the test command, then the update tests:

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/b51 test -only-testing:RunnirTests/UpdateTests 2>&1 | tail -15
```

Expected: `** TEST SUCCEEDED **` both times. If the update tests' suite has another name, find it with `grep -n "^struct\|^final class" apps/macos/RunnirTests/UpdateTests.swift`.

- [ ] **Step 5: Commit**

```bash
git add apps/macos/Runnir/Features/Updates/UpdateInstaller.swift apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift apps/macos/Runnir/Features/Desktop/DesktopViews.swift apps/macos/RunnirTests/DesktopStateTests.swift
git commit -m "App: Quit and Reopen for a Runnir replaced on disk, through the waiting process of Update (B51)"
```

---

### Task 5: Build, all unit tests, and a running build

- [ ] **Step 1: Build as AGENTS.md asks, in the separate folder**

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/b51 build 2>&1 | tail -5
```

Expected: `** BUILD SUCCEEDED **`.

- [ ] **Step 2: All unit tests**

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/b51 test -only-testing:RunnirTests 2>&1 | tail -25
```

Expected: `** TEST SUCCEEDED **`, including `DropdownTests`.

- [ ] **Step 3: Reproduce B51 in a running build**

1. Check whether a Runnir Dev is running (`pgrep -fl "Runnir Dev"`). Runnir Dev keeps one data folder for every copy, so ask the user to quit it before opening the test copy; do not run two copies against the same data.
2. Build into its own folder: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/b51-run build`. The app is `build/b51-run/Build/Products/Debug/Runnir.app` (shown as Runnir Dev). The scheme's build post-action signs it with `scripts/sign-dev-build.sh`; confirm with `codesign -dvvv` and note its `CDHash`.
3. Open that app, import a test folder (a throwaway folder with a `.git` marker under the scratchpad), and note that it opens.
4. Build again into `build/b51-run` with `CURRENT_PROJECT_VERSION=9999` added to the command, so the generated Info.plist and with it the code signature change while the app runs. Check that `codesign -dvvv` now shows another `CDHash`; when it does not, rebuild with a temporary one-line source change instead and revert it afterwards.
5. In the running app: Import another folder; expect the replaced notice and Quit and Reopen. Locate from a workspace window (or the Manager's Locate) brings the Manager forward with it. Opening a registered, closed workspace: note whether resolving its bookmark fails and what the Manager says.
6. Quit and Reopen: with an unsaved workflow edit, Cancel keeps Runnir open with the notice; without one, Runnir quits and the new build opens, and Import works.

Record what happened, with screenshots that show no private repository content.

---

### Task 6: Docs and pull request

**Files:**
- Modify: `docs/product/mvp-implementation-checklist.md` (Progress table: a B51 row after B50)
- Modify: `docs/superpowers/specs/2026-11-17-replaced-app-design.md` (Status line)

- [ ] **Step 1: Progress row**

After the B50 row of the Progress table, add one row in the table's style: what is built (the check after a failure, the replaced notice with Quit and Reopen, the refused bookmark text, the Manager brought forward, the MCP refusal, the shared relaunch), what tests cover it, what was checked in a running build, and, in the last column, what is still missing for acceptance (at least: a replaced copy in /Applications checked with a signed release or Runnir Local build).

- [ ] **Step 2: Spec status**

Change the spec's Status line to say it was built on 2026-11-17 and what the running build showed, including whether opening a registered workspace failed.

- [ ] **Step 3: Commit and push, then open the PR**

```bash
git add docs/product/mvp-implementation-checklist.md docs/superpowers/specs/2026-11-17-replaced-app-design.md
git commit -m "Docs: B51 built and checked in a running build"
git push -u origin dilbarov/b51-replaced-app
gh pr create --base main --head dilbarov/b51-replaced-app --title "B51: say when Runnir was replaced on disk while it runs" --body-file /private/tmp/claude-502/-Users-dilbarov--claude-spares-spare-2mMYrW/bc78c1f1-ec69-4ef6-ab50-4ba06ad7d59c/scratchpad/b51-pr-body.md
```

The body: the problem, what changes for the user, the tests and the running-build check, what is not done. No AI attribution lines.
